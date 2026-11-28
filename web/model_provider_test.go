package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/modelapi"
	"briefstudio/web/internal/modelkeys"
	"briefstudio/web/internal/schedule"
)

type providerVaultFixture struct {
	data     []byte
	failSave bool
}

func (v *providerVaultFixture) Load() ([]byte, error) {
	return append([]byte(nil), v.data...), nil
}

func (v *providerVaultFixture) Save(data []byte) error {
	if v.failSave {
		return errors.New("mock vault write failed")
	}
	v.data = append([]byte(nil), data...)
	return nil
}

func (v *providerVaultFixture) Delete() error {
	v.data = nil
	return nil
}

const (
	claudeFixtureKey  = "claude-credential-for-test"
	geminiFixtureKey  = "gemini-credential-for-test"
	geminiReplacement = "gemini-another-credential"
)

type providerAPIFixture struct {
	catalogCalls []modelapi.Provider
	responded    modelapi.Provider
}

func (api *providerAPIFixture) Models(_ context.Context, provider modelapi.Provider, key string) ([]modelapi.Model, error) {
	api.catalogCalls = append(api.catalogCalls, provider)
	if !fixtureKeyAllowed(provider, key) {
		return nil, modelapi.ErrAuth
	}
	return []modelapi.Model{{ID: string(provider) + "-fixture", DisplayName: string(provider)}}, nil
}

func (api *providerAPIFixture) Respond(_ context.Context, provider modelapi.Provider, key, model, _ string) (string, error) {
	if !fixtureKeyAllowed(provider, key) || model != string(provider)+"-fixture" {
		return "", modelapi.ErrAuth
	}
	api.responded = provider
	return `{"nq":{"view":"attente","watch":"bornes"},"es":{"view":"attente","watch":"confirmation"}}`, nil
}

func fixtureKeyAllowed(provider modelapi.Provider, key string) bool {
	return provider == modelapi.Claude && key == claudeFixtureKey ||
		provider == modelapi.Gemini && (key == geminiFixtureKey || key == geminiReplacement)
}

func setupProviderServer(t *testing.T) (*studioServer, *http.Cookie, *providerVaultFixture, *providerAPIFixture) {
	t.Helper()
	s := testServer(t)
	vault, api := &providerVaultFixture{}, &providerAPIFixture{}
	keys, err := modelkeys.Open(vault)
	if err != nil {
		t.Fatal(err)
	}
	s.modelKeys, s.modelAPI = keys, api
	w := request(s, "POST", "/api/bootstrap", `{"key":"test-bootstrap"}`, nil)
	if w.Code != http.StatusNoContent || len(w.Result().Cookies()) != 1 {
		t.Fatalf("local session setup returned %d", w.Code)
	}
	return s, w.Result().Cookies()[0], vault, api
}

func TestModelKeyRoutesKeepProvidersAndSecretsSeparate(t *testing.T) {
	s, cookie, vault, api := setupProviderServer(t)
	if w := request(s, "POST", "/api/model-keys/claude", `{"key":"`+claudeFixtureKey+`"}`, nil); w.Code != http.StatusUnauthorized || len(api.catalogCalls) != 0 {
		t.Fatal("key route accepted an unauthenticated request")
	}
	for _, item := range []struct {
		provider modelapi.Provider
		key      string
	}{
		{modelapi.Claude, claudeFixtureKey},
		{modelapi.Gemini, geminiFixtureKey},
	} {
		w := request(s, "POST", "/api/model-keys/"+string(item.provider), `{"key":"`+item.key+`"}`, cookie)
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), item.key) || !strings.Contains(w.Body.String(), `"`+string(item.provider)+`":{"configured":true}`) {
			t.Fatalf("provider %s state failed or included a secret (HTTP %d)", item.provider, w.Code)
		}
	}
	restored, err := modelkeys.Open(vault)
	if err != nil {
		t.Fatal(err)
	}
	s.modelKeys = restored
	for _, provider := range []modelapi.Provider{modelapi.Claude, modelapi.Gemini} {
		w := request(s, "GET", "/api/models?provider="+string(provider), "", cookie)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), string(provider)+"-fixture") {
			t.Fatalf("could not read the restored %s catalogue (HTTP %d)", provider, w.Code)
		}
		s.mu.Lock()
		connection := s.modelConnection(provider)
		s.mu.Unlock()
		if _, err := s.analyzer(connection, string(provider)+"-fixture")(context.Background(), "fixture prompt"); err != nil || api.responded != provider {
			t.Fatalf("analysis did not use the selected provider %s: %v", provider, err)
		}
	}
	if w := request(s, "GET", "/api/models", "", cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("legacy ChatGPT selection fell back to an API key: HTTP %d", w.Code)
	}
	if w := request(s, "POST", "/api/generate", `{"provider":"claude","model":"gemini-fixture"}`, cookie); w.Code != http.StatusBadRequest {
		t.Fatalf("generation accepted another provider's model: HTTP %d", w.Code)
	}
	if w := request(s, "POST", "/api/model-keys/gemini", `{"key":"rejected-fixture-key"}`, cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("invalid replacement returned HTTP %d", w.Code)
	}
	vault.failSave = true
	if w := request(s, "POST", "/api/model-keys/gemini", `{"key":"`+geminiReplacement+`"}`, cookie); w.Code != http.StatusInternalServerError {
		t.Fatalf("failed vault write returned HTTP %d", w.Code)
	}
	if key, _ := s.modelKeys.Get(modelapi.Gemini); key != geminiFixtureKey {
		t.Fatal("failed replacement changed the active key")
	}
}

func TestScheduledProviderNeedsConsentAgainAfterKeyReplacement(t *testing.T) {
	s, cookie, _, api := setupProviderServer(t)
	var err error
	s.schedule, err = schedule.Open(filepath.Join(t.TempDir(), "schedule.json"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for provider, key := range map[string]string{"claude": claudeFixtureKey, "gemini": geminiFixtureKey} {
		if w := request(s, "POST", "/api/model-keys/"+provider, `{"key":"`+key+`"}`, cookie); w.Code != http.StatusOK {
			t.Fatalf("could not save the %s fixture: HTTP %d", provider, w.Code)
		}
	}
	const activation = `{"enabled":true,"consent":true,"time":"13:30","timeZone":"Europe/Paris","model":"gemini-fixture","provider":"gemini","gexMode":"without"}`
	if w := request(s, "POST", "/api/schedule", strings.Replace(activation, `"consent":true`, `"consent":false`, 1), cookie); w.Code != http.StatusBadRequest {
		t.Fatalf("schedule accepted API use without consent: HTTP %d", w.Code)
	}
	w := request(s, "POST", "/api/schedule", activation, cookie)
	cfg := s.schedule.State().Config
	if w.Code != http.StatusOK || cfg.Provider != "gemini" || cfg.Owner == "" || strings.Contains(w.Body.String(), cfg.Owner) {
		t.Fatalf("schedule was not bound privately to Gemini: HTTP %d", w.Code)
	}
	if w := request(s, "POST", "/api/model-keys/claude", `{"key":""}`, cookie); w.Code != http.StatusOK {
		t.Fatalf("remove unrelated key returned HTTP %d", w.Code)
	}
	if w := request(s, "GET", "/api/schedule", "", cookie); !strings.Contains(w.Body.String(), `"needsConsent":false`) {
		t.Fatal("unrelated key invalidated existing consent")
	}
	if w := request(s, "POST", "/api/model-keys/gemini", `{"key":"`+geminiReplacement+`"}`, cookie); w.Code != http.StatusOK {
		t.Fatalf("key rotation returned HTTP %d", w.Code)
	}
	if w := request(s, "GET", "/api/schedule", "", cookie); !strings.Contains(w.Body.String(), `"needsConsent":true`) || strings.Contains(w.Body.String(), `"next":`) {
		t.Fatal("replacement key inherited prior schedule consent")
	}
	calls := len(api.catalogCalls)
	if result := s.runScheduledBrief(context.Background(), cfg); result.Status != "blocked" || len(api.catalogCalls) != calls {
		t.Fatal("scheduled brief called a provider with an unapproved replacement key")
	}
}
