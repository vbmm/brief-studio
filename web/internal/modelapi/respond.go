package modelapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const (
	maxInputBytes  = 512 << 10
	maxOutputBytes = 4096 // Matches the brief engine's assessment parser.
)

func (c *Client) Respond(ctx context.Context, p Provider, key, model, input string) (string, error) {
	if !validModel(p, model) {
		return "", ErrUnavailable
	}
	if strings.TrimSpace(input) == "" || len(input) > maxInputBytes {
		return "", ErrIncomplete
	}

	var result string
	var err error
	switch p {
	case Claude:
		result, err = c.respondClaude(ctx, key, model, input)
	case Gemini:
		result, err = c.respondGemini(ctx, key, model, input)
	}
	if err != nil {
		return "", err
	}
	result = strings.TrimSpace(result)
	if result == "" || len(result) > maxOutputBytes || exposesKey(result, key) {
		return "", ErrIncomplete
	}
	return result, nil
}

func (c *Client) respondClaude(ctx context.Context, key, model, input string) (string, error) {
	type message struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	payload := struct {
		Model     string    `json:"model"`
		MaxTokens int       `json:"max_tokens"`
		Messages  []message `json:"messages"`
	}{Model: model, MaxTokens: 1024, Messages: []message{{Role: "user", Content: input}}}
	raw, err := c.request(ctx, Claude, key, http.MethodPost, claudeBase+"/messages", payload)
	if err != nil {
		return "", err
	}
	var wire struct {
		Role       string `json:"role"`
		Type       string `json:"type"`
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if json.Unmarshal(raw, &wire) != nil || wire.Role != "assistant" || wire.Type != "message" || wire.StopReason != "end_turn" {
		return "", ErrIncomplete
	}
	var output strings.Builder
	for _, block := range wire.Content {
		switch block.Type {
		case "text":
			output.WriteString(block.Text)
		case "thinking", "redacted_thinking":
			// Only visible text is provided to the decision engine.
		default:
			return "", ErrIncomplete
		}
	}
	return output.String(), nil
}

func (c *Client) respondGemini(ctx context.Context, key, model, input string) (string, error) {
	type part struct {
		Text string `json:"text"`
	}
	type content struct {
		Role  string `json:"role"`
		Parts []part `json:"parts"`
	}
	type config struct {
		ResponseMIMEType string `json:"responseMimeType"`
		MaxOutputTokens  int    `json:"maxOutputTokens"`
	}
	payload := struct {
		Contents         []content `json:"contents"`
		GenerationConfig config    `json:"generationConfig"`
	}{
		Contents: []content{{Role: "user", Parts: []part{{Text: input}}}},
		// Allow the model a bounded thinking budget without choosing controls
		// that only some Gemini generations accept.
		GenerationConfig: config{ResponseMIMEType: "application/json", MaxOutputTokens: 4096},
	}
	raw, err := c.request(ctx, Gemini, key, http.MethodPost, geminiBase+"/models/"+model+":generateContent", payload)
	if err != nil {
		return "", err
	}
	var wire struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Role  string `json:"role"`
				Parts []struct {
					Text    *string `json:"text"`
					Thought bool    `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
	}
	if json.Unmarshal(raw, &wire) != nil || len(wire.Candidates) != 1 ||
		wire.PromptFeedback.BlockReason != "" && wire.PromptFeedback.BlockReason != "BLOCK_REASON_UNSPECIFIED" {
		return "", ErrIncomplete
	}
	candidate := wire.Candidates[0]
	if candidate.FinishReason != "STOP" || candidate.Content.Role != "" && candidate.Content.Role != "model" {
		return "", ErrIncomplete
	}
	var output strings.Builder
	for _, part := range candidate.Content.Parts {
		if part.Thought {
			continue
		}
		if part.Text == nil {
			return "", ErrIncomplete
		}
		output.WriteString(*part.Text)
	}
	return output.String(), nil
}
