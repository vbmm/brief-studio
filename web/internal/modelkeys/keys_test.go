package modelkeys

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"briefstudio/web/internal/modelapi"
)

const (
	fixtureClaude = "fixture-claude"
	fixtureGemini = "fixture-gemini"
)

type fixtureStore struct {
	record []byte
	err    error
	writes int
}

func (s *fixtureStore) Load() ([]byte, error) {
	return bytes.Clone(s.record), s.err
}

func (s *fixtureStore) Save(record []byte) error {
	s.writes++
	if s.err != nil {
		return s.err
	}
	s.record = bytes.Clone(record)
	return nil
}

func (s *fixtureStore) Delete() error {
	s.writes++
	if s.err != nil {
		return s.err
	}
	s.record = nil
	return nil
}

func openFixture(t *testing.T, store *fixtureStore) *Keys {
	t.Helper()
	keys, err := Open(store)
	if err != nil || !keys.Available() {
		t.Fatalf("could not open fixture vault: %v", err)
	}
	return keys
}

func TestProviderKeysShareNeitherValuesNorBindings(t *testing.T) {
	store := &fixtureStore{}
	keys := openFixture(t, store)
	for _, provider := range []modelapi.Provider{modelapi.Claude, modelapi.Gemini} {
		if err := keys.Set(provider, fixtureClaude); err != nil {
			t.Fatal(err)
		}
	}
	_, claudeOwner := keys.Get(modelapi.Claude)
	_, geminiOwner := keys.Get(modelapi.Gemini)
	if claudeOwner == "" || geminiOwner == "" || claudeOwner == geminiOwner || bytes.Contains([]byte(claudeOwner), []byte(fixtureClaude)) {
		t.Fatal("provider bindings were absent, shared, or contained the key")
	}
	keys = openFixture(t, store)
	if key, owner := keys.Get(modelapi.Claude); key != fixtureClaude || owner != claudeOwner {
		t.Fatal("reopening changed a valid key or its existing binding")
	}
	if err := keys.Set(modelapi.Claude, fixtureClaude); err != nil || store.writes != 2 {
		t.Fatalf("reentering the same key rewrote the record: %v", err)
	}
	if err := keys.Set(modelapi.Claude, fixtureGemini); err != nil {
		t.Fatal(err)
	}
	if key, owner := keys.Get(modelapi.Claude); key != fixtureGemini || owner == claudeOwner || owner == geminiOwner {
		t.Fatal("replacing a key reused a prior authorization binding")
	}
	if key, owner := keys.Get(modelapi.Gemini); key != fixtureClaude || owner != geminiOwner {
		t.Fatal("changing one provider changed the other provider's authorization")
	}
	if err := keys.Remove(modelapi.Claude); err != nil {
		t.Fatal(err)
	}
	if key, owner := openFixture(t, store).Get(modelapi.Claude); key != "" || owner != "" {
		t.Fatal("removed key reappeared after reopening")
	}
	if err := keys.Remove(modelapi.Gemini); err != nil || len(store.record) != 0 {
		t.Fatalf("last key did not remove the sealed record: %v", err)
	}
}

func TestFailedWritesKeepExistingKeysAndBindings(t *testing.T) {
	store := &fixtureStore{}
	keys := openFixture(t, store)
	if err := keys.Set(modelapi.Claude, fixtureClaude); err != nil {
		t.Fatal(err)
	}
	_, previousOwner := keys.Get(modelapi.Claude)
	previousRecord := bytes.Clone(store.record)
	store.err = errors.New("fixture failure with sensitive details")
	operations := []func() error{
		func() error { return keys.Set(modelapi.Claude, fixtureGemini) },
		func() error { return keys.Remove(modelapi.Claude) },
	}
	for _, operation := range operations {
		if err := operation(); !errors.Is(err, ErrUnavailable) || err.Error() != ErrUnavailable.Error() {
			t.Fatal("failed write did not return the safe vault error")
		}
		if key, owner := keys.Get(modelapi.Claude); key != fixtureClaude || owner != previousOwner || !bytes.Equal(store.record, previousRecord) {
			t.Fatal("failed write changed existing key, binding, or sealed record")
		}
	}
}

func TestUnreadableVaultFailsClosed(t *testing.T) {
	for _, store := range []*fixtureStore{
		{err: errors.New("fixture read denied")},
		{record: []byte(`{"version":2,"keys":[]}`)},
		{record: []byte(`{"version":1,"keys":null}`)},
		{record: []byte(`{"version":1,"keys":[]} {}`)},
		{record: []byte(`{"version":1,"keys":[{"provider":"claude","key":"fixture","owner":"invalid"}]}`)},
	} {
		keys, err := Open(store)
		if !errors.Is(err, ErrUnavailable) || keys == nil || keys.Available() {
			t.Fatal("unreadable contents did not disable the vault")
		}
		if err := keys.Set(modelapi.Claude, fixtureClaude); !errors.Is(err, ErrUnavailable) {
			t.Fatal("unreadable vault accepted a replacement")
		}
		if err := keys.Remove(modelapi.Claude); !errors.Is(err, ErrUnavailable) || store.writes != 0 {
			t.Fatal("unreadable vault was overwritten")
		}
	}
	keys, err := Open(nil)
	if !errors.Is(err, ErrUnavailable) || keys == nil || keys.Available() {
		t.Fatal("missing vault allowed memory-backed credentials")
	}
	if key, owner := keys.Get(modelapi.Claude); key != "" || owner != "" {
		t.Fatal("unavailable vault disclosed key or binding")
	}
	if _, err := Open(&fixtureStore{err: os.ErrNotExist}); err != nil {
		t.Fatal("missing sealed record did not represent an empty available vault")
	}
}

func TestModelKeyValidationPrecedesVaultWrites(t *testing.T) {
	store := &fixtureStore{}
	keys := openFixture(t, store)
	if err := keys.Set("unknown", fixtureClaude); !errors.Is(err, ErrInvalidKey) {
		t.Fatal("unrecognized provider accepted")
	}
	if err := keys.Set(modelapi.Claude, " key with whitespace "); !errors.Is(err, ErrInvalidKey) {
		t.Fatal("invalid key accepted or normalized in the vault")
	}
	if err := keys.Remove("unknown"); !errors.Is(err, ErrInvalidKey) || store.writes != 0 {
		t.Fatal("invalid edits modified the vault")
	}
}

func TestConcurrentProviderUpdatesAreBothDurable(t *testing.T) {
	store := &fixtureStore{}
	keys := openFixture(t, store)
	results := make(chan error, 2)
	go func() { results <- keys.Set(modelapi.Claude, fixtureClaude) }()
	go func() { results <- keys.Set(modelapi.Gemini, fixtureGemini) }()
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	keys = openFixture(t, store)
	first, _ := keys.Get(modelapi.Claude)
	second, _ := keys.Get(modelapi.Gemini)
	if first != fixtureClaude || second != fixtureGemini {
		t.Fatal("simultaneous saves lost one provider")
	}
}
