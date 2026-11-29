package sessionvault

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsVaultCiphertextRoundTrip(t *testing.T) {
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("empty vault: %v", err)
	}
	first := []byte("synthetic refresh token record A")
	second := []byte("synthetic refresh token record B")
	for _, record := range [][]byte{first, second} {
		if err := store.Save(record); err != nil {
			t.Fatal(err)
		}
		onDisk, err := os.ReadFile(filepath.Join(dir, windowsSessionFile))
		if err != nil || len(onDisk) == 0 || bytes.Contains(onDisk, record) {
			t.Fatalf("missing ciphertext or plaintext exposed on disk: %v", err)
		}
		reopened, err := openStore(dir)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := reopened.Load()
		if err != nil || !bytes.Equal(loaded, record) {
			t.Fatalf("reopened vault did not restore the record: %v", err)
		}
	}
	if err := store.Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Load(); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("vault after deletion: %v", err)
	}
	if err := store.Delete(); err != nil {
		t.Fatalf("repeat vault deletion: %v", err)
	}
}

func TestWindowsVaultRejectsInvalidRecords(t *testing.T) {
	dir := t.TempDir()
	store, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Save(make([]byte, maxRecordBytes+1)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("oversized record: %v", err)
	}
	for _, invalid := range [][]byte{[]byte("not DPAPI"), make([]byte, maxWindowsSealedBytes+1)} {
		if err := os.WriteFile(filepath.Join(dir, windowsSessionFile), invalid, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Load(); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("invalid ciphertext: %v", err)
		}
	}
}

func TestWindowsVaultProfileLockReleasesOnClose(t *testing.T) {
	dir := t.TempDir()
	first, err := lockProfile(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = first.Close() })
	if second, err := lockProfile(dir); !errors.Is(err, ErrInUse) {
		if second != nil {
			_ = second.Close()
		}
		t.Fatalf("duplicate profile lock: %v", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := lockProfile(dir)
	if err != nil {
		t.Fatalf("reacquiring released profile lock: %v", err)
	}
	_ = second.Close()
}

func TestWindowsModelKeyVaultKeepsSessionCiphertextSeparate(t *testing.T) {
	profile := t.TempDir()
	session, models, lock, err := OpenWithModelKeys(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if _, duplicate, err := Open(profile); !errors.Is(err, ErrInUse) || duplicate != nil {
		if duplicate != nil {
			_ = duplicate.Close()
		}
		t.Fatalf("model-key startup did not hold the existing profile lock: %v", err)
	}
	sessionRecord := []byte("synthetic ChatGPT session")
	modelRecord := []byte("synthetic provider key")
	if err := session.Save(sessionRecord); err != nil {
		t.Fatal(err)
	}
	if err := models.Save(modelRecord); err != nil {
		t.Fatal(err)
	}
	if value, err := session.Load(); err != nil || !bytes.Equal(value, sessionRecord) {
		t.Fatalf("model key write modified the session record: %v", err)
	}
	if value, err := models.Load(); err != nil || !bytes.Equal(value, modelRecord) {
		t.Fatalf("failed to restore the model-key record: %v", err)
	}
	sealed, err := os.ReadFile(filepath.Join(profile, ".model-keys.dpapi"))
	if err != nil || len(sealed) == 0 || bytes.Contains(sealed, modelRecord) {
		t.Fatalf("model key record was not sealed: %v", err)
	}
	if err := models.Delete(); err != nil {
		t.Fatal(err)
	}
	if value, err := session.Load(); err != nil || !bytes.Equal(value, sessionRecord) {
		t.Fatalf("model key removal modified the session record: %v", err)
	}
	// Even a manual ciphertext swap cannot open a model secret as a session.
	if err := os.WriteFile(filepath.Join(profile, windowsSessionFile), sealed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Load(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("session namespace accepted model ciphertext: %v", err)
	}
}

func TestWindowsSourceVaultCiphertextsCannotBeSwapped(t *testing.T) {
	profile := t.TempDir()
	session, models, previousLock, err := OpenWithModelKeys(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer previousLock.Close()
	sessionRecord := []byte("synthetic existing session")
	modelRecord := []byte("synthetic existing model key")
	if err := session.Save(sessionRecord); err != nil {
		t.Fatal(err)
	}
	if err := models.Save(modelRecord); err != nil {
		t.Fatal(err)
	}
	if err := previousLock.Close(); err != nil {
		t.Fatal(err)
	}

	stores, lock, err := OpenAll(profile)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if data, err := stores.Session.Load(); err != nil || !bytes.Equal(data, sessionRecord) {
		t.Fatalf("source vault startup lost the existing session: %v", err)
	}
	if data, err := stores.ModelKeys.Load(); err != nil || !bytes.Equal(data, modelRecord) {
		t.Fatalf("source vault startup lost the existing model key: %v", err)
	}
	discordRecord := []byte("synthetic Discord data")
	xRecord := []byte("synthetic X data")
	if err := stores.Discord.Save(discordRecord); err != nil {
		t.Fatal(err)
	}
	if err := stores.X.Save(xRecord); err != nil {
		t.Fatal(err)
	}
	if data, err := stores.Discord.Load(); err != nil || !bytes.Equal(data, discordRecord) {
		t.Fatalf("Discord record did not round trip: %v", err)
	}
	if data, err := stores.X.Load(); err != nil || !bytes.Equal(data, xRecord) {
		t.Fatalf("X record did not round trip: %v", err)
	}
	sealed, err := os.ReadFile(filepath.Join(profile, ".source-discord.dpapi"))
	if err != nil || len(sealed) == 0 || bytes.Contains(sealed, discordRecord) {
		t.Fatalf("Discord record was missing or exposed as plaintext: %v", err)
	}
	if err := os.WriteFile(filepath.Join(profile, ".source-x.dpapi"), sealed, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := stores.X.Load(); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("X vault accepted Discord ciphertext: %v", err)
	}
}
