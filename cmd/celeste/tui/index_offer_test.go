package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
)

func TestIndexOfferIsOptional(t *testing.T) {
	idx := smallIndexer(t)
	app := newAuditApp(t, nil, 80, 24)
	require.NotContains(t, auditView(app.WithCodeGraphIndexer(idx)), "Index this project?")
	idx.DeferAutomatic(codegraph.ErrAutomaticLimit)
	m := app.WithCodeGraphIndexer(idx)
	for _, size := range [][2]int{{40, 15}, {62, 18}, {80, 24}, {120, 40}} {
		m, _ = step(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		v := auditView(m)
		assertFrameFits(t, v, size[0], size[1])
		for _, want := range []string{"8,192", "Ctrl+G", "Esc", "/index update", "Index this project?"} {
			require.Contains(t, v, want)
		}
	}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Nil(t, m.indexJob)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlG, Paste: true})
	require.Nil(t, m.indexJob)
	m, _ = step(t, m, key('y'))
	require.Nil(t, m.indexJob)
	require.Equal(t, "y", m.input.Value())
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	require.Nil(t, m.indexJob)
	require.Equal(t, "y", m.input.Value())
	m.input = m.input.SetValue("")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.False(t, m.offerIndex)
	require.Nil(t, m.indexJob)
	require.Contains(t, auditView(m), "/index update")
	m, cmd := step(t, m, SendMessageMsg{Content: "/index"})
	require.Nil(t, cmd)
	require.Contains(t, auditView(m), "Index deferred")
	require.Equal(t, codegraph.ErrAutomaticLimit, idx.IndexDeferral())
	m, cmd = step(t, m, SendMessageMsg{Content: "/index update"})
	require.NotNil(t, cmd)
	require.NotNil(t, m.indexJob)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Nil(t, m.indexJob)
	require.Contains(t, auditView(m), "/index update")
	require.NotEmpty(t, idx.IndexDeferral())
}

func TestIndexOfferOptIn(t *testing.T) {
	idx := smallIndexer(t)
	idx.DeferAutomatic(codegraph.IndexTimedOut)
	m := newAuditApp(t, nil, 80, 24).WithCodeGraphIndexer(idx)
	require.Contains(t, auditView(m), "timed out")
	m, cmd := step(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	require.NotNil(t, m.indexJob)
	require.False(t, m.offerIndex)
	require.Contains(t, auditView(m), "Esc cancel")
	require.NotNil(t, cmd)
	batch, ok := cmd().(tea.BatchMsg)
	require.True(t, ok)
	for _, c := range batch {
		if done, ok := c().(indexDone); ok {
			m, _ = step(t, m, done)
		}
	}
	require.Nil(t, m.indexJob)
	require.Empty(t, idx.IndexDeferral())
	require.Contains(t, auditView(m), "Index updated")
}

func TestPendingGraphCommands(t *testing.T) {
	home, ws := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(ws, "big.py")
	require.NoError(t, os.WriteFile(path, nil, 0600))
	require.NoError(t, os.Truncate(path, 9<<20))
	// newAuditApp changes HOME. Approval must use the original project cache.
	db := codegraph.IndexPath(ws)
	idx, err := codegraph.NewSessionIndexer(t.Context(), ws)
	require.NoError(t, err)
	defer idx.Close()
	require.True(t, idx.Pending())
	m := newAuditApp(t, nil, 80, 24).WithCodeGraphIndexer(idx)
	for _, command := range []string{"/index", "/graph", "/index snapshot", "/index diff", "/index tree", "/index impact"} {
		next, cmd := step(t, m, SendMessageMsg{Content: command})
		require.Nil(t, cmd, command)
		require.Contains(t, auditView(next), "Index deferred", command)
		require.NoDirExists(t, filepath.Dir(db))
	}
	require.NoError(t, os.Truncate(path, 0))
	m, cmd := step(t, m, tea.KeyMsg{Type: tea.KeyCtrlG})
	require.NotNil(t, cmd)
	for _, c := range cmd().(tea.BatchMsg) {
		if done, ok := c().(indexDone); ok {
			m, _ = step(t, m, done)
		}
	}
	require.False(t, idx.Pending())
	require.FileExists(t, db)
	require.NoFileExists(t, codegraph.IndexPath(ws))
	require.Contains(t, auditView(m), "Index updated")
}
