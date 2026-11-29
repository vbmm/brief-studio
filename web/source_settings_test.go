package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"briefstudio/web/internal/sources"
)

func TestSourceSetupNeverReturnsTheCredential(t *testing.T) {
	s := testServer(t)
	directory := t.TempDir()
	xVault := &sourceFixtureVault{}
	s.sourceSettings = openSourceStoreWithVault(directory, nil, xVault)
	cookie := &http.Cookie{Name: s.cookieName, Value: s.browserKey}
	const token = "fixture-secret-x"
	const endpoint = "/api/sources/x"
	if w := request(s, "POST", endpoint, `{"target":"@deitaone","token":"`+token+`"}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("source setting with missing authorization: %d", w.Code)
	}
	w := request(s, "POST", endpoint, `{"target":"@deitaone","token":"`+token+`"}`, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"configured":true`) || strings.Contains(w.Body.String(), token) {
		t.Fatalf("source setup status %d, unsafe or missing metadata", w.Code)
	}
	if saved := openSourceStore(directory).settings(sources.X); saved.Target != "deitaone" || saved.Token != "" {
		t.Fatal("memory-only preference did not retain only the account")
	}
	latest := time.Date(2026, 11, 26, 10, 00, 0, 0, time.UTC)
	s.fetchSource = func(_ context.Context, provider sources.Provider, settings sources.Settings, _ time.Time) ([]sources.Headline, error) {
		if provider != sources.X || settings.Target != "deitaone" || settings.Token != token {
			t.Fatal("the server did not get the saved profile")
		}
		return []sources.Headline{{Text: "fixture text", PublishedAt: latest}}, nil
	}
	w = request(s, "POST", endpoint+"/test", `{}`, cookie)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"count":1`) || !strings.Contains(w.Body.String(), latest.Format(time.RFC3339)) || strings.Contains(w.Body.String(), "fixture text") {
		t.Fatal("test endpoint failed or exposed a post")
	}
	w = request(s, "POST", endpoint, `{"target":"deitaone","persistent":true}`, cookie)
	if w.Code != http.StatusOK || openSourceStoreWithVault(directory, nil, xVault).settings(sources.X).Token != token || strings.Contains(w.Body.String(), token) {
		t.Fatal("explicit persistence did not restore the credential privately")
	}
	w = request(s, "POST", endpoint, `{"target":"deitaone","persistent":false}`, cookie)
	saved, err := os.ReadFile(s.sourceSettings.path(sources.X))
	if w.Code != http.StatusOK || err != nil || strings.Contains(string(saved), token) || s.sourceSettings.settings(sources.X).Token != token || len(xVault.record) != 0 {
		t.Fatal("turning off persistence should immediately remove the saved credential")
	}
	w = request(s, "POST", endpoint, `{"remove":true}`, cookie)
	if w.Code != http.StatusOK || s.sourceSettings.settings(sources.X).Token != "" {
		t.Fatal("disconnection should clear the current credential")
	}
	if w := request(s, "POST", endpoint+"/test", `{}`, cookie); w.Code != http.StatusConflict {
		t.Fatalf("test accepted a disconnected source: %d", w.Code)
	}
}

type sourceFixtureVault struct {
	record           []byte
	loadErr          error
	saveErr          error
	deleteErr        error
	failNextReadback bool
	saves            int
}

func (vault *sourceFixtureVault) Load() ([]byte, error) {
	if vault.loadErr != nil {
		return nil, vault.loadErr
	}
	if len(vault.record) == 0 {
		return nil, os.ErrNotExist
	}
	return bytes.Clone(vault.record), nil
}

func (vault *sourceFixtureVault) Save(record []byte) error {
	vault.saves++
	if vault.saveErr != nil {
		return vault.saveErr
	}
	vault.record = bytes.Clone(record)
	if vault.failNextReadback {
		vault.loadErr = errors.New("fixture readback failure")
		vault.failNextReadback = false
	}
	return nil
}

func (vault *sourceFixtureVault) Delete() error {
	if vault.deleteErr != nil {
		return vault.deleteErr
	}
	vault.record = nil
	return nil
}

func legacySourceFixture(t *testing.T, dir string, provider sources.Provider, body string) string {
	t.Helper()
	path := filepath.Join(dir, "source-"+string(provider)+".json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSourceMigrationSealsAndScrubsBothProviders(t *testing.T) {
	dir := t.TempDir()
	discord, x := &sourceFixtureVault{}, &sourceFixtureVault{}
	discordPath := legacySourceFixture(t, dir, sources.Discord, `{"target":"https://discord.com/channels/10001000100010001/20002000200020002","token":"Bot fixture-secret-discord"}`)
	xPath := legacySourceFixture(t, dir, sources.X, `{"target":"@DeltaOne, @business","token":"Bearer fixture-secret-x"}`)
	store := openSourceStoreWithVault(dir, discord, x)
	if value := store.settings(sources.Discord); value != (sources.Settings{Target: "https://discord.com/channels/10001000100010001/20002000200020002", Token: "fixture-secret-discord"}) {
		t.Fatal("Discord did not restore the normalized sealed tuple")
	}
	if value := store.settings(sources.X); value != (sources.Settings{Target: "deltaone,business", Token: "fixture-secret-x"}) {
		t.Fatal("X did not restore the normalized sealed tuple")
	}
	for _, path := range []string{discordPath, xPath} {
		body, err := os.ReadFile(path)
		if err != nil || bytes.Contains(body, []byte("token")) || bytes.Contains(body, []byte("fixture-secret")) {
			t.Fatal("legacy token was not scrubbed after verified sealing")
		}
	}
	for _, status := range openSourceStoreWithVault(dir, discord, x).status() {
		if !status.VaultAvailable || !status.Configured || !status.Persistent || status.StorageWarning != "" {
			t.Fatal("sealed connection did not survive restart")
		}
	}
	if discord.saves != 1 || x.saves != 1 {
		t.Fatal("migration rewrote a verified vault entry on relaunch")
	}
	if wrong := openSourceStoreWithVault(dir, x, discord).status(); wrong[sources.Discord].Configured || wrong[sources.X].Configured {
		t.Fatal("a source accepted the other provider's sealed record")
	}
}

func TestSourceMigrationRetainsOriginalUntilReadback(t *testing.T) {
	const original = `{"target":"@Deitaone","token":"fixture-secret-x"}`
	for _, fault := range []struct {
		name  string
		vault *sourceFixtureVault
	}{
		{"save failed", &sourceFixtureVault{saveErr: errors.New("fixture save failure")}},
		{"readback failed", &sourceFixtureVault{failNextReadback: true}},
	} {
		t.Run(fault.name, func(t *testing.T) {
			dir := t.TempDir()
			path := legacySourceFixture(t, dir, sources.X, original)
			status := openSourceStoreWithVault(dir, nil, fault.vault).status()[sources.X]
			body, err := os.ReadFile(path)
			if err != nil || string(body) != original || status.Configured || status.StorageWarning == "" {
				t.Fatal("failed migration changed its original or activated an unverified token")
			}
			fault.vault.saveErr, fault.vault.loadErr = nil, nil
			status = openSourceStoreWithVault(dir, nil, fault.vault).status()[sources.X]
			body, err = os.ReadFile(path)
			if err != nil || bytes.Contains(body, []byte("token")) || !status.Persistent || status.StorageWarning != "" {
				t.Fatal("retry did not seal and scrub after the vault recovered")
			}
		})
	}
}

func TestSourceMigrationKeepsVerifiedVaultOnLegacyConflict(t *testing.T) {
	dir := t.TempDir()
	x := &sourceFixtureVault{}
	store := openSourceStoreWithVault(dir, nil, x)
	if _, err := store.change(sources.X, sourceChange{Target: "business", Token: "fixture-new-x", Persistent: true}); err != nil {
		t.Fatal(err)
	}
	const conflict = `{"target":"deitaone","token":"fixture-old-x"}`
	path := legacySourceFixture(t, dir, sources.X, conflict)
	store = openSourceStoreWithVault(dir, nil, x)
	status := store.status()[sources.X]
	body, err := os.ReadFile(path)
	if err != nil || string(body) != conflict || status.Target != "business" || !status.Persistent || status.StorageWarning != sourceConflictWarning {
		t.Fatal("conflict overwrote a vault entry or erased the legacy original")
	}
	if _, err := store.change(sources.X, sourceChange{Remove: true}); err != nil {
		t.Fatal(err)
	}
	if status := openSourceStoreWithVault(dir, nil, x).status()[sources.X]; status.Configured || status.Target != "" || status.Persistent {
		t.Fatal("removing a source allowed legacy credentials to resurrect")
	}
}

func TestUnavailableSourceVaultNeverWritesPlaintext(t *testing.T) {
	dir := t.TempDir()
	store := openSourceStore(dir)
	if code, err := store.change(sources.X, sourceChange{Target: "deitaone", Token: "fixture-secret-x", Persistent: true}); err == nil || code != http.StatusServiceUnavailable {
		t.Fatal("vault-less profile falsely accepted persistence")
	}
	if _, err := os.Stat(store.path(sources.X)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("failed persistence unexpectedly created a file")
	}
	if _, err := store.change(sources.X, sourceChange{Target: "deitaone", Token: "fixture-secret-x"}); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(store.path(sources.X))
	if err != nil || bytes.Contains(body, []byte("token")) || bytes.Contains(body, []byte("fixture-secret")) {
		t.Fatal("memory-only operation wrote a credential")
	}
}

func TestSourceMigrationDoesNotFollowLinkedLegacyFile(t *testing.T) {
	dir := t.TempDir()
	const original = `{"target":"deitaone","token":"fixture-secret-x"}`
	target := legacySourceFixture(t, t.TempDir(), sources.X, original)
	path := filepath.Join(dir, "source-x.json")
	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("test environment does not grant symlink creation")
		}
		t.Fatal(err)
	}
	x := &sourceFixtureVault{}
	status := openSourceStoreWithVault(dir, nil, x).status()[sources.X]
	if status.Configured || status.StorageWarning == "" || x.saves != 0 {
		t.Fatal("linked source file was migrated")
	}
	body, err := os.ReadFile(target)
	if err != nil || string(body) != original {
		t.Fatal("linked target was changed")
	}
}

func TestSourceExplicitSaveCommitsAndUnrememberRequiresDeletion(t *testing.T) {
	dir := t.TempDir()
	x := &sourceFixtureVault{failNextReadback: true}
	store := openSourceStoreWithVault(dir, nil, x)
	change := sourceChange{Target: "deitaone", Token: "fixture-secret-x", Persistent: true}
	if status, err := store.change(sources.X, change); status != http.StatusOK || err != nil || len(x.record) == 0 || !store.status()[sources.X].Persistent {
		t.Fatal("a completed system vault save was not committed in the app")
	}
	change.Persistent = false
	x.deleteErr = errors.New("fixture deletion failure")
	if status, err := store.change(sources.X, change); status != http.StatusServiceUnavailable || err == nil || !store.status()[sources.X].Persistent {
		t.Fatal("failed deletion falsely reported memory-only configuration")
	}
	x.deleteErr, x.loadErr = nil, nil
	if _, err := store.change(sources.X, change); err != nil {
		t.Fatal(err)
	}
	if status := openSourceStoreWithVault(dir, nil, x).status()[sources.X]; status.Configured || status.Persistent || status.Target != "deitaone" {
		t.Fatal("vault record resurfaced in a memory-only configuration")
	}
}

func TestSourceMigrationRetriesScrubWithoutResealing(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires POSIX directory write restrictions")
	}
	dir := t.TempDir()
	const original = `{"target":"deitaone","token":"fixture-secret-x"}`
	path := legacySourceFixture(t, dir, sources.X, original)
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
	x := &sourceFixtureVault{}
	status := openSourceStoreWithVault(dir, nil, x).status()[sources.X]
	body, err := os.ReadFile(path)
	if err != nil || string(body) != original || !status.Persistent || status.StorageWarning != sourceCleanupWarning || x.saves != 1 {
		t.Fatal("failed scrub altered the legacy file or lost the verified vault entry")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	status = openSourceStoreWithVault(dir, nil, x).status()[sources.X]
	body, err = os.ReadFile(path)
	if err != nil || bytes.Contains(body, []byte("token")) || !status.Persistent || status.StorageWarning != "" || x.saves != 1 {
		t.Fatal("reopening did not finish scrubbing the already verified credential")
	}
}
