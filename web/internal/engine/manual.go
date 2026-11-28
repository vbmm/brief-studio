package engine

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
)

var (
	ErrManualMarketClosed = errors.New("Le marché est fermé. Ouvre Nouveau brief pour préparer un récapitulatif factuel.")
	ErrManualExpired      = errors.New("Les cotations de cette demande ne sont plus assez récentes. Prépare une nouvelle demande.")
	ErrManualReply        = errors.New("Colle le JSON complet de la réponse, avec la référence exacte et les lectures NQ et ES.")
)

const (
	manualLifetime = 15 * time.Minute
	maxManualBytes = 128 << 10
)

var manualReference = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ManualBrief holds the observations used to prepare a prompt until the
// matching response can be pasted back. Only validated labels enter the brief.
type ManualBrief struct {
	brief     collectedBrief
	reference string
	prompt    string
	expiresAt time.Time
}

func PrepareManual(ctx context.Context, note, sourceURL, reference string, input GenerationSources) (*ManualBrief, error) {
	return prepareManual(ctx, note, sourceURL, reference, input, fetchPublic, time.Now)
}

func prepareManual(ctx context.Context, note, sourceURL, reference string, input GenerationSources, load fetchFunc, now func() time.Time) (*ManualBrief, error) {
	if !manualReference.MatchString(reference) {
		return nil, ErrManualReply
	}
	brief, err := newCollectedBrief(ctx, note, sourceURL, now)
	if err != nil {
		return nil, err
	}
	if brief.marketClosed {
		return nil, ErrManualMarketClosed
	}
	if err := brief.collect(ctx, load, input); err != nil {
		return nil, err
	}

	expiresAt := brief.cutoff.Add(manualLifetime)
	for _, obs := range brief.observations {
		if obs.quote != nil && obs.quote.time.Add(quoteAgeLimit).Before(expiresAt) {
			expiresAt = obs.quote.time.Add(quoteAgeLimit)
		}
	}
	brief.freezeInputs()
	prompt := brief.prompt(reference)
	if len(prompt) > maxManualBytes {
		return nil, errors.New("La demande est trop longue à copier. Réduis le contexte et prépare une nouvelle demande.")
	}
	manual := &ManualBrief{brief: brief, reference: reference, prompt: prompt, expiresAt: expiresAt}
	if err := manual.checkTime(now()); err != nil {
		return nil, err
	}
	return manual, nil
}

func (m *ManualBrief) Prompt() string { return m.prompt }

func (m *ManualBrief) ExpiresAt() time.Time { return m.expiresAt }

func (m *ManualBrief) checkTime(now time.Time) error {
	if MarketClosed(now) {
		return ErrManualMarketClosed
	}
	if now.IsZero() || now.Before(m.brief.cutoff) || !now.Before(m.expiresAt) {
		return ErrManualExpired
	}
	return nil
}

func (m *ManualBrief) Finish(reply string, now time.Time) (Document, error) {
	if err := m.checkTime(now); err != nil {
		return Document{}, err
	}
	fields, ok := exactObject(assessmentJSON(reply), "reference", "nq", "es")
	if !ok {
		return Document{}, ErrManualReply
	}
	var reference string
	if json.Unmarshal(fields["reference"], &reference) != nil || reference != m.reference {
		return Document{}, ErrManualReply
	}
	var views assessment
	for _, inst := range []struct {
		key  string
		view *modelView
	}{{"nq", &views.NQ}, {"es", &views.ES}} {
		raw := fields[inst.key]
		if _, ok := exactObject(string(raw), "view", "watch"); !ok ||
			json.Unmarshal(raw, inst.view) != nil || !inst.view.valid() {
			return Document{}, ErrManualReply
		}
	}
	return m.brief.document(views, now), nil
}

// A pasted reply is untrusted text. Reject unknown, repeated or missing fields
// rather than relying on json.Unmarshal's last-key-wins behavior.
func exactObject(raw string, names ...string) (map[string]json.RawMessage, bool) {
	d := json.NewDecoder(strings.NewReader(raw))
	token, err := d.Token()
	if err != nil || token != json.Delim('{') {
		return nil, false
	}
	fields := make(map[string]json.RawMessage, len(names))
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok || !slices.Contains(names, key) || fields[key] != nil {
			return nil, false
		}
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return nil, false
		}
		fields[key] = value
	}
	token, err = d.Token()
	return fields, err == nil && token == json.Delim('}') && len(fields) == len(names) && d.Decode(new(any)) == io.EOF
}

func (b *collectedBrief) freezeInputs() {
	// The fetchers own the public feed data. Optional sources can return
	// borrowed slices and pointers, which must not affect the later render.
	b.news = slices.Clone(b.news)
	for i := range b.news {
		b.news[i].Items = slices.Clone(b.news[i].Items)
	}
	for symbol, input := range b.market.instruments {
		if g := input.Gamma; g != nil {
			owned := *g
			owned.Flip, owned.CallWall, owned.PutWall = copyPrice(g.Flip), copyPrice(g.CallWall), copyPrice(g.PutWall)
			input.Gamma = &owned
		}
		if v := input.Levels; v != nil {
			owned := *v
			owned.POC, owned.VAH, owned.VAL, owned.VWAP = copyPrice(v.POC), copyPrice(v.VAH), copyPrice(v.VAL), copyPrice(v.VWAP)
			input.Levels = &owned
		}
		b.market.instruments[symbol] = input
	}
}

func copyPrice(p *float64) *float64 {
	if p == nil {
		return nil
	}
	owned := *p
	return &owned
}
