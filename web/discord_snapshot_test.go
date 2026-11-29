package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/sources"
)

func TestDiscordImportSuppliesDatedExcerptsWithoutABot(t *testing.T) {
	s := testServer(t)
	s.sourceSettings = openSourceStore(t.TempDir())
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	now := time.Now().UTC()
	snapshot := sources.DiscordSnapshot{
		Schema: sources.DiscordSnapshotSchema, ObservedAt: now.Add(-time.Minute),
		Messages: []sources.DiscordSnapshotMessage{
			{
				URL:         "https://discord.com/channels/111111111111111111/222222222222222222/333333333333333333",
				PublishedAt: now.Add(-time.Hour), Text: "Neutral import fixture",
			},
		},
	}
	const route = "/api/sources/discord/snapshot"
	raw, _ := json.Marshal(snapshot)
	if w := request(s, "POST", route, string(raw), nil); w.Code != http.StatusUnauthorized {
		t.Fatal("anonymous request wrote a source")
	}
	if w := request(s, "POST", route, string(raw), cookie); w.Code != http.StatusOK ||
		!strings.Contains(w.Body.String(), `"count":1`) || strings.Contains(w.Body.String(), "Neutral import fixture") {
		t.Fatalf("unexpected source response: HTTP %d", w.Code)
	}
	feeds := s.gatherOptionalNews(context.Background(), now)
	if len(feeds) != 1 || feeds[0].Provider != sources.Discord || len(feeds[0].Items) != 1 ||
		feeds[0].Items[0].Text != "Neutral import fixture" || feeds[0].Items[0].URL != snapshot.Messages[0].URL {
		t.Fatal("the authorized import did not contribute prompt evidence")
	}
	malformed := strings.Replace(string(raw), "discord.com", "example.invalid", 1)
	if w := request(s, "POST", route, malformed, cookie); w.Code != http.StatusBadRequest {
		t.Fatal("arbitrary link was accepted as Discord")
	}
	if w := request(s, "POST", route, `{"remove":true}`, cookie); w.Code != http.StatusOK ||
		len(s.gatherOptionalNews(context.Background(), now)) != 0 {
		t.Fatal("removed snapshot still feeds brief context")
	}
}
