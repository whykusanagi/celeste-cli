package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
)

func indexTestWorkspace(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	ws := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(ws, "a.py"), []byte("def caller():\n    helper()\n\ndef helper():\n    pass\n"), 0o644))
	return ws
}

// `celeste index rebuild` builds a fresh index and exits 0; `reset`
// deletes it.
func TestIndexRebuildAndReset(t *testing.T) {
	ws := indexTestWorkspace(t)
	var out, errOut bytes.Buffer
	require.Equal(t, 0, runIndexRebuild(ws, &out, &errOut), errOut.String())
	assert.Contains(t, out.String(), "Completed in")
	_, err := os.Stat(codegraph.IndexPath(ws))
	require.NoError(t, err, "rebuild writes the index")

	out.Reset()
	errOut.Reset()
	require.Equal(t, 0, runIndexReset(ws, &out, &errOut), errOut.String())
	assert.Contains(t, out.String(), "Index deleted")
	_, err = os.Stat(codegraph.IndexPath(ws))
	assert.True(t, os.IsNotExist(err))
}

func TestIndexStatusJSON(t *testing.T) {
	ws := indexTestWorkspace(t)
	idx, err := codegraph.NewIndexer(ws, filepath.Join(t.TempDir(), "g.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = idx.Close() })
	var out bytes.Buffer
	require.NoError(t, writeIndexStatus(&out, idx))
	assert.Contains(t, out.String(), `"state":"missing"`)
	out.Reset()
	require.NoError(t, idx.Update())
	require.NoError(t, writeIndexStatus(&out, idx))
	assert.Contains(t, out.String(), `"state":"built"`)
	assert.Contains(t, out.String(), `"go_typed":`)
	assert.Contains(t, out.String(), `"state":"current"`)
	require.NoError(t, os.WriteFile(filepath.Join(ws, "new.py"), []byte("def added(): pass\n"), 0600))
	out.Reset()
	require.NoError(t, writeIndexStatus(&out, idx))
	assert.Contains(t, out.String(), `"state":"stale"`)
	assert.Contains(t, out.String(), `"added":1`)
	assert.NotContains(t, out.String(), "\x1b")
}
