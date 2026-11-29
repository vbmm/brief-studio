package engine

import (
	"context"
	"html"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// FetchOfficialActuals collects dated BLS release observations, not forecasts or
// latest revised time series. Availability is best effort: blocked, stale or
// unrecognized releases yield no facts. Saved snapshots are needed for replay;
// the agency can correct an archived publication in place.
func FetchOfficialActuals(ctx context.Context, cutoff time.Time) []ContextFact {
	return fetchOfficialActuals(ctx, cutoff, fetchPublic)
}

func fetchOfficialActuals(ctx context.Context, cutoff time.Time, load fetchFunc) []ContextFact {
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	type result struct {
		index int
		facts []ContextFact
	}
	answers := make(chan result, 2)
	for index, provider := range []string{"cpi", "empsit"} {
		go func() {
			body, err := load(ctx, "https://www.bls.gov/news.release/"+provider+".nr0.htm", "text/html", 512_000)
			var facts []ContextFact
			if err == nil {
				facts = decodeOfficialActuals(body, provider, cutoff)
			}
			answers <- result{index, facts}
		}()
	}
	ordered := make([][]ContextFact, 2)
	for range 2 {
		select {
		case answer := <-answers:
			ordered[answer.index] = answer.facts
		case <-ctx.Done():
			return append(ordered[0], ordered[1]...)
		}
	}
	return append(ordered[0], ordered[1]...)
}

var (
	actualTags        = regexp.MustCompile(`(?s)<[^>]*>`)
	actualHidden      = regexp.MustCompile(`(?is)<(?:script|style)\b[^>]*>.*?</(?:script|style)>`)
	actualStamp       = regexp.MustCompile(`(?i)embargoed until(?:\s+USDL-\d+-\d+)?\s+(\d{1,2}:\d{2})\s+(a\.m\.|p\.m\.)\s+\(ET\)\s+(Monday|Tuesday|Wednesday|Thursday|Friday|Saturday|Sunday),\s+([A-Za-z]+ \d{1,2}, \d{4})`)
	actualCPIHeading  = regexp.MustCompile(`CONSUMER PRICE INDEX\s*[-–—]+\s*([A-Z]+)\s+(\d{4})`)
	actualJobsHeading = regexp.MustCompile(`THE EMPLOYMENT SITUATION\s*[-–—]+\s*([A-Z]+)\s+(\d{4})`)
	actualCPILead     = regexp.MustCompile(`^\s*The Consumer Price Index for All Urban Consumers \(CPI-U\) (increased|rose|decreased|declined|fell) ([0-9]+\.[0-9]+) percent on a seasonally adjusted basis in ([A-Za-z]+)\b`)
	actualCoreLead    = regexp.MustCompile(`The index for all items less food and energy (increased|rose|decreased|declined|fell) ([0-9]+\.[0-9]+) percent in ([A-Za-z]+)\b`)
	actualJobsLead    = regexp.MustCompile(`^\s*Total nonfarm payroll employment (increased|rose|decreased|declined|fell) by ([0-9]{1,3}(?:,[0-9]{3})*|[0-9]+) in ([A-Za-z]+)\b`)
)

func decodeOfficialActuals(payload []byte, provider string, cutoff time.Time) []ContextFact {
	if provider != "cpi" && provider != "empsit" {
		return nil
	}
	text := actualHidden.ReplaceAllString(string(payload), " ")
	text = strings.Join(strings.Fields(html.UnescapeString(actualTags.ReplaceAllString(text, " "))), " ")
	stamps := actualStamp.FindAllStringSubmatchIndex(text, -1)
	if len(stamps) != 1 {
		return nil
	}
	stamp := actualStamp.FindStringSubmatch(text)
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		return nil
	}
	meridiem := "AM"
	if strings.EqualFold(stamp[2], "p.m.") {
		meridiem = "PM"
	}
	published, err := time.ParseInLocation("January 2, 2006 3:04 PM", stamp[4]+" "+stamp[1]+" "+meridiem, loc)
	if err != nil || published.Weekday().String() != stamp[3] || !published.Before(cutoff) || published.Before(cutoff.Add(-45*24*time.Hour)) {
		return nil
	}
	// Only inspect the release body after its verified embargo timestamp. This
	// excludes navigation, snippets, previous releases and next-release dates.
	body := text[stamps[0][1]:]
	heading := actualCPIHeading
	if provider == "empsit" {
		heading = actualJobsHeading
	}
	matches := heading.FindAllStringSubmatchIndex(body, -1)
	if len(matches) != 1 {
		return nil
	}
	match := matches[0]
	month := body[match[2]:match[3]]
	period, err := time.Parse("January 2006", strings.ToLower(month)+" "+body[match[4]:match[5]])
	if err != nil {
		return nil
	}
	// Monthly releases must describe a completed recent month, never a forecast.
	releaseMonth := time.Date(published.Year(), published.Month(), 1, 0, 0, 0, 0, time.UTC)
	if !period.Before(releaseMonth) || period.Before(releaseMonth.AddDate(0, -3, 0)) {
		return nil
	}
	body = body[match[1]:]
	if len(body) > 2500 {
		body = body[:2500]
	}
	url := "https://www.bls.gov/news.release/archives/" + provider + "_" + published.Format("01022006") + ".htm"
	var facts []ContextFact
	add := func(pattern *regexp.Regexp, label, unit string) {
		metric := pattern.FindStringSubmatch(body)
		if len(metric) != 4 || !strings.EqualFold(metric[3], month) {
			return
		}
		value, err := strconv.ParseFloat(strings.ReplaceAll(metric[2], ",", ""), 64)
		if err != nil {
			return
		}
		if metric[1] == "decreased" || metric[1] == "declined" || metric[1] == "fell" {
			value = -value
		}
		facts = append(facts, ContextFact{Kind: "macro", Label: "BLS · " + label + " · " + period.Format("2006-01") + " · publication", Value: value, Unit: unit, URL: url, ObservedAt: published.UTC()})
	}
	if provider == "cpi" {
		add(actualCPILead, "CPI mensuel désaisonnalisé", "%")
		// Core is accepted only alongside a valid same-period headline statement.
		if len(facts) > 0 {
			add(actualCoreLead, "CPI sous-jacent mensuel désaisonnalisé", "%")
		}
	} else {
		add(actualJobsLead, "variation mensuelle des emplois non agricoles désaisonnalisée", "jobs")
	}
	return facts
}
