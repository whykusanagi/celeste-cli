package codegraph

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCheckFreshness(t *testing.T) {
	ws := t.TempDir()
	write := func(p, text string) { require.NoError(t, os.WriteFile(filepath.Join(ws, p), []byte(text), 0600)) }
	write("same.py", "def old():\n    pass\n")
	write("drop.py", "def drop():\n    pass\n")
	idx, err := NewIndexer(ws, filepath.Join(t.TempDir(), "graph.db"))
	require.NoError(t, err)
	defer idx.Close()
	require.NoError(t, idx.Update())
	initial, err := idx.CheckFreshness(t.Context())
	require.NoError(t, err)
	require.False(t, initial.Stale(), initial)
	require.Equal(t, false, idx.SourceStatus(t.Context())["needs_update"])
	info, err := os.Stat(filepath.Join(ws, "same.py"))
	require.NoError(t, err)
	write("same.py", "def new():\n    pass\n")
	require.NoError(t, os.Chtimes(filepath.Join(ws, "same.py"), info.ModTime(), info.ModTime()))
	require.NoError(t, os.Remove(filepath.Join(ws, "drop.py")))
	write("add.py", "def extra():\n    pass\n")
	write(".gitignore", "ignore.py\n")
	write("ignore.py", "def ignored(): pass\n")
	for range 2 {
		f, err := idx.CheckFreshness(t.Context())
		require.NoError(t, err)
		require.Equal(t, Freshness{Added: 1, Changed: 1, Removed: 1}, f)
	}
	ctx, cancel := context.WithCancel(t.Context())
	require.Equal(t, true, idx.SourceStatus(ctx)["needs_update"])
	cancel()
	_, err = idx.CheckFreshness(ctx)
	require.ErrorIs(t, err, context.Canceled)
	require.NoError(t, idx.Update())
	f, err := idx.CheckFreshness(t.Context())
	require.NoError(t, err)
	require.False(t, f.Stale())
}
