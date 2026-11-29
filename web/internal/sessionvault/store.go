// Package sessionvault limits credential storage to the current OS user.
package sessionvault

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

const maxRecordBytes = 128 << 10

var (
	ErrUnavailable = errors.New("Le coffre de session ChatGPT est indisponible.")
	ErrInUse       = errors.New("Brief Studio est déjà ouvert avec ce profil.")
)

type Store interface {
	Load() ([]byte, error)
	Save([]byte) error
	Delete() error
}

// Open locks the profile until closer.Close so only one process can rotate its
// refresh token. A non-nil closer must be held even if the vault cannot open.
func Open(profileDir string) (Store, io.Closer, error) {
	canonical, lock, err := openProfile(profileDir)
	if err != nil {
		return nil, nil, err
	}
	store, err := openStore(canonical)
	return store, lock, err
}

// OpenWithModelKeys opens two independent vault items under one profile lock.
// The error describes the profile or ChatGPT vault. A nil model store means
// model-key storage is unavailable even if the ChatGPT store is healthy.
func OpenWithModelKeys(profileDir string) (sessionStore, modelStore Store, lock io.Closer, err error) {
	canonical, lock, err := openProfile(profileDir)
	if err != nil {
		return nil, nil, nil, err
	}
	sessionStore, err = openStore(canonical)
	return sessionStore, openOptional(canonical, openModelStore), lock, err
}

// Stores separates ChatGPT, model credentials and each optional source.
type Stores struct {
	Session, ModelKeys, Discord, X Store
}

// OpenAll uses one profile lock for all vault items. The error describes the
// profile lock or ChatGPT store; an unavailable optional store is nil.
func OpenAll(profileDir string) (Stores, io.Closer, error) {
	canonical, lock, err := openProfile(profileDir)
	if err != nil {
		return Stores{}, nil, err
	}
	session, err := openStore(canonical)
	return Stores{
		Session: session, ModelKeys: openOptional(canonical, openModelStore),
		Discord: openOptional(canonical, openDiscordSourceStore), X: openOptional(canonical, openXSourceStore),
	}, lock, err
}

func openOptional(profile string, open func(string) (Store, error)) Store {
	store, err := open(profile)
	if err != nil {
		return nil
	}
	return store
}

// ReadPrivateProfileFile reads bounded legacy settings without following a
// linked file. The caller holds the profile lock for credential migration.
func ReadPrivateProfileFile(path string, limit int64) ([]byte, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() || before.Size() > limit {
		return nil, ErrUnavailable
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	after, err := file.Stat()
	if err != nil || !os.SameFile(before, after) || !privateProfileFile(file, after) {
		return nil, ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		clear(data)
		return nil, ErrUnavailable
	}
	return data, nil
}

func openProfile(profileDir string) (string, io.Closer, error) {
	absolute, err := filepath.Abs(profileDir)
	if err != nil || os.MkdirAll(absolute, 0o700) != nil {
		return "", nil, ErrUnavailable
	}
	canonical, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", nil, ErrUnavailable
	}
	lock, err := lockProfile(canonical)
	if err != nil {
		return "", nil, err
	}
	return canonical, lock, nil
}
