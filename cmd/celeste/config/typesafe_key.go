package config

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

// TypeSafe has one shared owner outside the JSON profiles. Keep the legacy
// filename so a protected key cannot be shadowed by a stale plaintext copy.
const typeSafeOwner = "typesafe.key"

var typeSafeID = credentialID{field: "typesafe_api_key"}

func typeSafeRaw(dir string) (string, error) {
	if !filepath.IsAbs(dir) {
		return "", errors.New("no absolute TypeSafe credential directory")
	}
	if st, err := os.Lstat(dir); os.IsNotExist(err) {
		return "", nil
	} else if err != nil || !st.IsDir() {
		return "", errors.New("invalid TypeSafe credential directory")
	}
	f, err := openRegularNoFollow(filepath.Join(dir, typeSafeOwner))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", errors.New("cannot open TypeSafe credential file")
	}
	defer f.Close()
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return "", errors.New("cannot read TypeSafe credential file")
	}
	raw := strings.TrimSpace(string(data))
	if strings.ContainsAny(raw, "\r\n\x00") {
		return "", errors.New("invalid TypeSafe credential file")
	}
	if strings.HasPrefix(raw, "keychain:") {
		if _, ok := secretstore.Match(raw, typeSafeOwner, "", typeSafeID.field); !ok {
			return "", errors.New("invalid TypeSafe keychain reference")
		}
	}
	return raw, nil
}

// ReadTypeSafeKey resolves the saved value. Runtime environment overrides
// are handled by Jev before calling this function.
func ReadTypeSafeKey(home string) (string, error) {
	raw, err := typeSafeRaw(filepath.Join(home, ".celeste"))
	if err != nil {
		return "", err
	}
	return systemCredentials().resolve(typeSafeOwner, typeSafeID, raw)
}

// Caller holds the same lock as the JSON owners. Check the file again after
// a potentially slow unlock dialog, before replacing the previous generation.
func (m credentialManager) replaceTypeSafe(dir, previous, value string, protect bool) (result error) {
	if value == "" || len(value) > 65535 || strings.ContainsAny(value, "\r\n\x00") || strings.HasPrefix(value, "keychain:") {
		return errors.New("invalid TypeSafe key")
	}
	old, protected := secretstore.Match(previous, typeSafeOwner, "", typeSafeID.field)
	if protected {
		if _, err := m.resolve(typeSafeOwner, typeSafeID, previous); err != nil {
			return err
		}
		protect = true
	}
	batch := credentialBatch{store: m.store}
	defer batch.rollback(&result)
	raw := value
	if protect {
		ref, err := batch.put(typeSafeOwner, typeSafeID, value)
		if err != nil {
			return err
		}
		raw = ref
	}
	current, err := typeSafeRaw(dir)
	if err != nil || current != previous {
		return errors.New("TypeSafe key changed during update")
	}
	if err := atomicfile.Replace(filepath.Join(dir, typeSafeOwner), []byte(raw+"\n"), 0600); err != nil {
		return errors.New("could not publish TypeSafe credential")
	}
	batch.pending = nil
	if protected {
		if err := m.store.Delete(old); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
			return errors.New("TypeSafe key updated, previous OS entry may need manual removal")
		}
	}
	return nil
}

func (m credentialManager) migrateTypeSafe(dir string, automatic bool, report io.Writer) error {
	raw, err := typeSafeRaw(dir)
	if err != nil || raw == "" {
		return err
	}
	if strings.HasPrefix(raw, "keychain:") {
		if !automatic {
			_, err = m.resolve(typeSafeOwner, typeSafeID, raw)
		}
		return err
	}
	if err := m.replaceTypeSafe(dir, raw, raw, true); err != nil {
		return err
	}
	fmt.Fprintln(report, "Moved TypeSafe key to OS keychain")
	return nil
}

// SaveTypeSafeKey follows the same policy as a first provider key write.
// A global file opt-out can never export an existing protected credential.
func SaveTypeSafeKey(home, value string) (bool, error) {
	if !filepath.IsAbs(home) {
		return false, errors.New("no home for TypeSafe credentials")
	}
	dir := filepath.Join(home, ".celeste")
	unlock, err := credentialLockAt(dir)
	if err != nil {
		return false, err
	}
	defer unlock()
	previous, err := typeSafeRaw(dir)
	if err != nil {
		return false, err
	}
	policy, err := ownerDoc(filepath.Join(dir, "config.json"))
	if err != nil {
		return false, err
	}
	protect := strings.HasPrefix(previous, "keychain:") || policy["secret_store"] == "auto" ||
		policy["secret_store"] == nil && startupCredentials.auto && !startupCredentials.missingService(os.Stderr, secretServiceAbsent)
	return protect, systemCredentials().replaceTypeSafe(dir, previous, value, protect)
}

// DeleteTypeSafeKey never changes the caller's environment or provider keys.
func DeleteTypeSafeKey() error { return systemCredentials().removeTypeSafe() }
func (m credentialManager) removeTypeSafe() error {
	unlock, err := credentialLock()
	if err != nil {
		return err
	}
	defer unlock()
	dir, _, _, _ := Paths()
	raw, err := typeSafeRaw(dir)
	if err != nil || raw == "" {
		return err
	}
	if key, ok := secretstore.Match(raw, typeSafeOwner, "", typeSafeID.field); ok {
		if err := m.store.Delete(key); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
			return errors.New("could not remove the TypeSafe OS credential")
		}
	}
	if current, err := typeSafeRaw(dir); err != nil || current != raw {
		return errors.New("TypeSafe credential changed during deletion")
	}
	return os.Remove(filepath.Join(dir, typeSafeOwner))
}
