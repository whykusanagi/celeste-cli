package server

import (
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/filelock"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

type fakeBearerStore struct {
	mu                  sync.Mutex
	key, token, failure string
	gets, sets          int
}

func (s *fakeBearerStore) Get(k string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gets++
	if s.failure == "locked" {
		return "", errors.New("sensitive backend diagnostic")
	}
	if s.failure == "readback" {
		return strings.Repeat("X", 64), nil
	}
	if k != s.key || s.token == "" {
		return "", secretstore.ErrNotFound
	}
	return s.token, nil
}

func (s *fakeBearerStore) Set(k, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sets++
	if s.failure == "write" {
		return errors.New("sensitive backend diagnostic")
	}
	s.key, s.token = k, v
	return nil
}

func (s *fakeBearerStore) Delete(k string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if k != s.key {
		return secretstore.ErrNotFound
	}
	s.key, s.token = "", ""
	return nil
}

func bearerFixture(t *testing.T) (*fakeBearerStore, string) {
	t.Helper()
	if !filelock.Supported {
		t.Skip("OS locks required")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path, err := defaultTokenPath()
	require.NoError(t, err)
	return &fakeBearerStore{}, path
}

func TestBearerKeychainRoundTrip(t *testing.T) {
	store, path := bearerFixture(t)
	cfg := Config{TokenKeychain: true}
	_, err := serverToken(cfg, store, false)
	require.Error(t, err)
	require.NoDirExists(t, filepath.Dir(path))
	token, err := serverToken(cfg, store, true)
	require.NoError(t, err)
	require.Len(t, token, 64)
	require.NoFileExists(t, path)
	b, err := os.ReadFile(path + ".keychain")
	require.NoError(t, err)
	require.NotContains(t, string(b), token)
	key, ok := secretstore.Match(strings.Split(string(b), "\n")[0], tokenOwner, "", "bearer")
	require.True(t, ok)
	require.Equal(t, store.key, key)
	again, err := serverToken(cfg, store, true)
	require.NoError(t, err)
	require.Equal(t, token, again)
	_, err = serverToken(Config{}, store, true)
	require.Error(t, err)
	require.NoFileExists(t, path)
	out, err := os.CreateTemp(t.TempDir(), "output")
	require.NoError(t, err)
	before := store.gets
	require.ErrorIs(t, pipeToken(out, store), errTokenPipe)
	require.NoError(t, out.Close())
	require.Equal(t, before, store.gets)
	r, w, err := os.Pipe()
	require.NoError(t, err)
	defer r.Close()
	require.NoError(t, pipeToken(w, store))
	require.NoError(t, w.Close())
	b, err = io.ReadAll(r)
	require.NoError(t, err)
	req := httptest.NewRequest("GET", "/sse", nil)
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(b)))
	require.True(t, validateBearerToken(req, token))
	store.failure = "locked"
	_, err = serverToken(cfg, store, true)
	require.ErrorIs(t, err, errTokenStore)
	store.failure = ""
	store.token = strings.Repeat("a", 64)
	_, err = serverToken(cfg, store, true)
	require.ErrorIs(t, err, errTokenStore)
	store.token = ""
	_, err = serverToken(cfg, store, true)
	require.ErrorIs(t, err, errTokenStore)
	require.Equal(t, 1, store.sets)
	require.NoFileExists(t, path)
}

func TestBearerKeychainCompatibility(t *testing.T) {
	store, path := bearerFixture(t)
	legacy, err := serverToken(Config{}, store, true)
	require.NoError(t, err)
	_, err = serverToken(Config{TokenKeychain: true}, store, true)
	require.Error(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, legacy+"\n", string(data))
	require.NoFileExists(t, path+".keychain")
	custom := Config{TokenFile: filepath.Join(t.TempDir(), "custom")}
	original, err := serverToken(custom, store, true)
	require.NoError(t, err)
	again, err := serverToken(custom, store, true)
	require.NoError(t, err)
	require.Equal(t, original, again)
	custom.TokenKeychain = true
	_, err = serverToken(custom, store, true)
	require.Error(t, err)
	require.Zero(t, store.gets+store.sets)
}

func TestBearerKeychainFailures(t *testing.T) {
	for _, fault := range []string{"locked", "write", "readback"} {
		t.Run(fault, func(t *testing.T) {
			store, path := bearerFixture(t)
			store.failure = fault
			_, err := serverToken(Config{TokenKeychain: true}, store, true)
			require.ErrorIs(t, err, errTokenStore)
			require.Empty(t, store.token)
			require.NotContains(t, err.Error(), "sensitive")
			require.NoFileExists(t, path)
			require.NoFileExists(t, path+".keychain")
		})
	}
}

func TestBearerKeychainScope(t *testing.T) {
	store, path := bearerFixture(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	marker := path + ".keychain"
	for _, owner := range []string{"config.json", "typesafe.key"} {
		ref, _, err := secretstore.NewReference(owner, "", "bearer")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(marker, []byte(ref+"\n"+strings.Repeat("0", 64)+"\n"), 0600))
		_, err = serverToken(Config{TokenKeychain: true}, store, true)
		require.ErrorIs(t, err, errTokenState)
	}
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Remove(marker))
		require.NoError(t, os.Symlink(filepath.Join(t.TempDir(), "missing"), marker))
		_, err := serverToken(Config{TokenKeychain: true}, store, true)
		require.ErrorIs(t, err, errTokenState)
	}
	require.Zero(t, store.gets+store.sets)
}

func TestBearerKeychainConcurrentStarts(t *testing.T) {
	store, path := bearerFixture(t)
	type result struct {
		token string
		err   error
	}
	results := make(chan result, 4)
	for range cap(results) {
		go func() {
			token, err := serverToken(Config{TokenKeychain: true}, store, true)
			results <- result{token, err}
		}()
	}
	first := <-results
	require.NoError(t, first.err)
	for i := 1; i < cap(results); i++ {
		next := <-results
		require.NoError(t, next.err)
		require.Equal(t, first.token, next.token)
	}
	require.Equal(t, 1, store.sets)
	require.NoFileExists(t, path)
}
