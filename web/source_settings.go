package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"briefstudio/web/internal/engine"
	"briefstudio/web/internal/sessionvault"
	"briefstudio/web/internal/sources"
)

var optionalProviders = [...]sources.Provider{sources.Discord, sources.X}

const (
	maxSourceRecord        = 32 << 10 // The 4 KiB token can grow when JSON escapes it.
	sourceVaultWarning     = "Le coffre système ne permet pas de conserver cette connexion."
	sourceReadWarning      = "Les anciens réglages locaux de cette source sont illisibles."
	sourceMigrationWarning = "L’ancien jeton local n’a pas pu être transféré au coffre système."
	sourceConflictWarning  = "L’ancien fichier et le coffre contiennent des connexions différentes. Le coffre reste utilisé."
	sourceCleanupWarning   = "La connexion est conservée dans le coffre, mais l’ancien fichier local n’a pas pu être nettoyé."
)

type sourceProfile struct {
	settings            sources.Settings
	persistent          bool
	vaultAvailable      bool
	vaultRecordPossible bool
	warning             string
}

// Only the target may be written to the ordinary profile file.
type sourcePreference struct {
	Target string `json:"target"`
}

// legacySource is only read, for migration from earlier releases.
type legacySource struct {
	Target string `json:"target"`
	Token  string `json:"token,omitempty"`
}

type sourceVaultRecord struct {
	Version  int              `json:"version"`
	Provider sources.Provider `json:"provider"`
	Target   string           `json:"target"`
	Token    string           `json:"token"`
}

type sourceStore struct {
	mu      sync.RWMutex
	dir     string
	entries map[sources.Provider]sourceProfile
	vaults  map[sources.Provider]sessionvault.Store
}

func openSourceStore(dir string) *sourceStore {
	return openSourceStoreWithVault(dir, nil, nil)
}

func openSourceStoreWithVault(dir string, discordVault, xVault sessionvault.Store) *sourceStore {
	store := &sourceStore{
		dir: dir, entries: make(map[sources.Provider]sourceProfile),
		vaults: map[sources.Provider]sessionvault.Store{sources.Discord: discordVault, sources.X: xVault},
	}
	for _, provider := range optionalProviders {
		store.entries[provider] = store.load(provider)
	}
	return store
}

func (store *sourceStore) load(provider sources.Provider) sourceProfile {
	vault := store.vaults[provider]
	profile := sourceProfile{vaultAvailable: vault != nil}
	if vault != nil {
		settings, err := loadSourceCredential(vault, provider)
		profile.vaultRecordPossible = !errors.Is(err, fs.ErrNotExist)
		switch {
		case err == nil:
			profile.settings, profile.persistent = settings, true
		case !errors.Is(err, fs.ErrNotExist):
			profile.vaultAvailable, profile.warning = false, sourceVaultWarning
		}
	}

	path := store.path(provider)
	preference, err := readSourcePreference(path, provider)
	if errors.Is(err, fs.ErrNotExist) {
		return profile
	}
	if err != nil {
		profile.warning = sourceReadWarning
		return profile
	}
	if !profile.persistent {
		profile.settings.Target = preference.Target
	}
	if preference.Token == "" {
		return profile
	}

	legacy := sources.Settings{Target: preference.Target, Token: preference.Token}
	switch {
	case profile.persistent && profile.settings != legacy:
		profile.warning = sourceConflictWarning
		return profile
	case !profile.vaultAvailable:
		profile.warning = sourceMigrationWarning
		return profile
	case !profile.persistent:
		profile.vaultRecordPossible = true
		if err := saveSourceCredential(vault, provider, legacy); err != nil {
			profile.warning = sourceMigrationWarning
			return profile
		}
		restored, err := loadSourceCredential(vault, provider)
		if err != nil || restored != legacy {
			profile.warning = sourceMigrationWarning
			return profile
		}
		profile.settings, profile.persistent = legacy, true
	}
	// The sealed tuple was loaded, or saved and read back, before scrubbing.
	if err := writeProfileJSON(path, sourcePreference{Target: legacy.Target}); err != nil {
		profile.warning = sourceCleanupWarning
	}
	return profile
}

func readSourcePreference(path string, provider sources.Provider) (legacySource, error) {
	var saved legacySource
	data, err := sessionvault.ReadPrivateProfileFile(path, maxSourceRecord)
	if err != nil {
		return saved, err
	}
	defer clear(data)
	if !decodeSourceRecord(data, &saved) || len(saved.Target) > 256 || len(saved.Token) > 4096 {
		return legacySource{}, sessionvault.ErrUnavailable
	}
	// Normalize target-only preferences with a placeholder used only to
	// validate the target. It never becomes the source credential.
	token := saved.Token
	if token == "" {
		token = "target-validation"
	}
	normalized, err := sources.Normalize(provider, sources.Settings{Target: saved.Target, Token: token})
	if err != nil {
		return legacySource{}, sessionvault.ErrUnavailable
	}
	saved.Target = normalized.Target
	if saved.Token != "" {
		saved.Token = normalized.Token
	}
	return saved, nil
}

func loadSourceCredential(vault sessionvault.Store, provider sources.Provider) (sources.Settings, error) {
	data, err := vault.Load()
	defer clear(data)
	if err != nil {
		return sources.Settings{}, err
	}
	var record sourceVaultRecord
	if !decodeSourceRecord(data, &record) || record.Version != 1 || record.Provider != provider || len(record.Target) > 256 || len(record.Token) > 4096 {
		return sources.Settings{}, sessionvault.ErrUnavailable
	}
	settings := sources.Settings{Target: record.Target, Token: record.Token}
	normalized, err := sources.Normalize(provider, settings)
	if err != nil || normalized != settings {
		return sources.Settings{}, sessionvault.ErrUnavailable
	}
	return settings, nil
}

func decodeSourceRecord(data []byte, record any) bool {
	if len(data) > maxSourceRecord {
		return false
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	return decoder.Decode(record) == nil && decoder.Decode(new(any)) == io.EOF
}

func saveSourceCredential(vault sessionvault.Store, provider sources.Provider, settings sources.Settings) error {
	data, err := json.Marshal(sourceVaultRecord{Version: 1, Provider: provider, Target: settings.Target, Token: settings.Token})
	defer clear(data)
	if err != nil || vault.Save(data) != nil {
		return sessionvault.ErrUnavailable
	}
	return nil
}

func (store *sourceStore) path(provider sources.Provider) string {
	return filepath.Join(store.dir, "source-"+string(provider)+".json")
}

type sourceStatus struct {
	Target         string           `json:"target"`
	Configured     bool             `json:"configured"`
	Persistent     bool             `json:"persistent"`
	VaultAvailable bool             `json:"vaultAvailable"`
	Removable      bool             `json:"removable"`
	StorageWarning string           `json:"storageWarning,omitempty"`
	Snapshot       *xSnapshotStatus `json:"snapshot,omitempty"`
	BirdAvailable  bool             `json:"birdAvailable,omitempty"`
}

func (store *sourceStore) status() map[sources.Provider]sourceStatus {
	store.mu.RLock()
	defer store.mu.RUnlock()
	result := make(map[sources.Provider]sourceStatus, len(optionalProviders))
	for _, provider := range optionalProviders {
		profile := store.entries[provider]
		result[provider] = sourceStatus{
			Target: profile.settings.Target, Configured: profile.settings.Token != "", Persistent: profile.persistent,
			VaultAvailable: profile.vaultAvailable, StorageWarning: profile.warning,
			Removable: profile.settings.Target != "" || profile.vaultRecordPossible || profile.warning != "",
		}
	}
	x := result[sources.X]
	x.Snapshot = store.snapshotStatus(time.Now())
	result[sources.X] = x
	return result
}

func (store *sourceStore) settings(provider sources.Provider) sources.Settings {
	store.mu.RLock()
	defer store.mu.RUnlock()
	return store.entries[provider].settings
}

type sourceChange struct {
	Target     string `json:"target"`
	Token      string `json:"token"`
	Persistent bool   `json:"persistent"`
	Remove     bool   `json:"remove"`
}

func (store *sourceStore) change(provider sources.Provider, change sourceChange) (int, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	path := store.path(provider)
	vault, profile := store.vaults[provider], store.entries[provider]
	if change.Remove {
		// Clear any legacy token first so it cannot resurrect after deletion.
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return http.StatusInternalServerError, errors.New("Impossible d’effacer les paramètres locaux.")
		}
		if vault != nil && vault.Delete() != nil {
			return http.StatusServiceUnavailable, errors.New(sourceVaultWarning)
		}
		store.entries[provider] = sourceProfile{vaultAvailable: vault != nil}
		return http.StatusOK, nil
	}
	if change.Token == "" {
		change.Token = profile.settings.Token
	}
	settings, err := sources.Normalize(provider, sources.Settings{Target: change.Target, Token: change.Token})
	if err != nil {
		return http.StatusBadRequest, err
	}
	preference := sourcePreference{Target: settings.Target}
	next := sourceProfile{
		settings: settings, persistent: change.Persistent, vaultAvailable: profile.vaultAvailable,
		vaultRecordPossible: change.Persistent,
	}
	if change.Persistent {
		if !profile.vaultAvailable {
			return http.StatusServiceUnavailable, errors.New(sourceVaultWarning)
		}
		if err := saveSourceCredential(vault, provider, settings); err != nil {
			return http.StatusServiceUnavailable, errors.New(sourceVaultWarning)
		}
		if err := writeProfileJSON(path, preference); err != nil {
			next.warning = sourceCleanupWarning
		}
	} else {
		if err := writeProfileJSON(path, preference); err != nil {
			return http.StatusInternalServerError, errors.New("Impossible d’enregistrer les paramètres locaux.")
		}
		if profile.vaultRecordPossible && vault.Delete() != nil {
			return http.StatusServiceUnavailable, errors.New(sourceVaultWarning)
		}
	}
	store.entries[provider] = next
	return http.StatusOK, nil
}

func writeProfileJSON(path string, profile any) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".source-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(profile)
	syncErr := file.Sync()
	if err := errors.Join(writeErr, syncErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func sourceProvider(r *http.Request) sources.Provider {
	return sources.Provider(r.PathValue("provider"))
}

func (s *studioServer) sourceStatus(w http.ResponseWriter, _ *http.Request) {
	states := s.sourceSettings.status()
	discord := states[sources.Discord]
	_, discord.Snapshot = s.sourceSettings.localDiscord(time.Now())
	states[sources.Discord] = discord
	x := states[sources.X]
	x.BirdAvailable = s.refreshBird != nil
	states[sources.X] = x
	writeJSON(w, http.StatusOK, states)
}

func (s *studioServer) changeSource(w http.ResponseWriter, r *http.Request) {
	provider := sourceProvider(r)
	if provider != sources.Discord && provider != sources.X {
		writeError(w, http.StatusNotFound, "Source inconnue.")
		return
	}
	var change sourceChange
	if readJSON(w, r, &change) != nil || len(change.Target) > 256 || len(change.Token) > 4096 {
		writeError(w, http.StatusBadRequest, "Paramètres de source invalides.")
		return
	}
	if status, err := s.sourceSettings.change(provider, change); err != nil {
		writeError(w, status, err.Error())
		return
	}
	s.sourceStatus(w, r)
}

func (s *studioServer) testSource(w http.ResponseWriter, r *http.Request) {
	provider := sourceProvider(r)
	if provider != sources.Discord && provider != sources.X {
		writeError(w, http.StatusNotFound, "Source inconnue.")
		return
	}
	if readJSON(w, r, &struct{}{}) != nil {
		writeError(w, http.StatusBadRequest, "Demande de test invalide.")
		return
	}
	if feed, present := s.sourceSettings.localNews(provider, time.Now()); present {
		if feed.Failure != "" {
			writeError(w, http.StatusConflict, feed.Failure)
		} else {
			writeSourceTestResult(w, feed.Items)
		}
		return
	}
	settings := s.sourceSettings.settings(provider)
	if settings.Token == "" {
		writeError(w, http.StatusConflict, "Enregistre cette source avant de la tester.")
		return
	}
	s.mu.Lock()
	if s.busy {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "Une opération est déjà en cours.")
		return
	}
	s.busy = true
	s.mu.Unlock()
	defer s.releaseOperation()
	items, err := s.fetchSource(r.Context(), provider, settings, time.Now())
	if err != nil {
		writeError(w, sources.Status(err), err.Error())
		return
	}
	writeSourceTestResult(w, items)
}

func writeSourceTestResult(w http.ResponseWriter, items []sources.Headline) {
	result := struct {
		Count  int    `json:"count"`
		Latest string `json:"latest,omitempty"`
	}{Count: len(items)}
	var latest time.Time
	for _, item := range items {
		if item.PublishedAt.After(latest) {
			latest = item.PublishedAt
		}
	}
	if !latest.IsZero() {
		result.Latest = latest.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *studioServer) gatherOptionalNews(ctx context.Context, cutoff time.Time) []engine.NewsFeed {
	results := make([]chan engine.NewsFeed, 0, len(optionalProviders))
	for _, provider := range optionalProviders {
		if feed, present := s.sourceSettings.localNews(provider, cutoff); present {
			ready := make(chan engine.NewsFeed, 1)
			ready <- feed
			results = append(results, ready)
			continue
		}
		settings := s.sourceSettings.settings(provider)
		if settings.Token == "" {
			continue
		}
		result := make(chan engine.NewsFeed, 1)
		results = append(results, result)
		go func() {
			items, err := s.fetchSource(ctx, provider, settings, cutoff)
			feed := engine.NewsFeed{Provider: provider, Items: items}
			if err != nil {
				feed.Failure = err.Error()
			}
			result <- feed
		}()
	}
	var feeds []engine.NewsFeed
	for _, result := range results {
		select {
		case feed := <-result:
			feeds = append(feeds, feed)
		case <-ctx.Done():
			return nil
		}
	}
	return feeds
}
