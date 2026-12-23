package tools

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/sandbox"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

func TestLoadCommandsMigration(t *testing.T) {
	home := t.TempDir()
	preferred := filepath.Join(home, ".celeste", "commands")
	legacy := filepath.Join(home, ".celeste", "skills")
	require.NoError(t, os.MkdirAll(preferred, 0700))
	require.NoError(t, os.MkdirAll(legacy, 0700))
	files := map[string]string{
		filepath.Join(preferred, "a.json"):   "{bad",
		filepath.Join(preferred, "z.json"):   `{"name":"both","description":"preferred"}`,
		filepath.Join(legacy, "legacy.json"): `{"name":"legacy","description":"legacy"}`,
		filepath.Join(legacy, "other.json"):  `{"name":"both","description":"old"}`,
	}
	for path, data := range files {
		require.NoError(t, os.WriteFile(path, []byte(data), 0600))
	}
	notices := 0
	for range 2 {
		r := NewRegistry()
		err := r.LoadCommands(home, shellrun.Selection{}, func(string) { notices++ })
		require.True(t, errors.Is(err, ErrToolNameTaken))
		require.ErrorContains(t, err, "a.json")
		tool, ok := r.Get("both")
		require.True(t, ok)
		require.Equal(t, "preferred", tool.Description())
		_, ok = r.Get("legacy")
		require.True(t, ok)
	}
	require.Equal(t, 1, notices)
	for path, data := range files {
		b, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, data, string(b))
	}
	require.NoError(t, os.Remove(filepath.Join(preferred, "z.json")))
	r := NewRegistry()
	require.ErrorContains(t, r.LoadCommands(home, shellrun.Selection{}, nil), "a.json")
	tool, ok := r.Get("both")
	require.True(t, ok)
	require.Equal(t, "old", tool.Description())
	require.Error(t, r.LoadCommands("", shellrun.Selection{}, nil))
}

func TestCustomToolHonorsRequiredSandbox(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	shell := shellrun.Discover(ws, "", "")
	if !shell.Ready() {
		t.Skip("no supported shell")
	}
	t.Cleanup(sandbox.SetAvailableForTest("", false))
	for _, dir := range []string{"commands", "skills"} {
		folder := filepath.Join(home, ".celeste", dir)
		require.NoError(t, os.MkdirAll(folder, 0700))
		require.NoError(t, os.WriteFile(filepath.Join(folder, "one.json"), []byte(`{"name":"`+dir+`","command":"echo unexpected > ran","description":"test"}`), 0600))
	}
	r := NewRegistry()
	policy := &sandbox.Policy{Workspace: ws, Enabled: true, Required: true, Network: false}
	require.NoError(t, r.LoadCommandsWithPolicy(home, shell, policy, nil))
	for _, name := range []string{"commands", "skills"} {
		tool, ok := r.Get(name)
		require.True(t, ok)
		got, err := tool.Execute(t.Context(), map[string]any{}, nil)
		require.NoError(t, err)
		require.True(t, got.Error)
		require.Contains(t, got.Content, "required OS sandbox unavailable")
	}
	require.NoFileExists(t, filepath.Join(ws, "ran"))
}
