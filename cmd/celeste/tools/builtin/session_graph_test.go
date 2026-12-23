package builtin

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

func TestSessionGraphRefresh(t *testing.T) {
	ws := t.TempDir()
	idx, err := codegraph.NewIndexer(ws, filepath.Join(t.TempDir(), "g.db"))
	require.NoError(t, err)
	defer idx.Close()
	write := func(name string) {
		require.NoError(t, os.WriteFile(filepath.Join(ws, "main.py"), []byte("def "+name+"():\n    return 1\n"), 0600))
	}
	write("older")
	require.NoError(t, idx.Update())
	write("target")
	reg := tools.NewRegistry()
	RegisterCodeGraphTools(reg, idx)
	cached, ok := reg.Get("code_search")
	require.True(t, ok)
	input := map[string]any{"query": "target", "mode": "keyword"}
	r, err := cached.Execute(t.Context(), input, nil)
	require.NoError(t, err)
	require.Contains(t, r.Content, "stale")
	require.Contains(t, r.Content, "No symbols")
	reg = tools.NewRegistry()
	RegisterLiveCodeGraphTools(reg, idx)
	live, ok := reg.Get("code_search")
	require.True(t, ok)
	input["workspace"] = "../other"
	r, err = live.Execute(t.Context(), input, nil)
	require.NoError(t, err)
	require.True(t, r.Error)
	require.Contains(t, r.Content, "fixed")
	delete(input, "workspace")
	r, err = live.Execute(t.Context(), input, nil)
	require.NoError(t, err)
	require.Contains(t, r.Content, "refreshed")
	require.Contains(t, r.Content, "main.py")
	require.Contains(t, r.Content, filepath.Base(ws))
	r, err = live.Execute(t.Context(), input, nil)
	require.NoError(t, err)
	require.Contains(t, r.Content, "current")
}

func TestSessionGraphDeferralSkipsEvenStaleRefresh(t *testing.T) {
	ws := t.TempDir()
	idx, err := codegraph.NewIndexer(ws, filepath.Join(t.TempDir(), "g.db"))
	require.NoError(t, err)
	defer idx.Close()
	p := filepath.Join(ws, "main.py")
	require.NoError(t, os.WriteFile(p, []byte("def before():\n    pass\n"), 0600))
	require.NoError(t, idx.Update())
	idx.DeferAutomatic(codegraph.ErrAutomaticLimit)
	require.NoError(t, os.WriteFile(p, []byte("def after():\n    pass\n"), 0600))
	reg := tools.NewRegistry()
	RegisterLiveCodeGraphTools(reg, idx)
	tool, ok := reg.Get("code_search")
	require.True(t, ok)
	r, err := tool.Execute(t.Context(), map[string]any{"query": "after", "mode": "keyword"}, nil)
	require.NoError(t, err)
	require.Contains(t, r.Content, "deferred")
	require.Contains(t, r.Content, "No symbols")
	require.Equal(t, codegraph.ErrAutomaticLimit, idx.IndexDeferral())
}
