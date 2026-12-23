//go:build keyring_integration && (windows || linux)

package secretstore_test

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

// Exercise the actual CLI in fresh processes. Only run on disposable accounts.
// HOME isolates the profile, but the credential store belongs to the OS user.
func TestNativeCredentialCLI(t *testing.T) {
	bin := os.Getenv("CELESTE_INTEGRATION_BIN")
	if bin == "" {
		t.Skip("set CELESTE_INTEGRATION_BIN to a trusted CLI executable")
	}
	previous := os.Getenv("CELESTE_ROLLBACK_BIN")
	if !filepath.IsAbs(bin) || previous != "" && !filepath.IsAbs(previous) {
		t.Fatal("expected absolute binary paths")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".celeste")
	canary := func() string { return "celste-test-" + rand.Text() }
	first, second, named, management, skill := canary(), canary(), canary(), canary(), canary()
	checkOutput := func(text string) {
		t.Helper()
		for _, value := range []string{first, second, named, management, skill} {
			if strings.Contains(text, value) || strings.Contains(text, base64.StdEncoding.EncodeToString([]byte(value))) {
				t.Fatal("synthetic credential leaked")
			}
		}
	}
	invoke := func(exe, root, input string, args ...string) (string, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Dir = root
		cmd.Env = []string{"HOME=" + root, "USERPROFILE=" + root, "APPDATA=" + root, "LOCALAPPDATA=" + root,
			"CELESTE_TEST_KEYCHAIN=1", "CELESTE_NO_AUTO_UPGRADE=1"}
		for _, name := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "DBUS_SESSION_BUS_ADDRESS", "XDG_RUNTIME_DIR", "XDG_DATA_HOME"} {
			if v, ok := os.LookupEnv(name); ok {
				cmd.Env = append(cmd.Env, name+"="+v)
			}
		}
		cmd.Stdin = strings.NewReader(input)
		output, err := cmd.CombinedOutput()
		checkOutput(string(output))
		return string(output), err
	}
	run := func(exe, root, input string, args ...string) string {
		t.Helper()
		output, err := invoke(exe, root, input, args...)
		if err != nil {
			t.Fatalf("CLI %v failed: %v", args, err)
		}
		return output
	}
	config := func(input string, args ...string) string {
		t.Helper()
		return run(bin, home, input, append([]string{"config"}, args...)...)
	}
	expectStatus := func(output, want string) {
		t.Helper()
		for line := range strings.SplitSeq(output, "\n") {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "API Key:"); ok && strings.TrimSpace(v) == want {
				return
			}
		}
		t.Fatal("unexpected provider credential status")
	}
	// Keep a 2.0-style backup in memory. No backup secrets on the test
	// volume while we scan the migrated profile (including any CLI logs).
	backup := map[string]string{
		"config.json":      `{"context_limit":40000,"api_key":"` + first + `","xai_management_api_key":"` + management + `"}`,
		"config.work.json": `{"context_limit":40000,"api_key":"` + named + `"}`,
		"skills.json":      `{"venice_api_key":"` + skill + `"}`,
	}
	restore := func(root string) {
		t.Helper()
		d := filepath.Join(root, ".celeste")
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
		for owner, data := range backup {
			if err := os.WriteFile(filepath.Join(d, owner), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	restore(home)
	store := secretstore.Keyring{}
	// Never enumerate the user's store. Only retire scoped references
	// from this fresh directory whose values match our generated canaries.
	type slot struct{ owner, field string }
	mainKey := slot{"config.json", "api_key"}
	workKey := slot{"config.work.json", "api_key"}
	slots := map[slot]string{
		mainKey: first, workKey: named,
		{"config.json", "xai_management_api_key"}: management,
		{"skills.json", "venice_api_key"}:         skill,
	}
	accountFor := func(s slot) string {
		var doc map[string]any
		data, err := os.ReadFile(filepath.Join(dir, s.owner))
		if err != nil || json.Unmarshal(data, &doc) != nil {
			t.Error("cannot read test credential owner", s.owner)
			return ""
		}
		raw, _ := doc[s.field].(string)
		account, _ := secretstore.Match(raw, s.owner, "", s.field)
		return account
	}
	known := map[string]string{}
	t.Cleanup(func() {
		// Capture references even if the CLI exited before verification.
		for s, want := range slots {
			if account := accountFor(s); account != "" {
				known[account] = want
			}
		}
		for account, want := range known {
			value, err := store.Get(account)
			if errors.Is(err, secretstore.ErrNotFound) {
				continue
			}
			// Rotation can write the next account before exiting unsuccessfully.
			if err != nil || (value != want && value != second) || store.Delete(account) != nil {
				t.Error("could not safely clean up synthetic account")
				continue
			}
			if _, err := store.Get(account); !errors.Is(err, secretstore.ErrNotFound) {
				t.Error("could not confirm cleanup")
			}
		}
	})
	verify := func(s slot, want string) string {
		t.Helper()
		account := accountFor(s)
		if account == "" {
			t.Fatal("missing scoped reference", s)
		}
		known[account] = want
		if value, err := store.Get(account); err != nil || value != want {
			t.Fatal("OS entry did not match", s)
		}
		return account
	}
	checkFiles := func() {
		t.Helper()
		err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if !d.Type().IsRegular() {
				return errors.New("unexpected test profile file type")
			}
			data, err := os.ReadFile(path)
			checkOutput(string(data))
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	missing := func(account string) {
		t.Helper()
		if _, err := store.Get(account); !errors.Is(err, secretstore.ErrNotFound) {
			t.Fatal("credential not retired")
		}
	}
	output := config("", "--show")
	expectStatus(output, "set (keychain)")
	for s, value := range slots {
		if !strings.Contains(output, "Moved "+s.field+" to OS keychain") {
			t.Fatal("missing migration notice for", s.field)
		}
		verify(s, value)
	}
	checkFiles()
	t.Log("credential-check migration")
	old := accountFor(mainKey)
	expectStatus(config("", "--show"), "set (keychain)")
	expectStatus(run(bin, home, "", "-config", "work", "config", "--show"), "set (keychain)")
	t.Log("credential-check reload")
	config(second+"\n", "--set-key-stdin")
	slots[mainKey] = second
	next := verify(mainKey, second)
	missing(old)
	expectStatus(config("", "--show"), "set (keychain)")
	checkFiles()
	t.Log("credential-check rotation")
	config("", "--delete-key")
	missing(next)
	expectStatus(config("", "--show"), "(not set)")
	for s, value := range slots {
		if s != mainKey {
			verify(s, value)
		}
	}
	checkFiles()
	t.Log("credential-check deletion")
	if runtime.GOOS == "windows" {
		// go-keyring rejects Windows credential blobs larger than 2,560
		// bytes. Exercise a real failed migration without changing the OS
		// policy or interfering with any other Credential Manager entry.
		oversize := first + strings.Repeat("x", 2561-len(first))
		slots[mainKey] = oversize
		before := `{"api_key":"` + oversize + `"}`
		path := filepath.Join(dir, mainKey.owner)
		if err := os.WriteFile(path, []byte(before), 0600); err != nil {
			t.Fatal(err)
		}
		msg, err := invoke(bin, home, "", "config", "--show")
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || !strings.Contains(msg, "could not save api_key in the OS keychain") {
			t.Fatal("expected a rejected credential migration")
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != before {
			t.Fatal("failed migration did not retain the original profile")
		}
		t.Log("credential-check retention")
	}
	if previous != "" {
		// Start from the complete original backup in a clean directory.
		// Never give an old CLI a live or keychain-backed profile.
		rollback := t.TempDir()
		restore(rollback)
		if !strings.HasPrefix(run(previous, rollback, "", "version"), "Celeste CLI 2.0.0 ") {
			t.Fatal("expected a 2.0.0 rollback executable")
		}
		mask := func(s string) string { return s[:4] + "..." + s[len(s)-4:] }
		expectStatus(run(previous, rollback, "", "config", "--show"), mask(first))
		expectStatus(run(previous, rollback, "", "-config", "work", "config", "--show"), mask(named))
		t.Log("credential-check rollback")
	}
}
