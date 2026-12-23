package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Only main enables first-use migration. Tools that read configs as data,
// status-only commands and unit tests must not touch a user's native store.
type credentialStartup struct {
	enabled     bool
	defaultAuto bool
	once        sync.Once
	probe       sync.Once
	missing     bool
	auto        bool
	err         error
}

var startupCredentials credentialStartup

// EnableCredentialMigration must be called before starting any goroutines
// that can load credentials. Previews require an explicit opt-in.
func EnableCredentialMigration(defaultAuto bool) {
	startupCredentials.enabled = true
	startupCredentials.defaultAuto = defaultAuto
}

func prepareCredentials() error {
	p := &startupCredentials
	if !p.enabled {
		return nil
	}
	p.once.Do(func() {
		p.err = p.prepare(systemCredentials(), os.Stderr, secretServiceAbsent)
	})
	return p.err
}

func (p *credentialStartup) prepare(m credentialManager, report io.Writer, absent func() bool) error {
	if err := CheckHome(); err != nil {
		return err
	}
	dir, main, _, _ := Paths()
	if st, err := os.Lstat(dir); err == nil && !st.IsDir() {
		return errors.New("credential directory must be a physical directory")
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	policy, err := ownerDoc(main)
	if err != nil {
		return err
	}
	mode, _ := policy["secret_store"].(string)
	if mode == "file" || mode == "" && !p.defaultAuto {
		return nil
	}
	p.auto = true
	// No initialization writes for empty profiles, or for homes where
	// every credential already has a reference. Do not fetch inactive keys.
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	raw, err := typeSafeRaw(dir)
	if err != nil {
		return err
	}
	if raw != "" && !strings.HasPrefix(raw, "keychain:") {
		if mode == "" && p.missingService(report, absent) {
			p.auto = false
			return nil
		}
		return m.migrateOwners(report, true)
	}
	var invalidProfile bool
	for _, entry := range entries {
		file := entry.Name()
		if file != "config.json" && file != "skills.json" && file != "secrets.json" && !(strings.HasPrefix(file, "config.") && strings.HasSuffix(file, ".json")) {
			continue
		}
		_, fields, skipped, err := migrationInput(filepath.Join(dir, file), true)
		if err != nil {
			return err
		}
		invalidProfile = invalidProfile || skipped
		if hasPlainCredential(fields) {
			if mode == "" && p.missingService(report, absent) {
				p.auto = false
				break
			}
			return m.migrateOwners(report, true)
		}
	}
	if invalidProfile {
		fmt.Fprintln(report, skippedProfileWarning)
	}
	return nil
}

// Defer the session bus probe until the first plaintext migration or write.
// Environment-only sessions and noncredential reads need no native store.
func (p *credentialStartup) missingService(report io.Writer, absent func() bool) bool {
	p.probe.Do(func() {
		p.missing = absent()
		if p.missing {
			fmt.Fprintln(report, "celeste: Linux Secret Service unavailable. Using owner-only files for unprotected credentials.")
		}
	})
	return p.missing
}

func hasPlainCredential(fields map[credentialID]credentialDoc) bool {
	for id, obj := range fields {
		value, _ := obj[id.field].(string)
		if value != "" && !strings.HasPrefix(value, "keychain:") {
			return true
		}
	}
	return false
}
