package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Structural excerpts from BLS CPI/Employment Situation summaries retrieved
// 2026-11-29. October CPI YoY is explicitly unavailable in the source; no annual
// actual is manufactured. These are offline fixtures, not a live reachability test.
const officialCPIFixture = `<html><pre>Transmission of material in this release is embargoed until
8:30 a.m. (ET) Tuesday, November 10, 2026 USDL-26-1685
CONSUMER PRICE INDEX - OCTOBER 2026
The Consumer Price Index for All Urban Consumers (CPI-U) increased 0.4 percent on a seasonally adjusted basis in October
 after rising 0.6 percent in September, the U.S. Bureau of Labor Statistics reported today.
The index for shelter rose 0.3 percent in October.
The index for all items less food and energy rose 0.3 percent in October, as it did in September and August.
BLS cannot publish 12-month percent changes for October 2026 for indexes where October 2025 data are unavailable.
</pre></html>`
const officialJobsFixture = `<pre>Transmission of material in this news release is embargoed until USDL-26-1632
8:30 a.m. (ET) Friday, November 6, 2026
THE EMPLOYMENT SITUATION - OCTOBER 2026
Total nonfarm payroll employment rose by 165,000 in October, and the unemployment rate changed little at 4.1 percent.
The change in total nonfarm payroll employment for September was revised to 999,000.</pre>`

func TestOfficialActualsSourceDatedValues(t *testing.T) {
	cutoff := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	cpi := decodeOfficialActuals([]byte(officialCPIFixture), "cpi", cutoff)
	if len(cpi) != 2 || cpi[0].Value != 0.4 || cpi[1].Value != 0.3 {
		t.Fatalf("CPI: %+v", cpi)
	}
	jobs := decodeOfficialActuals([]byte(officialJobsFixture), "empsit", cutoff)
	if len(jobs) != 1 || jobs[0].Value != 165000 || jobs[0].Unit != "jobs" {
		t.Fatalf("jobs: %+v", jobs)
	}
	for _, fact := range append(cpi, jobs...) {
		if fact.Kind != "macro" || !strings.Contains(fact.Label, "2026-10") || !fact.ObservedAt.Before(cutoff) {
			t.Fatalf("missing provenance: %+v", fact)
		}
	}
	if !cpi[0].ObservedAt.Equal(time.Date(2026, 11, 10, 13, 30, 0, 0, time.UTC)) || cpi[0].URL != "https://www.bls.gov/news.release/archives/cpi_11102026.htm" {
		t.Fatalf("wrong publication: %+v", cpi[0])
	}
}

func TestOfficialActualsFailClosed(t *testing.T) {
	cutoff := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	for name, body := range map[string]string{
		"blocked":                 "<html>Access denied</html>",
		"missing timestamp":       strings.Replace(officialCPIFixture, "embargoed until", "available now", 1),
		"wrong weekday":           strings.Replace(officialCPIFixture, "Tuesday", "Wednesday", 1),
		"future":                  strings.ReplaceAll(officialCPIFixture, "2026", "2027"),
		"old":                     strings.ReplaceAll(officialCPIFixture, "2026", "2025"),
		"future reference period": strings.Replace(officialCPIFixture, "OCTOBER 2026", "DECEMBER 2026", 1),
		"metric period mismatch":  strings.Replace(officialCPIFixture, "basis in October", "basis in September", 1),
		"forecast":                strings.Replace(officialCPIFixture, "(CPI-U) increased", "(CPI-U) is expected to increase", 1),
		"duplicate timestamp":     officialCPIFixture + officialCPIFixture,
		"missing actual":          strings.Replace(officialCPIFixture, "increased 0.4", "increased —", 1),
		"invalid date":            strings.Replace(officialCPIFixture, "November 10,", "November 40,", 1),
	} {
		t.Run(name, func(t *testing.T) {
			if got := decodeOfficialActuals([]byte(body), "cpi", cutoff); len(got) != 0 {
				t.Fatalf("accepted invalid evidence: %+v", got)
			}
		})
	}
	release := time.Date(2026, 11, 10, 13, 30, 0, 0, time.UTC)
	for _, when := range []time.Time{release.Add(-time.Second), release, release.Add(46 * 24 * time.Hour)} {
		if got := decodeOfficialActuals([]byte(officialCPIFixture), "cpi", when); len(got) != 0 {
			t.Fatalf("cutoff accepted: %+v", got)
		}
	}
}

func TestOfficialActualsNegativeZeroAndSummerTime(t *testing.T) {
	cutoff := time.Date(2026, 7, 15, 0, 0, 0, 0, time.UTC)
	fixture := strings.NewReplacer("Tuesday, November 10, 2026", "Tuesday, July 14, 2026", "OCTOBER 2026", "JUNE 2026", "October", "June", "increased 0.4", "decreased 0.4", "rose 0.3", "rose 0.0").Replace(officialCPIFixture)
	facts := decodeOfficialActuals([]byte(fixture), "cpi", cutoff)
	if len(facts) != 2 || facts[0].Value != -0.4 || facts[1].Value != 0 || facts[0].ObservedAt.Hour() != 12 {
		t.Fatalf("signed values / DST: %+v", facts)
	}
	jobs := strings.Replace(officialJobsFixture, "rose by 165,000", "fell by 165,000", 1)
	facts = decodeOfficialActuals([]byte(jobs), "empsit", time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC))
	if len(facts) != 1 || facts[0].Value != -165000 {
		t.Fatalf("negative jobs: %+v", facts)
	}
}

func TestFetchOfficialActualsPartialFailure(t *testing.T) {
	cutoff := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	load := func(ctx context.Context, url, accept string, limit int64) ([]byte, error) {
		if accept != "text/html" || limit != 512_000 {
			t.Errorf("unexpected request: %s %d", accept, limit)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Error("unbounded context")
		}
		switch url {
		case "https://www.bls.gov/news.release/cpi.nr0.htm":
			return nil, errors.New("403")
		case "https://www.bls.gov/news.release/empsit.nr0.htm":
			return []byte(officialJobsFixture), nil
		default:
			t.Errorf("unexpected endpoint: %s", url)
			return nil, errors.New("unexpected")
		}
	}
	facts := fetchOfficialActuals(context.Background(), cutoff, load)
	if len(facts) != 1 || facts[0].Value != 165000 {
		t.Fatalf("partial failure: %+v", facts)
	}
	none := fetchOfficialActuals(context.Background(), cutoff, func(context.Context, string, string, int64) ([]byte, error) { return nil, errors.New("offline") })
	if none != nil {
		t.Fatalf("expected nil when unavailable: %+v", none)
	}
}

func TestFetchOfficialActualsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	got := fetchOfficialActuals(ctx, time.Now(), func(ctx context.Context, _ string, _ string, _ int64) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	if len(got) != 0 || time.Since(start) > time.Second {
		t.Fatalf("cancellation failed: %+v", got)
	}
}
