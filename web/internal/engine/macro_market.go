package engine

import (
	"context"
	"encoding/json"
	"math"
	"net/url"
	"time"
)

type macroMarket struct {
	symbol string
	kind   string
	label  string
	unit   string
}

var publicMacroMarkets = [...]macroMarket{
	{"^TNX", "rate", "Rendement US à 10 ans", "%"},
	{"DX-Y.NYB", "currency", "Indice du dollar américain", "pts"},
	{"^VIX", "volatility", "VIX", "pts"},
	{"CL=F", "commodity", "Pétrole WTI · future", "USD"},
	{"GC=F", "commodity", "Or · future", "USD"},
}

// FetchPublicMacro reads the last dated headline values available from the same
// public chart source used for NQ/ES. Missing series produce no facts.
func FetchPublicMacro(ctx context.Context, cutoff time.Time) []ContextFact {
	actuals := make(chan []ContextFact, 1)
	go func() { actuals <- FetchOfficialActuals(ctx, cutoff) }()
	markets := fetchPublicMacro(ctx, cutoff, fetchPublic)
	select {
	case releases := <-actuals:
		return append(markets, releases...)
	case <-ctx.Done():
		return markets
	}
}

func fetchPublicMacro(ctx context.Context, cutoff time.Time, load fetchFunc) []ContextFact {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	type answer struct {
		index int
		fact  ContextFact
	}
	results := make(chan answer, len(publicMacroMarkets))
	for index, series := range publicMacroMarkets {
		go func() {
			symbol := url.PathEscape(series.symbol)
			payload, err := load(ctx, "https://query1.finance.yahoo.com/v8/finance/chart/"+symbol+"?range=1d&interval=15m",
				"application/json", 128<<10)
			if err != nil {
				results <- answer{index: index}
				return
			}
			results <- answer{index, decodeMacroFact(payload, series, cutoff)}
		}()
	}
	ordered := make([]ContextFact, len(publicMacroMarkets))
receiving:
	for range publicMacroMarkets {
		select {
		case result := <-results:
			ordered[result.index] = result.fact
		case <-ctx.Done():
			break receiving
		}
	}
	facts := make([]ContextFact, 0, len(ordered))
	for _, fact := range ordered {
		if fact.Label != "" {
			facts = append(facts, fact)
		}
	}
	return facts
}

func decodeMacroFact(payload []byte, series macroMarket, cutoff time.Time) ContextFact {
	var reply struct {
		Chart struct {
			Result []chartSeries `json:"result"`
		} `json:"chart"`
	}
	if json.Unmarshal(payload, &reply) != nil || len(reply.Chart.Result) != 1 {
		return ContextFact{}
	}
	meta := reply.Chart.Result[0].Meta
	observed := time.Unix(meta.RegularMarketTime, 0).UTC()
	if meta.Symbol != series.symbol || meta.RegularMarketTime <= 0 || !observed.Before(cutoff) ||
		observed.Before(cutoff.Add(-96*time.Hour)) || meta.RegularMarketPrice == 0 ||
		math.IsNaN(meta.RegularMarketPrice) || math.IsInf(meta.RegularMarketPrice, 0) ||
		(series.unit == "USD" && meta.Currency != "USD") {
		return ContextFact{}
	}
	return ContextFact{
		Kind: series.kind, Label: series.label, Unit: series.unit,
		Value: meta.RegularMarketPrice, ObservedAt: observed,
		URL: "https://finance.yahoo.com/quote/" + url.PathEscape(series.symbol) + "/",
	}
}
