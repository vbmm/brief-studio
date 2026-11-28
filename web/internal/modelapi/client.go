// Package modelapi calls the official Claude and Gemini text generation APIs.
package modelapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
)

type Provider string

const (
	Claude Provider = "claude"
	Gemini Provider = "gemini"
)

func (p Provider) Valid() bool { return p == Claude || p == Gemini }

var (
	ErrAuth        = errors.New("Clé API refusée ou accès insuffisant sur le compte du fournisseur.")
	ErrQuota       = errors.New("Quota ou crédits API épuisés, ou limite de débit atteinte chez le fournisseur.")
	ErrUnavailable = errors.New("Le fournisseur API ou le modèle choisi est indisponible.")
	ErrIncomplete  = errors.New("Le modèle a renvoyé une réponse incomplète ou inutilisable.")
)

const (
	claudeBase    = "https://api.anthropic.com/v1"
	geminiBase    = "https://generativelanguage.googleapis.com/v1beta"
	claudeVersion = "2026-10-21"
	maxWire       = 1 << 20
)

type Client struct{ http *http.Client }

func New() *Client {
	return &Client{http: &http.Client{
		Timeout: 90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

// ValidKey checks the wire format without assuming a vendor's key prefix.
// Only a call to the selected vendor determines whether the key is authorized.
func ValidKey(key string) bool {
	if len(key) == 0 || len(key) > 4096 {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < '!' || key[i] > '~' {
			return false
		}
	}
	return true
}

func (c *Client) request(ctx context.Context, p Provider, key, method, endpoint string, payload any) ([]byte, error) {
	if !p.Valid() {
		return nil, ErrUnavailable
	}
	if !ValidKey(key) {
		return nil, ErrAuth
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, ErrIncomplete
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		// Do not let the transport replay a billable non-idempotent request.
		req.GetBody = nil
	}
	switch p {
	case Claude:
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("anthropic-version", claudeVersion)
	case Gemini:
		req.Header.Set("x-goog-api-key", key)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		if cancelErr := ctx.Err(); cancelErr != nil {
			return nil, cancelErr
		}
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxWire+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(raw) > maxWire {
		if method == http.MethodPost {
			return nil, ErrIncomplete
		}
		return nil, ErrUnavailable
	}
	return raw, nil
}

func statusError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrAuth
	case http.StatusPaymentRequired, http.StatusTooManyRequests:
		return ErrQuota
	case http.StatusBadRequest:
		// Google sometimes reports invalid keys as 400 INVALID_ARGUMENT.
		// Read only standardized reason codes, never the diagnostic message.
		var wire struct {
			Error struct {
				Details []struct {
					Reason string `json:"reason"`
				} `json:"details"`
			} `json:"error"`
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
		if err == nil && len(raw) <= 8192 && json.Unmarshal(raw, &wire) == nil {
			for _, detail := range wire.Error.Details {
				switch detail.Reason {
				case "API_KEY_INVALID", "API_KEY_EXPIRED", "API_KEY_SERVICE_BLOCKED":
					return ErrAuth
				case "BILLING_DISABLED", "RATE_LIMIT_EXCEEDED", "QUOTA_EXCEEDED":
					return ErrQuota
				}
			}
		}
	}
	return ErrUnavailable
}

func exposesKey(value, key string) bool {
	return value == key || len(key) >= 16 && strings.Contains(value, key)
}
