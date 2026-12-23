package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
)

func TestGraphStaleUntilRefresh(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "playground")
	require.NoError(t, os.Mkdir(ws, 0700))
	file := filepath.Join(ws, "shapes.py")
	require.NoError(t, os.WriteFile(file, []byte("def area():\n    return 1\n"), 0600))
	idx, err := codegraph.NewIndexer(ws, filepath.Join(t.TempDir(), "graph.db"))
	require.NoError(t, err)
	defer idx.Close()
	require.NoError(t, idx.Update())
	m := newAuditApp(t, nil, 80, 24).WithCodeGraphIndexer(idx)
	m.input = m.input.SetValue("preserve")
	m, first := step(t, m, SendMessageMsg{Content: "/index"})
	require.NotNil(t, first)
	require.NoError(t, os.WriteFile(file, []byte("def area():\n    return 2\n"), 0600))
	m, second := step(t, m, SendMessageMsg{Content: "/index"})
	m, _ = step(t, m, first())
	require.NotContains(t, auditView(m), "Stale")
	m, _ = step(t, m, second())
	require.Contains(t, auditView(m), "1 changed")
	press := func(msg tea.Msg) {
		var cmd tea.Cmd
		m, cmd = step(t, m, msg)
		for cmd != nil {
			m, cmd = step(t, m, cmd())
		}
	}
	press(SendMessageMsg{Content: "/graph"})
	require.Contains(t, auditView(m), "playground")
	require.Contains(t, auditView(m), "Stale · /index update")
	assertFrameFits(t, auditView(m), 80, 24)
	require.NoError(t, idx.Update())
	press(key('r'))
	require.NotContains(t, auditView(m), "Stale")
	press(key('q'))
	require.Equal(t, "preserve", m.input.Value())
}

func TestRenderedHeadingUsesThemeWithoutHashes(t *testing.T) {
	for _, s := range []string{"# A", "### Image path through the application", "###### Notes"} {
		v := stripANSI(renderMarkdown(s, 80))
		require.NotContains(t, v, "#")
		require.Contains(t, v, s[len(s)-1:])
	}
	require.Contains(t, stripANSI(renderMarkdown("~~~text\n### literal\n~~~", 80)), "### literal")
	require.False(t, looksLikeMarkdown("Use ## inside a sentence"))
}
