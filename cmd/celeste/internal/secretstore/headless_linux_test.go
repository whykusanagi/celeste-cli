//go:build keyring_headless && linux

package secretstore_test

import (
	"bytes"
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

// Run in a separate process before opening a working Secret Service. The
// D-Bus library caches its session connection across calls.
func TestHeadlessKeyring(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(home, "missing-bus"))
	t.Setenv(config.EnvAPIKey, "")
	ref, key, err := secretstore.NewReference("config.json", "", "api_key")
	if err != nil || key == "" {
		t.Fatal("could not generate test account")
	}
	if got, err := (secretstore.Keyring{}).Get(key); !errors.Is(err, secretstore.ErrUnavailable) || got != "" {
		t.Fatal("a missing bus must report an unavailable store, not a missing entry")
	}
	dir, path, _, _ := config.Paths()
	if dir != filepath.Join(home, ".celeste") || path != filepath.Join(dir, "config.json") {
		t.Fatal("configuration directory escaped the temporary home")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(value string) []byte {
		t.Helper()
		data := []byte(`{"api_key":"` + value + `"}`)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return data
	}
	unchanged := func(want []byte) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(want, data) {
			t.Fatal("credential file changed without a working keyring")
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("credential file must remain owner-only")
		}
	}

	value := rand.Text()
	before := write(value)
	var report bytes.Buffer
	if err := config.MigrateKeychain(&report); err == nil || bytes.Contains(report.Bytes(), []byte(value)) || bytes.Contains([]byte(err.Error()), []byte(value)) {
		t.Fatal("migration must fail without exposing the credential")
	}
	unchanged(before)
	// An explicit but broken bus must fail above. With no session at
	// all, automatic startup may keep reading an existing private file.
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	log, err := os.CreateTemp(home, "diagnostics")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = log
	defer func() {
		os.Stderr = old
		log.Close()
	}()
	config.EnableCredentialMigration(true)
	c, err := config.Load()
	if err != nil || c.APIKey != value {
		t.Fatal("existing file credential was not usable")
	}
	override := rand.Text()
	t.Setenv(config.EnvAPIKey, override)
	c, err = config.LoadNamedWithEnv("")
	if err != nil || c.APIKey != override {
		t.Fatal("environment override lost precedence")
	}
	unchanged(before)
	warnings, err := os.ReadFile(log.Name())
	if err != nil || bytes.Count(warnings, []byte("Secret Service unavailable")) != 1 ||
		bytes.Contains(warnings, []byte(value)) || bytes.Contains(warnings, []byte(override)) {
		t.Fatal("expected one redacted warning across both loads")
	}
	t.Setenv(config.EnvAPIKey, "")
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(home, "missing-bus"))
	before = write(ref)
	if _, err := config.Load(); err == nil {
		t.Fatal("unreadable keychain reference was accepted")
	}
	unchanged(before)
}
