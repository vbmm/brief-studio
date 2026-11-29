package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/engine"
	"briefstudio/web/internal/modelapi"
)

func TestLastGenerationProfileAndSuccessfulManualImport(t *testing.T) {
	s := testServer(t)
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	path := filepath.Join(filepath.Dir(s.library.dir), generationPreferencesFile)
	s.generationPreferencesPath = path
	want := selectedGeneration(string(modelapi.Claude), "claude-fixture", engine.PublicGEX)
	s.rememberGeneration(want)

	wire, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(wire, &keys); err != nil || len(keys) != 3 || keys["provider"] == nil || keys["model"] == nil || keys["gexMode"] == nil {
		t.Fatalf("unexpected fields in preferences file: %q (%v)", wire, err)
	}
	if restored := readGenerationPreferences(path); restored == nil || *restored != want {
		t.Fatalf("reopened preferences = %#v, want %#v", restored, want)
	}
	if state := request(s, "GET", "/api/state", "", cookie); !strings.Contains(state.Body.String(), `"lastGeneration":{"provider":"claude","model":"claude-fixture","gexMode":"public"}`) {
		t.Fatalf("authenticated state does not expose the saved settings: %s", state.Body.String())
	}

	draftSettings := selectedGeneration(manualWriter, "", engine.WithoutGEX)
	s.manual = &manualDraft{
		reference: "fixture-reference", expires: time.Now().Add(time.Minute), settings: draftSettings,
		finish: func(reply string, _ time.Time) (engine.Document, error) {
			if reply != "fixture-reply" {
				return engine.Document{}, engine.ErrManualExpired
			}
			return engine.Sample(), nil
		},
	}
	finish := func(reply string) *httptest.ResponseRecorder {
		t.Helper()
		return request(s, "POST", "/api/manual/finish", `{"reference":"fixture-reference","reply":"`+reply+`"}`, cookie)
	}
	if failed := finish("invalid"); failed.Code != http.StatusGone {
		t.Fatalf("invalid import returned %d: %s", failed.Code, failed.Body.String())
	}
	if restored := readGenerationPreferences(path); restored == nil || *restored != want {
		t.Fatalf("failed import changed the previous settings: %#v", restored)
	}
	if imported := finish("fixture-reply"); imported.Code != http.StatusCreated {
		t.Fatalf("validated import returned %d: %s", imported.Code, imported.Body.String())
	}
	if restored := readGenerationPreferences(path); restored == nil || *restored != draftSettings {
		t.Fatalf("successful import saved %#v, want %#v", restored, draftSettings)
	}
	wire, err = os.ReadFile(path)
	if err != nil || strings.Contains(string(wire), "fixture-reply") || strings.Contains(string(wire), "fixture-reference") || strings.Contains(string(wire), `"model"`) {
		t.Fatalf("draft details leaked into last generation settings: %q (%v)", wire, err)
	}
}

func TestQuickGenerationRejectsStaleSettingsAndDraftBeforeBilling(t *testing.T) {
	s, cookie, _, api := setupProviderServer(t)
	if err := s.modelKeys.Set(modelapi.Claude, claudeFixtureKey); err != nil {
		t.Fatal(err)
	}
	want := selectedGeneration(string(modelapi.Claude), "claude-fixture", engine.WithoutGEX)
	s.rememberGeneration(want)
	marketOpen := time.Date(2026, time.November, 30, 17, 0, 0, 0, time.UTC)
	stale := want
	stale.GEXMode = engine.PublicGEX
	w := httptest.NewRecorder()
	if s.checkQuickGeneration(w, stale, false, marketOpen) || w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "réglages du dernier brief ont changé") {
		t.Fatalf("stale quick configuration returned %d: %s", w.Code, w.Body.String())
	}
	const quick = `{"provider":"claude","model":"claude-fixture","gexMode":"without","quick":true}`
	s.manual = &manualDraft{reference: "unchanged", expires: time.Now().Add(time.Minute)}
	if got := request(s, "POST", "/api/generate", quick, cookie); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "brouillon est en cours") {
		t.Fatalf("quick generation could overlap an active draft: %d %s", got.Code, got.Body.String())
	}
	if got := request(s, "POST", "/api/manual/prepare", `{"gexMode":"without","quick":true}`, cookie); got.Code != http.StatusConflict || !strings.Contains(got.Body.String(), "brouillon est en cours") {
		t.Fatalf("quick prompt could replace an active draft: %d %s", got.Code, got.Body.String())
	}
	if len(api.catalogCalls) != 0 || api.responded != "" || s.manual.reference != "unchanged" {
		t.Fatal("rejected quick request touched the provider or the active draft")
	}
}
