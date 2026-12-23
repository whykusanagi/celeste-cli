// Package personakey handles the local build key. It is never imported by
// the runtime configuration or migrated on an ordinary CLI startup.
package personakey

import (
	"bytes"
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
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/prompts/personacrypt"
)

const owner = "persona.key"
const field = "build_key"

var errRead = errors.New("cannot read a private, regular persona key file")
var errReference = errors.New("invalid, missing or inaccessible persona keychain entry")

func raw(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return "", errRead
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return "", errors.New("the persona key file can be read by group or others; run chmod 600 on it")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errRead
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || !os.SameFile(info, st) {
		return "", errRead
	}
	b, err := io.ReadAll(io.LimitReader(f, 1025))
	if err != nil || int64(len(b)) != info.Size() {
		return "", errRead
	}
	return strings.TrimSpace(string(b)), nil
}

// Read returns the resolved key for local release tooling only.
func Read(path string) ([]byte, error) {
	data, err := raw(path)
	if err != nil {
		return nil, err
	}
	return resolve(secretstore.Keyring{}, data)
}

func resolve(store secretstore.Store, data string) ([]byte, error) {
	if !strings.HasPrefix(data, "keychain:") {
		return personacrypt.ParseKey(data)
	}
	ref, id, ok := strings.Cut(data, "\n")
	account, valid := secretstore.Match(ref, owner, "", field)
	if !ok || !valid {
		return nil, errReference
	}
	value, err := store.Get(account)
	if err != nil {
		return nil, errReference
	}
	key, err := personacrypt.ParseKey(value)
	if err != nil || personacrypt.KeyID(key) != id {
		return nil, errReference
	}
	return key, nil
}

// Import replaces an explicitly selected private build key with a verified
// reference. Re-running it checks the same entry without creating a new one.
func Import(path, expectedID string) error { return migrate(secretstore.Keyring{}, path, expectedID) }

func migrate(store secretstore.Store, path, expectedID string) (result error) {
	if filepath.Base(path) != owner || !filelock.Supported {
		return errors.New("expected persona.key on a platform with file locking")
	}
	lock := path + ".lock"
	if fi, err := os.Lstat(lock); !os.IsNotExist(err) && (err != nil || !fi.Mode().IsRegular()) {
		return errRead
	}
	unlock, err := filelock.Lock(lock, 5*time.Second)
	if err != nil {
		return errors.New("could not lock persona.key")
	}
	defer unlock()
	previous, err := raw(path)
	if err != nil {
		return err
	}
	key, err := resolve(store, previous)
	if err != nil {
		return err
	}
	if personacrypt.KeyID(key) != expectedID {
		return errors.New("build key does not match the sealed persona")
	}
	if strings.HasPrefix(previous, "keychain:") {
		return nil
	}
	ref, account, err := secretstore.NewReference(owner, "", field)
	if err != nil {
		return err
	}
	defer func() {
		if result != nil {
			if err := store.Delete(account); err != nil && !errors.Is(err, secretstore.ErrNotFound) {
				result = errors.Join(result, errors.New("check OS store for an unpublished build key"))
			}
		}
	}()
	if store.Set(account, hex.EncodeToString(key)) != nil {
		return errors.New("could not save persona key in OS store")
	}
	marker := ref + "\n" + expectedID
	check, err := resolve(store, marker)
	if err != nil || !bytes.Equal(check, key) {
		return errReference
	}
	if now, err := raw(path); err != nil || now != previous {
		return errors.New("persona key changed during import")
	}
	if atomicfile.Replace(path, []byte(marker+"\n"), 0600) != nil {
		return errors.New("could not publish the persona key reference")
	}
	return nil
}
