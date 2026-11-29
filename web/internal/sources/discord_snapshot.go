package sources

import (
	"errors"
	"slices"
	"strings"
	"time"
)

const DiscordSnapshotSchema = "brief-studio/discord-snapshot/v1"

type DiscordSnapshot struct {
	Schema     string                   `json:"schema"`
	ObservedAt time.Time                `json:"observedAt"`
	Messages   []DiscordSnapshotMessage `json:"messages"`
}

type DiscordSnapshotMessage struct {
	URL         string    `json:"url"`
	PublishedAt time.Time `json:"publishedAt"`
	Text        string    `json:"text"`
}

func (snapshot DiscordSnapshot) Validate(now time.Time) error {
	invalid := errors.New("Fichier Discord invalide. Chaque message doit avoir un permalien, une date et un extrait.")
	if snapshot.Schema != DiscordSnapshotSchema || snapshot.ObservedAt.IsZero() ||
		snapshot.ObservedAt.After(now) || snapshot.Messages == nil || len(snapshot.Messages) > discordMessageLimit {
		return invalid
	}
	for _, message := range snapshot.Messages {
		channel, guild, err := parseDiscordTarget(message.URL)
		prefix := discordLinks + guild + "/" + channel + "/"
		id, hasPrefix := strings.CutPrefix(message.URL, prefix)
		excerpt, _ := discordExcerpt(discordMessage{Content: message.Text})
		if err != nil || guild == "" || !hasPrefix || !discordSnowflake(id) ||
			message.PublishedAt.IsZero() || message.PublishedAt.After(snapshot.ObservedAt) ||
			excerpt == "" || len(message.Text) > 1024 {
			return invalid
		}
	}
	return nil
}

func (snapshot DiscordSnapshot) Stale(now time.Time) bool {
	return snapshot.ObservedAt.After(now) || snapshot.ObservedAt.Before(now.Add(-discordLookback))
}

func (snapshot DiscordSnapshot) Headlines(now time.Time) []Headline {
	if snapshot.Stale(now) {
		return nil
	}
	items := make([]Headline, 0, len(snapshot.Messages))
	seen := make(map[string]bool, len(snapshot.Messages))
	earliest := now.Add(-discordLookback)
	for _, message := range snapshot.Messages {
		if seen[message.URL] || message.PublishedAt.Before(earliest) || message.PublishedAt.After(now) {
			continue
		}
		excerpt, _ := discordExcerpt(discordMessage{Content: message.Text})
		if excerpt != "" {
			seen[message.URL] = true
			items = append(items, Headline{Text: excerpt, URL: message.URL, PublishedAt: message.PublishedAt.UTC()})
		}
	}
	slices.SortStableFunc(items, func(a, b Headline) int { return b.PublishedAt.Compare(a.PublishedAt) })
	return items
}
