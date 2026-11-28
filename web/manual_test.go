package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/engine"
)

func TestManualReplyCanBeCorrectedAndArchivedOnceWithoutAccount(t *testing.T) {
	s := testServer(t)
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	const reference = "manual-fixture"
	const finishURL = "/api/manual/finish"
	attempts := 0
	s.manual = &manualDraft{
		reference: reference, expires: time.Now().Add(time.Minute),
		finish: func(reply string, _ time.Time) (engine.Document, error) {
			attempts++
			if reply != "validated fixture assessment" {
				return engine.Document{}, engine.ErrManualReply
			}
			return engine.Sample(), nil
		},
	}
	valid := `{"reference":"` + reference + `","reply":"validated fixture assessment"}`
	if w := request(s, "POST", "/api/manual/prepare", `{}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("preparation without a local session returned HTTP %d", w.Code)
	}
	if w := request(s, "POST", finishURL, valid, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("finish without a local session returned HTTP %d", w.Code)
	}
	older := strings.Replace(valid, reference, "previous-reference", 1)
	if w := request(s, "POST", finishURL, older, cookie); w.Code != http.StatusGone || attempts != 0 {
		t.Fatal("old response selected or consumed the current draft")
	}
	s.busy = true
	if w := request(s, "POST", finishURL, valid, cookie); w.Code != http.StatusConflict || attempts != 0 || s.manual == nil {
		t.Fatal("a busy app used or expired the current draft")
	}
	s.busy = false
	if w := request(s, "POST", finishURL, `{"reference":"`+reference+`","reply":"invalid"}`, cookie); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("failed to reject invalid response: HTTP %d", w.Code)
	}
	w := request(s, "POST", finishURL, valid, cookie)
	var brief struct {
		ID string `json:"id"`
	}
	if w.Code != http.StatusCreated || json.Unmarshal(w.Body.Bytes(), &brief) != nil || brief.ID == "" {
		t.Fatalf("corrected reply was not archived: HTTP %d", w.Code)
	}
	if w := request(s, "GET", "/api/briefs/"+brief.ID+"/export", "", cookie); w.Code != http.StatusOK ||
		!strings.Contains(w.Header().Get("Content-Type"), "text/html") || strings.Contains(w.Body.String(), "validated fixture assessment") {
		t.Fatal("the HTML export is missing or exposes the raw reply")
	}
	if w := request(s, "POST", finishURL, valid, cookie); w.Code != http.StatusGone || attempts != 2 {
		t.Fatal("the same draft can be archived more than once")
	}
}

func TestManualReplyRejectsExpiredDraftWithoutRendering(t *testing.T) {
	s := testServer(t)
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	s.manual = &manualDraft{reference: "past", expires: time.Now().Add(-time.Second), finish: func(string, time.Time) (engine.Document, error) {
		t.Fatal("expired draft reached the parser")
		return engine.Document{}, nil
	}}
	w := request(s, "POST", "/api/manual/finish", `{"reference":"past","reply":"valid-looking response"}`, cookie)
	if w.Code != http.StatusGone || s.manual != nil {
		t.Fatalf("expired draft still active: HTTP %d", w.Code)
	}
}
