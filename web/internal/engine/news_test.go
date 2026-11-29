package engine

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/sources"
)

func TestOptionalSourcePrivacy(t *testing.T) {
	items := []NewsFeed{
		{Provider: sources.Discord, Items: []sources.Headline{{Text: "extrait Test Discord", URL: "https://discord.com/channels/10/11/12"}}},
		{Provider: sources.X, Items: []sources.Headline{{Text: "contenu Test X", URL: "https://x.com/deitaone/status/4"}}},
	}
	prompt := newsPrompt(items)
	if !strings.Contains(prompt, "extrait Test Discord") || !strings.Contains(prompt, "contenu Test X") || !strings.Contains(prompt, "X · @Deitaone") || strings.Contains(prompt, "discord.com") {
		t.Fatal("prompt is missing context or includes restricted source data")
	}
	var markdown strings.Builder
	var document Document
	writeNews(&markdown, &document, items)
	if len(document.Sources) != 2 || document.Sources[1].URL != items[1].Items[0].URL ||
		strings.Contains(markdown.String(), "extrait Test Discord") || strings.Contains(markdown.String(), "contenu Test X") {
		t.Fatal("the archive should retain source links only")
	}
}

func TestXContextKeepsWalterAmongRecentPublicHeadlines(t *testing.T) {
	now := time.Now().UTC()
	var items []sources.Headline
	for i := range 8 {
		items = append(items, sources.Headline{
			Text: "Other headline", URL: fmt.Sprintf("https://x.com/other/status/%d", i+1), PublishedAt: now.Add(-time.Minute * time.Duration(i+1)),
		})
	}
	items = append(items, sources.Headline{
		Text: "Walter headline", URL: "https://x.com/deitaone/status/55", PublishedAt: now.Add(-time.Hour),
	})
	news := retainedNews([]NewsFeed{{Provider: sources.X, Items: items}}, now)
	if len(news) != 1 || len(news[0].Items) != newsReferences || news[0].Items[0].Text != "Walter headline" ||
		!strings.Contains(newsPrompt(news), "@Deitaone") {
		t.Fatal("a relevant recent Walter title was dropped before it reached the prompt")
	}
}
