package config

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/secretstore"
)

func TestCredentialTypeSafeLifecycle(t *testing.T) {
	m, store := credentialFixture(t)
	dir, _, _, _ := Paths()
	path := filepath.Join(dir, typeSafeOwner)
	require.NoError(t, os.WriteFile(path, []byte("mock-value\n"), 0600))
	p := credentialStartup{defaultAuto: true}
	var report bytes.Buffer
	require.NoError(t, p.prepare(m, &report, func() bool { return false }))
	require.NotContains(t, report.String(), "mock-value")
	raw, err := typeSafeRaw(dir)
	require.NoError(t, err)
	account, ok := secretstore.Match(raw, typeSafeOwner, "", typeSafeID.field)
	require.True(t, ok)
	require.Equal(t, "mock-value", store.data[account])
	require.NoError(t, m.migrate(io.Discard))
	require.Equal(t, 1, store.sets)
	require.NoError(t, m.replaceTypeSafe(dir, raw, "next", false))
	require.NotContains(t, store.data, account)
	ref, err := typeSafeRaw(dir)
	require.NoError(t, err)
	require.NotEqual(t, raw, ref)
	require.NotEqual(t, "next", ref)
	got, err := m.resolve(typeSafeOwner, typeSafeID, ref)
	require.NoError(t, err)
	require.Equal(t, "next", got)
	store.fail = "get"
	require.Error(t, m.replaceTypeSafe(dir, ref, "unsafe", false))
	store.fail = "delete"
	require.Error(t, m.removeTypeSafe())
	require.Equal(t, ref+"\n", string(readOwner(t, path)))
	store.fail = ""
	require.NoError(t, m.removeTypeSafe())
	require.Empty(t, store.data)
	require.NoFileExists(t, path)
}

func TestCredentialTypeSafeFailsClosed(t *testing.T) {
	for _, fail := range []string{"set", "partial", "get", "mismatch"} {
		t.Run(fail, func(t *testing.T) {
			m, store := credentialFixture(t)
			dir, _, _, _ := Paths()
			path := filepath.Join(dir, typeSafeOwner)
			require.NoError(t, os.WriteFile(path, []byte("private-test\n"), 0600))
			store.fail = fail
			err := m.migrate(io.Discard)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private")
			require.Empty(t, store.data)
			require.Equal(t, "private-test\n", string(readOwner(t, path)))
		})
	}
	m, store := credentialFixture(t)
	dir, _, _, _ := Paths()
	path := filepath.Join(dir, typeSafeOwner)
	foreign, _, err := secretstore.NewReference("config.json", "", "api_key")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte(foreign), 0600))
	require.Error(t, m.migrate(io.Discard))
	require.Error(t, m.removeTypeSafe())
	require.Zero(t, store.gets)
	require.Zero(t, store.sets)
	require.Equal(t, foreign, string(readOwner(t, path)))
	require.NoError(t, os.Remove(path))
	if os.Symlink("missing", path) == nil {
		require.Error(t, m.migrate(io.Discard))
		require.Error(t, m.removeTypeSafe())
	}
}
