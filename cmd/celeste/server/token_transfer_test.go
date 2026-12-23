package server

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTokenImportHandover(t *testing.T) {
	store, path := bearerFixture(t)
	legacy, err := serverToken(Config{}, store, true)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, importServerToken(store))
	marker, err := os.ReadFile(path + ".keychain")
	require.NoError(t, err)
	require.NotContains(t, string(marker), legacy)
	require.NoError(t, importServerToken(store))
	require.Equal(t, 1, store.sets)
	after, err := os.Stat(path)
	require.NoError(t, err)
	require.True(t, os.SameFile(info, after))
	client, err := loadOrCreateToken(path)
	require.NoError(t, err)
	cfg := Config{TokenKeychain: true}
	active, err := serverToken(cfg, store, true)
	require.NoError(t, err)
	req := httptest.NewRequest("GET", "/sse", nil)
	req.Header.Set("Authorization", "Bearer "+client)
	require.True(t, validateBearerToken(req, active))
	_, err = serverToken(Config{}, store, true)
	require.Error(t, err)
	store.failure = "locked"
	require.ErrorIs(t, importServerToken(store), errTokenStore)
	store.failure = ""
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("a", 64)), 0600))
	require.ErrorIs(t, importServerToken(store), errTokenMismatch)
	_, err = serverToken(cfg, store, false)
	require.ErrorIs(t, err, errTokenMismatch)
	require.Equal(t, 1, store.sets)
	require.NoError(t, os.WriteFile(path, []byte(legacy+"\n"), 0600))
	require.NoError(t, importServerToken(store))
	// Only the operator removes file discovery after client cutover.
	require.NoError(t, os.Remove(path))
	discovered, err := serverToken(cfg, store, false)
	require.NoError(t, err)
	require.Equal(t, legacy, discovered)
	restarted, err := serverToken(cfg, store, true)
	require.NoError(t, err)
	require.Equal(t, legacy, restarted)
	require.NoFileExists(t, path)
	require.Equal(t, 1, store.sets)
}

func TestTokenImportRecovery(t *testing.T) {
	for _, fault := range []string{"locked", "write", "readback"} {
		t.Run(fault, func(t *testing.T) {
			store, path := bearerFixture(t)
			legacy, err := serverToken(Config{}, store, true)
			require.NoError(t, err)
			store.failure = fault
			err = importServerToken(store)
			require.ErrorIs(t, err, errTokenStore)
			require.NotContains(t, err.Error(), legacy)
			require.Empty(t, store.token)
			require.NoFileExists(t, path+".keychain")
			again, err := serverToken(Config{}, store, true)
			require.NoError(t, err)
			require.Equal(t, legacy, again)
			store.failure = ""
			require.NoError(t, importServerToken(store))
			require.Equal(t, legacy, store.token)
		})
	}
}

func TestTokenImportRejectsUnsafeFiles(t *testing.T) {
	store, path := bearerFixture(t)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.ErrorIs(t, importServerToken(store), errTokenSource)
	for _, bad := range []string{"", "too short", strings.Repeat("x", 64), strings.Repeat("f", 512)} {
		require.NoError(t, os.WriteFile(path, []byte(bad), 0600))
		require.ErrorIs(t, importServerToken(store), errTokenSource)
	}
	require.NoError(t, os.WriteFile(path, []byte(strings.Repeat("b", 64)), 0600))
	if runtime.GOOS != "windows" {
		require.NoError(t, os.Chmod(path, 0644))
		require.ErrorIs(t, importServerToken(store), errTokenSource)
		require.NoError(t, os.Chmod(path, 0600))
		require.NoError(t, os.Link(path, path+".other"))
		require.ErrorIs(t, importServerToken(store), errTokenSource)
		require.NoError(t, os.Remove(path))
		require.NoError(t, os.Symlink(path+".other", path))
		require.ErrorIs(t, importServerToken(store), errTokenSource)
	}
	require.Zero(t, store.gets+store.sets)
	require.NoFileExists(t, path+".keychain")
}

type changingTokenSource struct {
	*fakeBearerStore
	mutate func()
}

func (s changingTokenSource) Get(key string) (string, error) {
	s.mutate()
	return s.fakeBearerStore.Get(key)
}

func TestTokenImportConcurrentChange(t *testing.T) {
	store, path := bearerFixture(t)
	_, err := serverToken(Config{}, store, true)
	require.NoError(t, err)
	newer := strings.Repeat("d", 64)
	changed := changingTokenSource{store, func() {
		require.NoError(t, os.WriteFile(path, []byte(newer), 0600))
	}}
	require.ErrorIs(t, importServerToken(changed), errTokenMismatch)
	require.Empty(t, store.token)
	require.NoFileExists(t, path+".keychain")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, newer, string(after))
}
