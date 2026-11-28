package modelapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Model struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
}

const (
	pageSize = 50
	maxPages = 10
)

var modelID = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._-]{0,126}[a-z0-9])?$`)

func validModel(p Provider, id string) bool {
	if !modelID.MatchString(id) {
		return false
	}
	if p == Claude {
		return strings.HasPrefix(id, "claude-")
	}
	if p != Gemini || !strings.HasPrefix(id, "gemini-") {
		return false
	}
	// generateContent alone does not establish text output: Gemini image,
	// audio and specialist models can advertise the same method.
	for _, segment := range strings.Split(id, "-") {
		switch segment {
		case "image", "banana", "tts", "audio", "live", "transcribe", "omni", "robotics",
			"computer", "embedding", "embeddings", "deep", "decision":
			return false
		}
	}
	return true
}

func (c *Client) Models(ctx context.Context, p Provider, key string) ([]Model, error) {
	if !p.Valid() {
		return nil, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	models := make([]Model, 0)
	seen := make(map[string]bool)
	cursors := make(map[string]bool)
	var cursor string
	for range maxPages {
		page, next, err := c.listPage(ctx, p, key, cursor)
		if err != nil {
			return nil, err
		}
		for _, model := range page {
			if seen[model.ID] || exposesKey(model.ID, key) {
				continue
			}
			seen[model.ID] = true
			model.DisplayName = strings.Join(strings.Fields(model.DisplayName), " ")
			if model.DisplayName == "" || len(model.DisplayName) > 256 || exposesKey(model.DisplayName, key) ||
				strings.ContainsFunc(model.DisplayName, func(r rune) bool {
					return unicode.IsControl(r) || unicode.In(r, unicode.Cf)
				}) {
				model.DisplayName = model.ID
			}
			models = append(models, model)
		}
		if next == "" {
			return models, nil
		}
		if len(next) > 1024 || exposesKey(next, key) || cursors[next] || strings.ContainsFunc(next, func(r rune) bool {
			return r < '!' || r > '~'
		}) {
			return nil, ErrUnavailable
		}
		cursors[next] = true
		cursor = next
	}
	return nil, ErrUnavailable
}

func (c *Client) listPage(ctx context.Context, p Provider, key, cursor string) ([]Model, string, error) {
	query := make(url.Values)
	if p == Claude {
		query.Set("limit", strconv.Itoa(pageSize))
		if cursor != "" {
			query.Set("after_id", cursor)
		}
		raw, err := c.request(ctx, p, key, http.MethodGet, claudeBase+"/models?"+query.Encode(), nil)
		if err != nil {
			return nil, "", err
		}
		var wire struct {
			Data []struct {
				ID          string `json:"id"`
				DisplayName string `json:"display_name"`
				Lifecycle   string `json:"lifecycle"`
			} `json:"data"`
			HasMore bool   `json:"has_more"`
			LastID  string `json:"last_id"`
		}
		if json.Unmarshal(raw, &wire) != nil || wire.Data == nil || len(wire.Data) > pageSize ||
			wire.HasMore && !modelID.MatchString(wire.LastID) {
			return nil, "", ErrUnavailable
		}
		page := make([]Model, 0, len(wire.Data))
		for _, m := range wire.Data {
			if validModel(p, m.ID) && m.Lifecycle != "retired" {
				page = append(page, Model{ID: m.ID, DisplayName: m.DisplayName})
			}
		}
		if wire.HasMore {
			return page, wire.LastID, nil
		}
		return page, "", nil
	}

	query.Set("pageSize", strconv.Itoa(pageSize))
	if cursor != "" {
		query.Set("pageToken", cursor)
	}
	raw, err := c.request(ctx, p, key, http.MethodGet, geminiBase+"/models?"+query.Encode(), nil)
	if err != nil {
		return nil, "", err
	}
	var wire struct {
		Models []struct {
			Name        string   `json:"name"`
			DisplayName string   `json:"displayName"`
			Methods     []string `json:"supportedGenerationMethods"`
		} `json:"models"`
		Next string `json:"nextPageToken"`
	}
	if json.Unmarshal(raw, &wire) != nil || wire.Models == nil || len(wire.Models) > pageSize {
		return nil, "", ErrUnavailable
	}
	page := make([]Model, 0, len(wire.Models))
	for _, m := range wire.Models {
		id, ok := strings.CutPrefix(m.Name, "models/")
		if ok && validModel(p, id) && slices.Contains(m.Methods, "generateContent") {
			page = append(page, Model{ID: id, DisplayName: m.DisplayName})
		}
	}
	return page, wire.Next, nil
}
