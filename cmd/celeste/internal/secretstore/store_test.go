package secretstore

import (
	"errors"
	"strings"
	"testing"
)

// memoryStore models a keychain without relying on the host's login session.
type memoryStore map[string]string

func (m memoryStore) Get(account string) (string, error) {
	if value, ok := m[account]; ok {
		return value, nil
	}
	return "", ErrNotFound
}
func (m memoryStore) Set(account, value string) error { m[account] = value; return nil }
func (m memoryStore) Delete(account string) error {
	if _, ok := m[account]; !ok {
		return ErrNotFound
	}
	delete(m, account)
	return nil
}

func TestReferenceIsCanonicalAndScoped(t *testing.T) {
	store := memoryStore{}
	one, err := Reference("profile/default", "api_key")
	if err != nil {
		t.Fatal(err)
	}
	two, err := Reference("profile/work", "api_key")
	if err != nil || one == two {
		t.Fatal("profiles must have distinct references", err)
	}
	for _, ref := range []string{one, two} {
		account, ok := ParseReference(ref)
		if !ok || account == "" {
			t.Fatalf("could not parse %q", ref)
		}
		if err := store.Set(account, "secret"); err != nil {
			t.Fatal(err)
		}
		got, err := store.Get(account)
		if err != nil || got != "secret" || strings.Contains(ref, got) {
			t.Fatalf("reference leaked the credential or retrieval failed: %v", err)
		}
		if err := store.Delete(account); err != nil {
			t.Fatal(err)
		}
		if _, err := store.Get(account); !errors.Is(err, ErrNotFound) {
			t.Fatalf("delete did not remove the entry: %v", err)
		}
	}
}

func TestRejectMalformedReferences(t *testing.T) {
	for _, ref := range []string{"secret", "keychain:celeste-cli/v1::api_key", "keychain:other/v1:cHJvZmlsZS9kZWZhdWx0:api_key", "keychain:celeste-cli/v1:cHJvZmlsZS9kZWZhdWx0:API_key", "keychain:celeste-cli/v1:%%%:api_key", "keychain:celeste-cli/v1:cHJvZmlsZS9kZWZhdWx0:api_key:extra"} {
		if _, ok := ParseReference(ref); ok {
			t.Fatalf("accepted %q", ref)
		}
	}
	for _, tc := range [][2]string{{"", "api_key"}, {"profile/x", ""}, {"profile/x", "ApiKey"}, {"profile\nother", "api_key"}} {
		if _, err := Reference(tc[0], tc[1]); err == nil {
			t.Fatalf("accepted scope=%q field=%q", tc[0], tc[1])
		}
	}
}
