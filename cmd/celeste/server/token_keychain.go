package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/atomicfile"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/filelock"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/realroot"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

const tokenOwner = "server.token"
const tokenMarker = "server.token.keychain"

var errTokenStore = errors.New("cannot verify SSE token in the OS keychain; unlock the store or restore the matching entry")
var errTokenState = errors.New("cannot safely access SSE token metadata")
var errTokenPipe = errors.New("--token-stdout requires a pipe to a trusted local client")

// WriteServerToken transfers a previously provisioned token only on explicit
// request. Do not initialize the profile, create a new identity or echo to a
// terminal. The local OS user's keychain access authorizes retrieval.
func WriteServerToken(out *os.File) error {
	return pipeToken(out, secretstore.Keyring{})
}

func pipeToken(out *os.File, store secretstore.Store) error {
	info, err := out.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return errTokenPipe
	}
	token, err := serverToken(Config{TokenKeychain: true}, store, false)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(out, token+"\n"); err != nil {
		return errTokenPipe
	}
	return nil
}

type tokenOperation int

const (
	tokenDiscover tokenOperation = iota
	tokenStart
	tokenImport
)

func serverToken(cfg Config, store secretstore.Store, create bool) (string, error) {
	op := tokenDiscover
	if create {
		op = tokenStart
	}
	return accessServerToken(cfg, store, op)
}

// Provisioning, discovery and import share one validation path. Startup
// cannot request import, and discovery never writes to disk or the OS store.
func accessServerToken(cfg Config, store secretstore.Store, op tokenOperation) (value string, result error) {
	if op != tokenStart && (op != tokenDiscover && op != tokenImport || !cfg.TokenKeychain || cfg.TokenFile != "") {
		return "", errTokenState
	}
	create := op != tokenDiscover
	if cfg.TokenFile != "" {
		if cfg.TokenKeychain || !create {
			return "", errors.New("explicit TokenFile conflicts with keychain token mode")
		}
		return loadOrCreateToken(cfg.TokenFile)
	}
	path, err := defaultTokenPath()
	if err != nil {
		return "", errTokenState
	}
	// Existing valid files can be read on read-only volumes.
	if !cfg.TokenKeychain && create {
		if _, err := os.Lstat(path); err == nil {
			if _, err := os.Lstat(path + ".keychain"); os.IsNotExist(err) {
				data, err := os.ReadFile(path)
				if err != nil {
					return "", errTokenState
				}
				if value := strings.TrimSpace(string(data)); len(value) >= tokenLength*2 {
					return value, nil
				}
			}
		}
	}
	dir := filepath.Dir(path)
	if op == tokenStart {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", errTokenState
		}
	}
	if cfg.TokenKeychain && !filelock.Supported {
		return "", errTokenState
	}
	// File creation and first opt-in must not race one another. The read-only
	// client uses the atomically published reference and creates no lock file.
	if create {
		if info, err := os.Lstat(path + ".lock"); !os.IsNotExist(err) && (err != nil || !info.Mode().IsRegular()) {
			return "", errTokenState
		}
		unlock, err := filelock.Lock(path+".lock", 5*time.Second)
		if err != nil {
			return "", errTokenState
		}
		defer unlock()
	}
	_, markerErr := os.Lstat(path + ".keychain")
	if !cfg.TokenKeychain {
		if !create || !os.IsNotExist(markerErr) {
			return "", errors.New("SSE token keychain metadata present or inaccessible; use --sse --token-keychain")
		}
		return loadOrCreateToken(path)
	}
	home, err := filepath.EvalSymlinks(filepath.Dir(dir))
	if err != nil {
		return "", errTokenState
	}
	root, err := realroot.Open(filepath.Join(home, ".celeste"))
	if err != nil {
		return "", errTokenState
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0 {
		return "", errTokenState
	}
	source, err := tokenSource(root)
	if err != nil {
		return "", err
	}
	if op == tokenImport && source == "" {
		return "", errTokenSource
	}
	if !os.IsNotExist(markerErr) {
		if markerErr != nil {
			return "", errTokenState
		}
		token, err := readServerToken(root, store)
		if err != nil {
			return "", err
		}
		// An interrupted handover can leave both sources. Refuse drift or
		// a changed file, including during a native unlock prompt.
		now, err := tokenSource(root)
		if err != nil || now != source || source != "" && source != token {
			return "", errTokenMismatch
		}
		return token, nil
	}
	if !create {
		return "", errTokenState
	}
	if source != "" && op != tokenImport {
		return "", errors.New("existing server.token; use serve --token-import separately to retain this bearer")
	}
	ref, account, err := secretstore.NewReference(tokenOwner, "", "bearer")
	if err != nil {
		return "", errTokenStore
	}
	token := source
	if op == tokenStart {
		token, err = generateToken()
		if err != nil {
			return "", errTokenStore
		}
	}
	// Roll back this random generation only until its marker is published.
	defer func() {
		if result != nil {
			if err := store.Delete(account); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
				result = errors.Join(result, errors.New("unpublished SSE credential may need manual removal"))
			}
		}
	}()
	if store.Set(account, token) != nil {
		return "", errTokenStore
	}
	check, err := store.Get(account)
	if err != nil || check != token {
		return "", errTokenStore
	}
	// A failed or timed-out write can leave an unreferenced account. Never
	// publish it, retry that identity, or overwrite an intervening file.
	if now, err := tokenSource(root); err != nil || now != source {
		return "", errTokenMismatch
	}
	if _, err := root.Lstat(tokenMarker); !os.IsNotExist(err) {
		return "", errTokenState
	}
	if atomicfile.ReplaceIn(root, tokenMarker, []byte(ref+"\n"+bearerFingerprint(token)+"\n"), 0600) != nil {
		return "", errTokenState
	}
	return token, nil
}

// The stored fingerprint detects an externally replaced OS entry.
func bearerFingerprint(token string) string {
	d := sha256.Sum256([]byte(token))
	return hex.EncodeToString(d[:])
}

func readServerToken(root *os.Root, store secretstore.Store) (string, error) {
	info, err := root.Lstat(tokenMarker)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 512 || runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return "", errTokenState
	}
	f, err := root.Open(tokenMarker)
	if err != nil {
		return "", errTokenState
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return "", errTokenState
	}
	b, err := io.ReadAll(io.LimitReader(f, 513))
	if err != nil || len(b) > 512 {
		return "", errTokenState
	}
	ref, fingerprint, found := strings.Cut(strings.TrimSuffix(string(b), "\n"), "\n")
	if !found || len(fingerprint) != 64 {
		return "", errTokenState
	}
	account, ok := secretstore.Match(ref, tokenOwner, "", "bearer")
	if !ok {
		return "", errTokenState
	}
	token, err := store.Get(account)
	if err != nil || len(token) != tokenLength*2 {
		return "", errTokenStore
	}
	if _, err := hex.DecodeString(token); err != nil || fingerprint != bearerFingerprint(token) {
		return "", errTokenStore
	}
	return token, nil
}
