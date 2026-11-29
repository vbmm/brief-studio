package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/sources"
)

func TestContextEvidenceMatchesAutomaticAndManualInputs(t *testing.T) {
	cutoff := dateAt("2026-11-24T14:00:00Z")
	clock := func() time.Time { return cutoff }
	fact := ContextFact{Kind: "rate", Label: "Treasury 10 ans", Unit: "%", Value: 4.15,
		URL: "https://fred.stlouisfed.org/series/DGS10", ObservedAt: cutoff.Add(-time.Hour)}
	historical := ContextFact{Kind: "quote", Label: "Cotation précédente", Unit: "points", Instrument: "ES",
		URL: "https://finance.yahoo.com/quote/ES%3DF/", Value: 5900, ObservedAt: cutoff.Add(-24 * time.Hour)}
	current := []ContextFact{fact, {
		Kind: "rate", Label: "AFTER_CUTOFF", Unit: "%", Value: 4, URL: fact.URL,
		ObservedAt: cutoff.Add(time.Second),
	}}
	history := []ContextFact{historical, {
		Kind: "forecast", Label: "REJECTED_MODEL_FORECAST", Unit: "points", Value: 6122,
		Instrument: "ES", URL: historical.URL, ObservedAt: historical.ObservedAt,
	}}
	input := GenerationSources{
		Facts:   func(context.Context, time.Time) []ContextFact { return current },
		History: func(time.Time) []ContextFact { return history },
		News: func(context.Context, time.Time) []NewsFeed {
			return []NewsFeed{{Provider: sources.X, Items: []sources.Headline{{
				Text: "Titre   public horodaté", PublishedAt: cutoff.Add(-time.Minute), URL: "https://x.com/deitaone/status/1234",
			}, {
				Text: "FUTURE_NEWS", PublishedAt: cutoff.Add(time.Minute), URL: "https://x.com/deitaone/status/1235",
			}}}}
		},
	}
	quoteLoad := manualFixture(cutoff, 600, 601)
	load := func(ctx context.Context, endpoint, media string, limit int64) ([]byte, error) {
		switch endpoint {
		case fedEndpoint:
			return []byte(`<rss><channel><item><title>Fed test figure</title>
<link>https://www.federalreserve.gov/newsevents/pressreleases/monetary20261123a.htm</link>
<pubDate>Mon, 23 Nov 2026 19:00:00 GMT</pubDate></item></channel></rss>`), nil
		case beaCalendarEndpoint:
			return []byte("BEGIN:VCALENDAR\nBEGIN:VEVENT\nSUMMARY:Personal Income and Outlays\nDTSTART;TZID=America/New_York:20261127T083000\nEND:VEVENT\nEND:VCALENDAR"), nil
		}
		return quoteLoad(ctx, endpoint, media, limit)
	}
	var automaticPrompt string
	doc, err := generateWithSources(context.Background(), "", "", func(_ context.Context, prompt string) (string, error) {
		automaticPrompt = prompt
		return `{` + fixtureViews + `,"notes":"NOT_EVIDENCE_MODEL_NOTES"}`, nil
	}, load, clock, input)
	if err != nil {
		t.Fatal(err)
	}
	manual, err := prepareManual(context.Background(), "", "", fixtureReference, input, load, clock)
	if err != nil {
		t.Fatal(err)
	}
	// The callback's later changes must not affect a prepared brief.
	current[0].Value = 100
	history[0].Value = 33333
	pasted, err := manual.Finish(fixtureReply, cutoff)
	if err != nil || !reflect.DeepEqual(pasted, doc) {
		t.Fatalf("automatic and pasted analysis do not share evidence/rendering: %v", err)
	}
	const factBoundary = "Observations Yahoo Finance, CME différé"
	_, manualData, _ := strings.Cut(manual.Prompt(), factBoundary)
	_, autoData, _ := strings.Cut(automaticPrompt, factBoundary)
	if manualData == "" || manualData != autoData || !strings.Contains(autoData, "Ces repères ne sont ni des données actuelles") ||
		!strings.Contains(autoData, "Titre public horodaté") {
		t.Fatal("evidence order changed or lacked historical and source distinctions")
	}

	evidence := doc.Context
	if evidence == nil || evidence.Schema != ContextSchema || !evidence.Cutoff.Equal(cutoff) ||
		len(evidence.Instruments) != 2 || evidence.Instruments["NQ"].RTH.Date != "2026-11-23" ||
		evidence.Instruments["NQ"].Quote.Price != 20100 || evidence.Instruments["ES"].Quote.Price != 6000 {
		t.Fatal("the archive does not contain separate and timestamped NQ and ES observations")
	}
	if !reflect.DeepEqual(evidence.Facts, []ContextFact{fact}) || !reflect.DeepEqual(evidence.History, []ContextFact{historical}) {
		t.Fatal("the archive differs from selected current or historical evidence")
	}
	if len(evidence.Fed) != 1 || !evidence.FedAvailable || evidence.Fed[0].Label != "Fed test figure" ||
		len(evidence.Calendar) != 1 || evidence.Calendar[0].Source.URL != beaCalendarPage ||
		!evidence.Calendar[0].ScheduledAt.Equal(dateAt("2026-11-27T13:30:00Z")) ||
		len(evidence.News) != 1 || evidence.News[0].URL != "https://x.com/deitaone/status/1234" ||
		evidence.News[0].Excerpt != "Titre public horodaté" {
		t.Fatal("retained press, calendar or news provenance differs from the collection")
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	for _, disallowed := range []string{"AFTER_CUTOFF", "FUTURE_NEWS", "REJECTED_MODEL_FORECAST", "NOT_EVIDENCE_MODEL_NOTES"} {
		if strings.Contains(string(raw), disallowed) || strings.Contains(automaticPrompt, disallowed) {
			t.Errorf("unusable evidence entered the prompt or archive: %s", disallowed)
		}
	}
	if !strings.Contains(doc.Text, "## Repères de briefs précédents") || !strings.Contains(doc.Text, "2026-11-23 09:00 ET") {
		t.Fatal("the reader cannot distinguish historical facts")
	}
}

func TestFactBudgetAndCitationValidation(t *testing.T) {
	cutoff := dateAt("2026-11-24T14:00:00Z")
	fact := ContextFact{Kind: "market", Label: "DXY", Unit: "points", Value: 104, Instrument: "shared",
		URL: "https://finance.yahoo.com/quote/DX-Y.NYB/", ObservedAt: cutoff.Add(-time.Minute)}
	for name, change := range map[string]func(*ContextFact){
		"untrusted URL":    func(f *ContextFact) { f.URL = "https://password@example.test" },
		"secret in query":  func(f *ContextFact) { f.URL += "?token=discard" },
		"opaque fragment":  func(f *ContextFact) { f.URL += "#discard" },
		"insecure URL":     func(f *ContextFact) { f.URL = "http://example.test/" },
		"clock boundary":   func(f *ContextFact) { f.ObservedAt = cutoff },
		"bogus instrument": func(f *ContextFact) { f.Instrument = "QQQ" },
		"unbounded label":  func(f *ContextFact) { f.Label = strings.Repeat("a", 129) },
		"markdown label":   func(f *ContextFact) { f.Label = "[Unsafe](https://example.test)" },
		"invalid number":   func(f *ContextFact) { f.Value = math.Inf(1) },
		"model label":      func(f *ContextFact) { f.Kind = "view" },
	} {
		t.Run(name, func(t *testing.T) {
			candidate := fact
			change(&candidate)
			if got := selectedFacts([]ContextFact{candidate}, cutoff, maxContextFacts); len(got) != 0 {
				t.Fatalf("unsafe candidate was admitted: %s", name)
			}
		})
	}
	input := []ContextFact{fact, fact}
	for i := 0; i < 25; i++ {
		f := fact
		f.Label = fmt.Sprintf("Source %02d", i)
		input = append(input, f)
	}
	selected := selectedFacts(input, cutoff, maxContextFacts)
	if len(selected) != maxContextFacts || selected[0].Label != "DXY" || selected[0].Instrument != "" {
		t.Fatal("fact budget, scope normalization or deterministic deduplication failed")
	}
}

func TestClosedRecapArchivesLastObservationAndPublicFactsOnly(t *testing.T) {
	cutoff := dateAt("2026-11-28T15:00:00Z")
	load := func(_ context.Context, endpoint, _ string, _ int64) ([]byte, error) {
		if strings.Contains(endpoint, "NQ%3DF") {
			return seriesFixture(nq, cutoff, 20*3600, 20100, barsAt("2026-11-27T14:30:00Z", 42)), nil
		}
		return nil, errors.New("unavailable in fixture")
	}
	doc, err := generateWithSources(context.Background(), "", "", nil, load, func() time.Time { return cutoff }, GenerationSources{
		Facts: func(context.Context, time.Time) []ContextFact {
			return []ContextFact{{Kind: "commodity", Label: "WTI", Unit: "USD", Value: 68, URL: "https://finance.yahoo.com/quote/CL%3DF/",
				ObservedAt: cutoff.Add(-24 * time.Hour)}}
		},
		News: func(context.Context, time.Time) []NewsFeed {
			t.Error("closed recap contacted private sources")
			return nil
		},
	})
	if err != nil || !doc.MarketClosed || doc.Context == nil || len(doc.Context.Facts) != 1 ||
		doc.Context.Instruments["NQ"].Quote.Status != "last_observation" ||
		doc.Context.Instruments["NQ"].RTH.Date != "2026-11-27" || doc.Context.Instruments["ES"].Quote != nil ||
		strings.Contains(doc.Text, "**Vue**") {
		t.Fatalf("factual recap did not archive the correct closed coverage: %v", err)
	}
}
