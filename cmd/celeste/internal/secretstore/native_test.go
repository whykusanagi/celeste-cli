//go:build keyring_integration && (darwin || windows || linux)

package secretstore_test

import (
	"crypto/rand"
	"errors"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

// This opt-in test touches the OS store. Only use throwaway accounts, even
// on disposable runners. Never enumerate credentials or clear a service.
func TestNativeKeyring(t *testing.T) {
	store := secretstore.Keyring{}
	newAccount := func() string {
		t.Helper()
		ref, key, err := secretstore.NewReference("config.integration.json", "integration", "primary_api_key")
		if err != nil || key == "" {
			t.Fatal("could not generate an ephemeral account")
		}
		if parsed, ok := secretstore.Match(ref, "config.integration.json", "integration", "primary_api_key"); !ok || parsed != key {
			t.Fatal("generated account did not match its scope")
		}
		if _, err := store.Get(key); !errors.Is(err, secretstore.ErrNotFound) {
			t.Fatal("could not confirm that the ephemeral account is unused")
		}
		t.Cleanup(func() {
			if err := store.Delete(key); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
				t.Error("could not clean up ephemeral credential")
			}
		})
		return key
	}
	check := func(key, want string) {
		t.Helper()
		got, err := store.Get(key)
		if err != nil || got != want {
			t.Fatal("credential readback did not match")
		}
	}

	first := newAccount()
	old := rand.Text()
	if err := store.Set(first, old); err != nil {
		t.Fatal("could not write initial credential")
	}
	check(first, old)

	// Rotation writes and verifies the next generation before retiring the
	// previous one. In particular, a failed write must leave the first usable.
	second := newAccount()
	next := " leading\n" + rand.Text() + " 終 "
	if err := store.Set(second, next); err != nil {
		t.Fatal("could not write replacement credential")
	}
	check(second, next)
	check(first, old)
	if err := store.Delete(first); err != nil {
		t.Fatal("could not remove retired credential")
	}
	if got, err := store.Get(first); !errors.Is(err, secretstore.ErrNotFound) || got != "" {
		t.Fatal("retired credential was not reported missing")
	}
	check(second, next)
}
