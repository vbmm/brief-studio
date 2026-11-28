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
	modelStore, modelErr := openModelStore(canonical)
	if modelErr != nil {
		modelStore = nil
	}
	return sessionStore, modelStore, lock, err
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
