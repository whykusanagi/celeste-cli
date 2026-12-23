package codegraph

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func preflightProject(t *testing.T) (string, string) {
	t.Helper()
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return ws, IndexPath(ws)
}

func TestPreflightEntryBudget(t *testing.T) {
	ws, _ := preflightProject(t)
	for i := 0; i < 129; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(ws, fmt.Sprintf("%d.txt", i)), nil, 0600))
	}
	root, err := os.OpenRoot(ws)
	require.NoError(t, err)
	defer root.Close()
	files, err := scanAutomatic(t.Context(), root, 1, 129, true)
	require.NoError(t, err)
	require.Empty(t, files)
	_, err = scanAutomatic(t.Context(), root, 1, 128, true)
	require.ErrorIs(t, err, ErrAutomaticEntries)
	ctx, stop := context.WithCancel(t.Context())
	stop()
	_, err = scanAutomatic(ctx, root, 1, 129, true)
	require.ErrorIs(t, err, context.Canceled)
}

func TestPreflightScope(t *testing.T) {
	ws, db := preflightProject(t)
	path := filepath.Join(ws, "input.py")
	require.NoError(t, os.WriteFile(path, nil, 0600))
	require.NoError(t, os.Truncate(path, 9<<20))
	require.ErrorIs(t, checkScope(t.Context(), resolveWorkspace(ws), db), ErrAutomaticCost)
	require.False(t, expensiveFirstBuild(4000, 8<<20))
	require.True(t, expensiveFirstBuild(4001, 8<<20))
	// A cache is never opened by the size check, even when present.
	require.NoError(t, os.MkdirAll(filepath.Dir(db), 0700))
	require.NoError(t, os.WriteFile(db, []byte("sentinel"), 0600))
	require.NoError(t, checkScope(t.Context(), resolveWorkspace(ws), db))
	require.NoError(t, os.Truncate(path, maxAutomaticBytes+1))
	idx, err := NewSessionIndexer(t.Context(), ws)
	require.NoError(t, err)
	require.True(t, idx.Pending())
	require.Equal(t, ErrAutomaticSize, idx.IndexDeferral())
	require.NoError(t, idx.Close())
	require.ErrorIs(t, idx.Update(), os.ErrClosed)
	content, err := os.ReadFile(db)
	require.NoError(t, err)
	require.Equal(t, "sentinel", string(content))
}

func TestPreflightUncertainScope(t *testing.T) {
	ws, db := preflightProject(t)
	ignore := filepath.Join(ws, ".gitignore")
	require.NoError(t, os.WriteFile(ignore, nil, 0600))
	require.NoError(t, os.Truncate(ignore, maxIgnoreBytes+1))
	require.ErrorIs(t, checkScope(t.Context(), resolveWorkspace(ws), db), ErrAutomaticUnknown)
	require.NoError(t, os.Remove(ignore))
	require.NoError(t, os.MkdirAll(filepath.Join(ws, strings.Repeat("x"+string(filepath.Separator), maxAutomaticDepth+1)), 0700))
	require.ErrorIs(t, checkScope(t.Context(), resolveWorkspace(ws), db), ErrAutomaticDepth)
	require.NoDirExists(t, filepath.Dir(db))
}

func TestPreflightRejectReplacedWorkspace(t *testing.T) {
	parent, _ := preflightProject(t)
	ws := filepath.Join(parent, "project")
	require.NoError(t, os.Mkdir(ws, 0700))
	require.NoError(t, os.Mkdir(filepath.Join(ws, ".gitignore"), 0700))
	idx, err := NewSessionIndexer(t.Context(), ws)
	require.NoError(t, err)
	defer idx.Close()
	require.True(t, idx.Pending())
	require.NoError(t, os.Rename(ws, filepath.Join(parent, "moved")))
	require.NoError(t, os.Mkdir(ws, 0700))
	require.ErrorContains(t, idx.Build(), "changed")
	require.True(t, idx.Pending())
	_, err = os.Stat(IndexPath(ws))
	require.True(t, errors.Is(err, os.ErrNotExist))
}

func TestPreflightTimeoutDoesNotOpenGraph(t *testing.T) {
	ws, db := preflightProject(t)
	idx, err := newSessionIndexer(t.Context(), ws, 0)
	require.NoError(t, err)
	defer idx.Close()
	require.True(t, idx.Pending())
	require.Equal(t, ErrAutomaticSlow, idx.IndexDeferral())
	require.ErrorIs(t, idx.UpdateAutomatic(t.Context()), ErrAutomaticSlow)
	require.NoDirExists(t, filepath.Dir(db))
}
