package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/filelock"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

// File owners, not merged runtime profiles, determine keychain accounts.
var credentialFields = []string{
	"api_key", "elevenlabs_api_key", "xai_management_api_key",
	"venice_api_key", "tarot_auth_token", "twitter_bearer_token", "twitter_api_key", "twitter_api_secret",
	"twitter_access_token", "twitter_access_token_secret", "twitch_client_secret", "youtube_api_key",
	"ipfs_api_key", "ipfs_api_secret", "alchemy_api_key", "blockmon_alchemy_api_key",
}
var laneFields = []string{"primary_api_key", "reviewer_api_key"}

type credentialID struct{ lane, field string }
type credential struct{ raw, value string }
type credentialSnapshot map[string]map[credentialID]credential
type credentialDoc = map[string]any
type credentialManager struct{ store secretstore.Store }

func systemCredentials() credentialManager { return credentialManager{secretstore.Keyring{}} }

var errInvalidCredentialFile = errors.New("invalid credential file")
var errInvalidStorePolicy = errors.New("secret_store must be auto or file")

func credentialObject(b []byte) (credentialDoc, error) {
	var doc credentialDoc
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&doc) != nil || doc == nil || dec.Decode(new(any)) != io.EOF {
		return nil, errInvalidCredentialFile
	}
	// encoding/json accepts case-insensitive struct keys. A differently
	// cased file opt-out must not look absent to a raw-map migration.
	for name, value := range doc {
		if strings.EqualFold(name, "secret_store") && (name != "secret_store" || value != "auto" && value != "file") {
			return nil, errInvalidStorePolicy
		}
	}
	return doc, nil
}

func ownerDoc(path string) (credentialDoc, error) {
	f, err := openRegularNoFollow(path)
	if os.IsNotExist(err) {
		return credentialDoc{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, err
	}
	return credentialObject(data)
}

func credentialSlots(doc credentialDoc) (map[credentialID]credentialDoc, error) {
	slots := map[credentialID]credentialDoc{}
	add := func(obj credentialDoc, lane string, keys []string) error {
		for name := range obj {
			if !slices.Contains(keys, name) && slices.ContainsFunc(keys, func(k string) bool { return strings.EqualFold(k, name) }) {
				return errors.New("noncanonical credential field")
			}
		}
		for _, k := range keys {
			if v := obj[k]; v != nil {
				if _, ok := v.(string); !ok {
					return fmt.Errorf("invalid credential field %s", k)
				}
			}
			slots[credentialID{lane, k}] = obj
		}
		return nil
	}
	if err := add(doc, "", credentialFields); err != nil {
		return nil, err
	}
	orch, _ := doc["orchestrator"].(credentialDoc)
	for _, pair := range []struct {
		d   credentialDoc
		key string
	}{{doc, "orchestrator"}, {orch, "lanes"}} {
		for k := range pair.d {
			if k != pair.key && strings.EqualFold(k, pair.key) {
				return nil, errors.New("noncanonical lane configuration")
			}
		}
	}
	lanes, _ := orch["lanes"].(credentialDoc)
	for name, raw := range lanes {
		lane, ok := raw.(credentialDoc)
		if !ok || name == "" || len(name) > 256 || strings.ContainsAny(name, "\x00\r\n") {
			return nil, errors.New("invalid credential lane")
		}
		if err := add(lane, name, laneFields); err != nil {
			return nil, err
		}
	}
	return slots, nil
}

func (m credentialManager) resolve(owner string, id credentialID, raw string) (string, error) {
	if !strings.HasPrefix(raw, "keychain:") {
		return raw, nil
	}
	account, ok := secretstore.Match(raw, owner, id.lane, id.field)
	if !ok {
		return "", fmt.Errorf("invalid keychain reference for %s", id.field)
	}
	value, err := m.store.Get(account)
	if err != nil || value == "" {
		return "", fmt.Errorf("cannot read %s from OS keychain, unlock the store or restore this entry", id.field)
	}
	return value, nil
}

// decode resolves in memory only. Keep the original wire representation
// alongside its value so a later unrelated save cannot export a merged key.
func (m credentialManager) decode(path string, b []byte, c *Config) error {
	owner := filepath.Base(path)
	doc, err := credentialObject(b)
	if err != nil {
		return err
	}
	if _, ok := doc["secret_store"]; ok && owner != "config.json" {
		return errors.New("secret_store belongs in config.json only")
	}
	slots, err := credentialSlots(doc)
	if err != nil {
		return err
	}
	snapshot := map[credentialID]credential{}
	for id, obj := range slots {
		raw, _ := obj[id.field].(string)
		if raw == "" {
			continue
		}
		value, err := m.resolve(owner, id, raw)
		if err != nil {
			return err
		}
		snapshot[id] = credential{raw, value}
		obj[id.field] = value
	}
	if len(snapshot) > 0 {
		if c.credentials == nil {
			c.credentials = credentialSnapshot{}
		}
		c.credentials[owner] = snapshot
		b, err = json.Marshal(doc)
		if err != nil {
			return err
		}
	}
	if err = json.Unmarshal(b, c); err != nil {
		return errors.New("invalid configuration field")
	}
	if c.SecretStore != "" && c.SecretStore != "auto" && c.SecretStore != "file" {
		return errors.New("secret_store must be auto or file")
	}
	return nil
}

func (c *Config) mergeCredentials(other *Config) {
	if len(other.credentials) == 0 {
		return
	}
	if c.credentials == nil {
		c.credentials = credentialSnapshot{}
	}
	for k, v := range other.credentials {
		c.credentials[k] = v
	}
}
func (c *Config) CredentialStatus(field, value string) string {
	if field == "api_key" && strings.TrimSpace(os.Getenv(EnvAPIKey)) != "" {
		return "set (environment)"
	}
	if field == "venice_api_key" && value == "" && strings.TrimSpace(os.Getenv("VENICE_API_KEY")) != "" {
		return "set (environment)"
	}
	if value == "" {
		return "(not set)"
	}
	for _, s := range c.credentials {
		rec := s[credentialID{"", field}]
		if rec.value == value && strings.HasPrefix(rec.raw, "keychain:") {
			return "set (keychain)"
		}
	}
	return "set (file)"
}

// A batch owns only fresh random generations, never accounts read from
// a file. Commit transfers ownership to the file before old keys retire.
type credentialBatch struct {
	store   secretstore.Store
	pending []string
}

func (b *credentialBatch) rollback(result *error) {
	failed := false
	for _, key := range b.pending {
		if err := b.store.Delete(key); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
			failed = true
		}
	}
	if failed {
		*result = errors.Join(*result, errors.New("uncommitted OS keychain entries may need manual removal"))
	}
}
func (b *credentialBatch) commit(path string, doc credentialDoc) error {
	if err := commitCredentialDoc(path, doc); err != nil {
		return err
	}
	b.pending = nil
	return nil
}
func (b *credentialBatch) put(owner string, id credentialID, value string) (string, error) {
	ref, key, err := secretstore.NewReference(owner, id.lane, id.field)
	if err != nil {
		return "", err
	}
	// Set can report an error after a write. A timeout can also leave a
	// late orphan if the backend finishes after this best-effort rollback.
	b.pending = append(b.pending, key)
	if b.store.Set(key, value) != nil {
		return "", fmt.Errorf("could not save %s in the OS keychain, original file retained", id.field)
	}
	check, err := b.store.Get(key)
	if err != nil || check != value {
		return "", fmt.Errorf("could not verify %s in the OS keychain, original file retained", id.field)
	}
	return ref, nil
}

func credentialLock() (func(), error) {
	dir, _, _, _ := Paths()
	return credentialLockAt(dir)
}
func credentialLockAt(dir string) (func(), error) {
	if !filepath.IsAbs(dir) {
		return nil, errors.New("invalid credential directory")
	}
	if fi, err := os.Lstat(dir); err == nil && !fi.IsDir() {
		return nil, errors.New("credential directory must be a physical directory")
	}
	if !filelock.Supported {
		return nil, errors.New("credential locking is unavailable")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return filelock.Lock(filepath.Join(dir, ".credentials.lock"), 5*time.Second)
}

func commitCredentialDoc(path string, doc credentialDoc) error {
	if readOnlyFile(path) {
		return errReadOnly
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, 0600)
}

// MigrateKeychain is the explicit override for file mode. Each owner is
// atomic and a later failure can be retried safely.
func MigrateKeychain(report io.Writer) error { return systemCredentials().migrate(report) }
func (m credentialManager) migrate(report io.Writer) error {
	return m.migrateOwners(report, false)
}

// Named profiles may be unrelated to the current session. Do not let a
// malformed profile block other owners on startup, or partially migrate it.
// Selected profiles still fail in decode. Explicit migration remains strict,
// as do filesystem errors and failures during a keychain write.
func migrationInput(path string, automatic bool) (credentialDoc, map[credentialID]credentialDoc, bool, error) {
	owner := filepath.Base(path)
	named := owner != "config.json" && strings.HasPrefix(owner, "config.") && strings.HasSuffix(owner, ".json")
	invalid := func(err error) (credentialDoc, map[credentialID]credentialDoc, bool, error) {
		if automatic && named {
			return nil, nil, true, nil
		}
		return nil, nil, false, err
	}
	if named && (len(owner) <= 12 || ValidateProfileName(owner[7:len(owner)-5]) != nil) {
		return invalid(errors.New("invalid profile file name"))
	}
	doc, err := ownerDoc(path)
	if err != nil {
		if errors.Is(err, errInvalidCredentialFile) || errors.Is(err, errInvalidStorePolicy) {
			return invalid(err)
		}
		return nil, nil, false, err
	}
	if owner != "config.json" && doc["secret_store"] != nil {
		return invalid(errors.New("secret_store belongs in config.json only"))
	}
	slots, err := credentialSlots(doc)
	if err != nil {
		return invalid(err)
	}
	if named {
		for id, obj := range slots {
			raw, _ := obj[id.field].(string)
			if strings.HasPrefix(raw, "keychain:") {
				if _, ok := secretstore.Match(raw, owner, id.lane, id.field); !ok {
					return invalid(errors.New("invalid keychain reference"))
				}
			}
		}
	}
	return doc, slots, false, nil
}

const skippedProfileWarning = "celeste: skipped an invalid named profile during keychain migration. Check profile JSON before using it."

func (m credentialManager) migrateOwners(report io.Writer, automatic bool) (result error) {
	unlock, err := credentialLock()
	if err != nil {
		return err
	}
	defer unlock()
	batch := credentialBatch{store: m.store}
	defer batch.rollback(&result)
	dir, main, secrets, skills := Paths()
	if automatic {
		// Re-check the policy under the same lock as the writes.
		policy, err := ownerDoc(main)
		if err != nil {
			return err
		}
		if policy["secret_store"] != nil && policy["secret_store"] != "auto" {
			return errors.New("credential policy changed, reload before migrating")
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if err := m.migrateTypeSafe(dir, automatic, report); err != nil {
		return err
	}
	paths := []string{secrets, skills}
	for _, e := range entries {
		file := e.Name()
		if file == "config.json" || !strings.HasPrefix(file, "config.") || !strings.HasSuffix(file, ".json") {
			continue
		}
		paths = append(paths, filepath.Join(dir, file))
	}
	paths = append(paths, main)
	var override bool
	for _, path := range paths {
		owner := filepath.Base(path)
		doc, slots, skipped, err := migrationInput(path, automatic)
		if err != nil {
			return err
		}
		if skipped {
			fmt.Fprintln(report, skippedProfileWarning)
			continue
		}
		if path != main && len(doc) == 0 {
			continue
		}
		var changed []string
		if path == main {
			doc["secret_store"] = "auto"
			// A legacy secrets.json key always wins. Do not resurrect a stale key.
			if override {
				delete(doc, "api_key")
			}
		}
		for id, obj := range slots {
			raw, _ := obj[id.field].(string)
			if raw == "" {
				continue
			}
			if path == secrets && id.field == "api_key" {
				override = true
			}
			if strings.HasPrefix(raw, "keychain:") {
				if automatic {
					if _, ok := secretstore.Match(raw, owner, id.lane, id.field); !ok {
						return errors.New("invalid keychain reference")
					}
					continue
				}
				if _, err := m.resolve(owner, id, raw); err != nil {
					return err
				}
				continue
			}
			if readOnlyFile(path) {
				return errReadOnly
			}
			ref, err := batch.put(owner, id, raw)
			if err != nil {
				return err
			}
			obj[id.field] = ref
			changed = append(changed, id.field)
		}
		if len(changed) > 0 || path == main {
			if err := batch.commit(path, doc); err != nil {
				return err
			}
			for _, field := range changed {
				fmt.Fprintf(report, "Moved %s to OS keychain\n", field)
			}
		}
	}
	return nil
}

// persist handles a save of a merged config. Loading references is allowed in
// file mode, exporting them to disk is not. A concurrent rotation invalidates
// stale saves instead of restoring the old value.
func (m credentialManager) persist(path string, c *Config, b []byte, legacy func(string, []byte) error) (result error) {
	if err := prepareCredentials(); err != nil {
		return err
	}
	unlock, err := credentialLock()
	if err != nil {
		return err
	}
	defer unlock()
	batch := credentialBatch{store: m.store}
	defer batch.rollback(&result)
	_, main, secrets, skills := Paths()
	owner := filepath.Base(path)
	policy, err := ownerDoc(main)
	if err != nil {
		return err
	}
	mode, _ := policy["secret_store"].(string)
	old, err := ownerDoc(path)
	if err != nil {
		return err
	}
	prev, err := credentialSlots(old)
	if err != nil {
		return err
	}
	active := mode == "auto" || mode == "" && startupCredentials.auto
	protected := false
	for id, obj := range prev {
		v, _ := obj[id.field].(string)
		if strings.HasPrefix(v, "keychain:") {
			protected = true
		}
	}
	for _, s := range c.credentials {
		for _, rec := range s {
			if strings.HasPrefix(rec.raw, "keychain:") {
				protected = true
			}
		}
	}
	doc, err := credentialObject(b)
	if err != nil {
		return err
	}
	slots, err := credentialSlots(doc)
	if err != nil {
		return err
	}
	if active && mode == "" && hasPlainCredential(slots) && startupCredentials.missingService(os.Stderr, secretServiceAbsent) {
		active = false
	}
	if !active && !protected {
		// A cloned default config must not carry its global policy into
		// config.<name>.json, which cannot be loaded with that field.
		if path == main && mode == "file" || path != main && doc["secret_store"] != nil {
			if path == main {
				doc["secret_store"] = "file"
			} else {
				delete(doc, "secret_store")
			}
			b, err = json.MarshalIndent(doc, "", "  ")
			if err != nil {
				return err
			}
		}
		return legacy(path, b)
	}
	if path == main {
		if mode != "" {
			doc["secret_store"] = mode
		} else {
			delete(doc, "secret_store")
		}
	} else {
		delete(doc, "secret_store")
	}
	if path == secrets {
		// Save already rotated the default key when this file supplied no
		// override. An empty legacy value must not create a second account.
		oldKey, _ := old["api_key"].(string)
		if oldKey == "" && c.credentials[owner][credentialID{"", "api_key"}].raw == "" {
			return nil
		}
	}
	var retire []string
	for id, obj := range prev {
		raw, _ := obj[id.field].(string)
		snap := c.credentials[owner][id]
		if raw != snap.raw {
			return errors.New("credentials changed, reload before saving")
		}
		if _, ok := slots[id]; !ok && raw != "" {
			return errors.New("remove lane credentials before deleting a lane")
		}
	}
	for id, obj := range slots {
		value, _ := obj[id.field].(string)
		snap := c.credentials[owner][id]
		if _, supplied := obj[id.field]; !supplied && snap.raw != "" {
			obj[id.field] = snap.raw
			continue
		}
		// Preserve the raw owner when shared credentials override that field.
		if path != skills && path != secrets && id.lane == "" {
			shared := c.credentials["skills.json"][id]
			if id.field == "api_key" && path == main {
				shared = c.credentials["secrets.json"][id]
			}
			if shared.value != "" {
				value = snap.value
			}
		}
		if path == skills && snap.raw == "" && value != "" {
			for filename, records := range c.credentials {
				if filename != owner && records[id].value == value {
					value = ""
				}
			}
		}
		if value == snap.value && (value == "" || strings.HasPrefix(snap.raw, "keychain:") || !active) {
			if snap.raw != "" {
				obj[id.field] = snap.raw
			} else {
				delete(obj, id.field)
			}
			continue
		}
		if strings.HasPrefix(value, "keychain:") {
			return errors.New("a credential value cannot be a keychain reference")
		}
		if strings.HasPrefix(snap.raw, "keychain:") {
			if !active {
				return errors.New("keychain credential cannot be changed in file mode")
			}
			key, ok := secretstore.Match(snap.raw, owner, id.lane, id.field)
			if !ok {
				return errors.New("invalid keychain reference")
			}
			retire = append(retire, key)
		}
		if value == "" {
			delete(obj, id.field)
			continue
		}
		if !active {
			// Existing references remain protected in explicit file mode.
			// A different, unprotected field can still receive a new value,
			// but never a resolved value copied from a merged profile.
			if mode != "file" {
				return errors.New("enable keychain migration before changing credentials")
			}
			for _, records := range c.credentials {
				for _, rec := range records {
					if rec.value == value && strings.HasPrefix(rec.raw, "keychain:") {
						return errors.New("cannot export a protected credential in file mode")
					}
				}
			}
			obj[id.field] = value
			continue
		}
		ref, err := batch.put(owner, id, value)
		if err != nil {
			return err
		}
		obj[id.field] = ref
	}
	// Preserve unknown lane fields as well as top-level extensions.
	for id, obj := range slots {
		if id.field != "primary_api_key" {
			continue
		}
		for key, v := range prev[id] {
			if key != "primary" && key != "primary_base_url" && key != "reviewer" && key != "reviewer_base_url" && !slices.Contains(laneFields, key) {
				obj[key] = v
			}
		}
	}

	for key, value := range old {
		if _, ok := doc[key]; ok || slices.Contains(credentialFields, key) {
			continue
		}
		if !isConfigKey(key) {
			doc[key] = value
		}
	}
	if err := batch.commit(path, doc); err != nil {
		return err
	}
	for _, key := range retire {
		if err := m.store.Delete(key); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
			return errors.New("credential saved but the old OS keychain entry needs manual removal")
		}
	}
	return nil
}

func isConfigKey(k string) bool {
	t := reflect.TypeFor[Config]()
	for i := 0; i < t.NumField(); i++ {
		key, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if k == key {
			return true
		}
	}
	return false
}

// DeleteAPIKey removes only the active profile's provider key. Clear the
// dormant default first, so a crash cannot reactivate an older value.
func DeleteAPIKey(profile string) error { return systemCredentials().remove(profile) }
func (m credentialManager) remove(profile string) error {
	if err := ValidateProfileName(profile); err != nil {
		return err
	}
	unlock, err := credentialLock()
	if err != nil {
		return err
	}
	defer unlock()
	paths := []string{NamedConfigPath(profile)}
	if profile == "" {
		_, _, s, _ := Paths()
		paths = append(paths, s)
	}
	for _, path := range paths {
		doc, err := ownerDoc(path)
		if err != nil {
			return err
		}
		raw, _ := doc["api_key"].(string)
		if raw == "" {
			continue
		}
		var key string
		if strings.HasPrefix(raw, "keychain:") {
			var ok bool
			key, ok = secretstore.Match(raw, filepath.Base(path), "", "api_key")
			if !ok {
				return errors.New("invalid keychain reference for api_key")
			}
		}
		delete(doc, "api_key")
		if err := commitCredentialDoc(path, doc); err != nil {
			return err
		}
		if key != "" {
			if err := m.store.Delete(key); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
				doc["api_key"] = raw
				if err := commitCredentialDoc(path, doc); err != nil {
					return errors.New("removed reference but OS credential may remain, check the credential store")
				}
				return errors.New("could not delete the OS credential, unlock the store and retry")
			}
		}
	}
	return nil
}
