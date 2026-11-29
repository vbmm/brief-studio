package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseNoticeVersionLifecycle(t *testing.T) {
	dir := t.TempDir()
	for _, step := range []struct {
		version  string
		existing bool
		unread   bool
	}{
		{"0.6.0", false, false},
		{"0.6.0", true, false},
		{"0.6.1", true, true},
		{"0.6.0", true, false},
		{"0.6.1", true, true},
	} {
		notice := newReleaseNotice(step.version)
		if err := notice.load(dir, step.existing); err != nil {
			t.Fatal(err)
		}
		if notice.state.Version != step.version || notice.state.Unread != step.unread || len(notice.state.Highlights) == 0 {
			t.Fatalf("unexpected notice for %s: %+v", step.version, notice.state)
		}
	}
}

func TestReleaseNotesAcknowledgement(t *testing.T) {
	s := testServer(t)
	dir := filepath.Dir(s.library.dir)
	const installed = "0.6.0"
	const path = "/api/release-notes/seen"
	const body = `{"version":"0.6.0"}`
	guide := filepath.Join(dir, "onboarding.json")
	if err := writeProfileJSON(guide, onboardingState{Complete: true}); err != nil {
		t.Fatal(err)
	}
	s.onboardingComplete = readOnboarding(dir)
	s.releaseNotice = newReleaseNotice(installed)
	if err := s.releaseNotice.load(dir, true); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	readState := func(unread bool) {
		t.Helper()
		response := request(s, "GET", "/api/state", "", cookie)
		var state struct {
			OnboardingComplete bool              `json:"onboardingComplete"`
			ReleaseNotes       releaseNotesState `json:"releaseNotes"`
		}
		if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &state) != nil ||
			!state.OnboardingComplete || state.ReleaseNotes.Unread != unread || state.ReleaseNotes.Version != installed ||
			state.ReleaseNotes.URL != "https://github.com/vbmm/brief-studio/releases" {
			t.Fatalf("unexpected app state: %s", response.Body.String())
		}
	}
	readState(true)
	if w := request(s, "POST", path, body, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("acknowledgement without session: %d", w.Code)
	}
	r := httptest.NewRequest("POST", s.origin+path, strings.NewReader(body))
	r.AddCookie(cookie)
	r.Header.Set("X-BriefStudio-Request", "1")
	r.Header.Set("Origin", "https://example.invalid")
	w := httptest.NewRecorder()
	s.handler().ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin acknowledgement: %d", w.Code)
	}
	if w := request(s, "POST", path, `{"version":"0.6.1"}`, cookie); w.Code != http.StatusBadRequest {
		t.Fatalf("acknowledgement of wrong version: %d", w.Code)
	}
	readState(true)
	for range 2 {
		if w := request(s, "POST", path, body, cookie); w.Code != http.StatusNoContent {
			t.Fatalf("acknowledgement status: %d", w.Code)
		}
	}
	readState(false)
	reopened := newReleaseNotice(installed)
	if err := reopened.load(dir, true); err != nil || reopened.state.Unread || !readOnboarding(dir) {
		t.Fatalf("read status or onboarding was not retained after reopening: %v", err)
	}
}

func TestReleaseNotesFailedSaveDoesNotMarkRead(t *testing.T) {
	s := testServer(t)
	dir := filepath.Dir(s.library.dir)
	s.releaseNotice = newReleaseNotice("0.6.0")
	if err := s.releaseNotice.load(dir, true); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, releaseReceiptFile)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	w := request(s, "POST", "/api/release-notes/seen", `{"version":"0.6.0"}`, cookie)
	if w.Code != http.StatusInternalServerError || !s.releaseNotice.state.Unread {
		t.Fatalf("failed save must keep the notice unread: %d", w.Code)
	}
}
