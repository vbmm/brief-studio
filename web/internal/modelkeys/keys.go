// Package modelkeys stores model-provider credentials in a separate OS vault.
package modelkeys

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"strings"
	"sync"

	"briefstudio/web/internal/modelapi"
	"briefstudio/web/internal/sessionvault"
)

const (
	recordVersion  = 1
	maxRecordBytes = 64 << 10
	ownerBytes     = 32
)

var (
	ErrUnavailable = errors.New("Le coffre des clés de modèles est indisponible.")
	ErrInvalidKey  = errors.New("La clé ou le fournisseur du modèle est invalide.")
)

type credential struct {
	Provider modelapi.Provider `json:"provider"`
	Key      string            `json:"key"`
	Owner    string            `json:"owner"`
}

type credentialRecord struct {
	Version int          `json:"version"`
	Keys    []credential `json:"keys"`
}

// Keys holds the active credentials for one exclusively locked profile.
// A failed load leaves the vault unavailable until the next open.
type Keys struct {
	mu      sync.RWMutex
	store   sessionvault.Store
	entries map[modelapi.Provider]credential
}

func Open(store sessionvault.Store) (*Keys, error) {
	keys := &Keys{}
	if store == nil {
		return keys, ErrUnavailable
	}
	data, err := store.Load()
	defer clear(data)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return keys, ErrUnavailable
	}
	entries := make(map[modelapi.Provider]credential)
	if err == nil && len(data) != 0 {
		entries, err = decode(data)
		if err != nil {
			return keys, err
		}
	}
	keys.store = store
	keys.entries = entries
	return keys, nil
}

func (k *Keys) Available() bool {
	return k != nil && k.store != nil
}

// Get returns a key and its provider-specific schedule binding to the caller.
// Both values are private to the server.
func (k *Keys) Get(provider modelapi.Provider) (key, owner string) {
	if !k.Available() {
		return "", ""
	}
	k.mu.RLock()
	defer k.mu.RUnlock()
	entry := k.entries[provider]
	return entry.Key, entry.Owner
}

func (k *Keys) Set(provider modelapi.Provider, key string) error {
	if !provider.Valid() || !modelapi.ValidKey(key) {
		return ErrInvalidKey
	}
	if !k.Available() {
		return ErrUnavailable
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.entries[provider].Key == key {
		return nil
	}
	var owner [ownerBytes]byte
	if _, err := rand.Read(owner[:]); err != nil {
		return ErrUnavailable
	}
	entries := maps.Clone(k.entries)
	entries[provider] = credential{Provider: provider, Key: key, Owner: hex.EncodeToString(owner[:])}
	return k.commit(entries)
}

func (k *Keys) Remove(provider modelapi.Provider) error {
	if !provider.Valid() {
		return ErrInvalidKey
	}
	if !k.Available() {
		return ErrUnavailable
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, found := k.entries[provider]; !found {
		return nil
	}
	entries := maps.Clone(k.entries)
	delete(entries, provider)
	return k.commit(entries)
}

// commit publishes the candidate map only after the OS vault accepts it.
// The caller holds the write lock across the whole update.
func (k *Keys) commit(entries map[modelapi.Provider]credential) error {
	if len(entries) == 0 {
		if err := k.store.Delete(); err != nil {
			return ErrUnavailable
		}
	} else {
		record := credentialRecord{Version: recordVersion, Keys: make([]credential, 0, len(entries))}
		for _, entry := range entries {
			record.Keys = append(record.Keys, entry)
		}
		data, err := json.Marshal(record)
		defer clear(data)
		if err != nil || len(data) > maxRecordBytes || k.store.Save(data) != nil {
			return ErrUnavailable
		}
	}
	k.entries = entries
	return nil
}

func decode(data []byte) (map[modelapi.Provider]credential, error) {
	if len(data) > maxRecordBytes {
		return nil, ErrUnavailable
	}
	var record credentialRecord
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&record) != nil || decoder.Decode(new(any)) != io.EOF || record.Version != recordVersion || record.Keys == nil {
		return nil, ErrUnavailable
	}
	entries := make(map[modelapi.Provider]credential)
	owners := make(map[string]bool)
	for _, entry := range record.Keys {
		_, duplicateProvider := entries[entry.Provider]
		if !entry.Provider.Valid() || !modelapi.ValidKey(entry.Key) || !validOwner(entry.Owner) || duplicateProvider || owners[entry.Owner] {
			return nil, ErrUnavailable
		}
		entries[entry.Provider] = entry
		owners[entry.Owner] = true
	}
	return entries, nil
}

func validOwner(owner string) bool {
	if len(owner) != ownerBytes*2 || strings.ToLower(owner) != owner {
		return false
	}
	_, err := hex.DecodeString(owner)
	return err == nil
}
