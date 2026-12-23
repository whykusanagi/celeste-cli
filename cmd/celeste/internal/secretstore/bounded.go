package secretstore

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("OS credential store unavailable or locked")

// A generation is unique to one write. A timed out Set may still finish,
// but cannot replace the account an existing reference points at.
func NewReference(owner, lane, field string) (string, string, error) {
	var gen [16]byte
	if _, err := rand.Read(gen[:]); err != nil {
		return "", "", err
	}
	ref, err := Reference(scope(owner, lane)+hex.EncodeToString(gen[:]), field)
	if err != nil {
		return "", "", err
	}
	key, _ := ParseReference(ref)
	return ref, key, nil
}
func scope(owner, lane string) string {
	return "json/" + hex.EncodeToString(sum(owner+"\x00"+lane)) + "/"
}
func sum(s string) []byte { d := sha256.Sum256([]byte(s)); return d[:] }
func Match(ref, owner, lane, field string) (string, bool) {
	key, ok := ParseReference(ref)
	if !ok {
		return "", false
	}
	raw, f, _ := strings.Cut(strings.TrimPrefix(ref, referencePrefix), ":")
	b, _ := base64.RawURLEncoding.DecodeString(raw)
	generation, ok := strings.CutPrefix(string(b), scope(owner, lane))
	if !ok || f != field || len(generation) != 32 {
		return "", false
	}
	_, err := hex.DecodeString(generation)
	return key, err == nil && strings.ToLower(generation) == generation
}

// Keyring's native APIs do not support cancellation. Bound the caller's
// wait, and never include a native error or credential in diagnostics.
func bounded(op func() (string, error)) (string, error) {
	type result struct {
		v   string
		err error
	}
	ch := make(chan result, 1)
	go func() { v, err := op(); ch <- result{v, err} }()
	select {
	case r := <-ch:
		if r.err != nil && !errors.Is(r.err, ErrNotFound) {
			return "", ErrUnavailable
		}
		return r.v, r.err
	case <-time.After(15 * time.Second):
		return "", ErrUnavailable
	}
}
func (k Keyring) Get(account string) (string, error) {
	return bounded(func() (string, error) { return k.get(account) })
}
func (k Keyring) Set(account, value string) error {
	_, err := bounded(func() (string, error) { return "", k.set(account, value) })
	return err
}
func (k Keyring) Delete(account string) error {
	_, err := bounded(func() (string, error) { return "", k.deleteOne(account) })
	return err
}
