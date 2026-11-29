package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/engine"
)

func TestKnowledgeKeepsInputEvidenceLocalAndUsesOnlyPriorFacts(t *testing.T) {
	s := testServer(t)
	now := time.Now().UTC().Truncate(time.Second)
	publicURL := "https://example.org/market"
	doc := engine.Sample()
	doc.GeneratedAt = now.Add(-time.Hour).Format(time.RFC3339)
	observed := now.Add(-2 * time.Hour)
	doc.Context = &engine.ContextSnapshot{
		Schema: engine.ContextSchema, Cutoff: observed,
		Facts: []engine.ContextFact{
			{Kind: "rate", Label: "Treasury fixture", Value: 4, Unit: "%", URL: publicURL, ObservedAt: observed.Add(-time.Minute)},
			{Kind: "rate", Label: "Post-cutoff fixture", Value: 5, Unit: "%", URL: publicURL, ObservedAt: observed.Add(time.Minute)},
		},
		News: []engine.ContextArticle{{Source: "Discord", Excerpt: "private context fixture"}},
	}
	id, err := s.library.save(doc)
	if err != nil {
		t.Fatal(err)
	}
	future := doc
	future.GeneratedAt = now.Add(time.Hour).Format(time.RFC3339)
	if _, err := s.library.save(future); err != nil {
		t.Fatal(err)
	}
	legacy := doc
	legacy.Context = nil
	if _, err := s.library.save(legacy); err != nil {
		t.Fatal(err)
	}
	facts := s.library.priorEvidence(now)
	if len(facts) != 1 || facts[0].URL != publicURL || facts[0].ObservedAt.After(observed) {
		t.Fatal("historical evidence is incomplete or includes entries not yet available")
	}
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	w := request(s, "GET", "/api/knowledge", "", cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"snapshots":1`) || strings.Contains(w.Body.String(), "private context fixture") {
		t.Fatalf("unexpected knowledge index: HTTP %d", w.Code)
	}
	w = request(s, "GET", "/api/briefs/"+id+"/export", "", cookie)
	payload := regexp.MustCompile(`id="embedded-brief"[^>]*>([A-Za-z0-9+/=]+)</script>`).FindStringSubmatch(w.Body.String())
	if w.Code != http.StatusOK || len(payload) != 2 {
		t.Fatalf("expected portable brief export: HTTP %d", w.Code)
	}
	raw, err := base64.StdEncoding.DecodeString(payload[1])
	var exported engine.Document
	if err != nil || json.Unmarshal(raw, &exported) != nil || exported.Context != nil || exported.Title != doc.Title {
		t.Fatal("export should keep the rendered brief and omit local-only evidence")
	}
}

func TestOnboardingPersistsByProfile(t *testing.T) {
	s := testServer(t)
	dir := filepath.Dir(s.library.dir)
	if readOnboarding(dir) {
		t.Fatal("fresh profile inherited a completion marker")
	}
	if w := request(s, "POST", "/api/onboarding", `{}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatal("anonymous request wrote an onboarding preference")
	}
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	if w := request(s, "POST", "/api/onboarding", `{}`, cookie); w.Code != http.StatusNoContent || !readOnboarding(dir) {
		t.Fatalf("onboarding completion was lost: HTTP %d", w.Code)
	}
	if w := request(s, "GET", "/api/state", "", cookie); !strings.Contains(w.Body.String(), `"onboardingComplete":true`) {
		t.Fatal("completed guide remains shown on startup")
	}
}
