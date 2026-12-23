package tui

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"
)

func TestManagedInspector(t *testing.T) {
	m := newAuditApp(t, nil, 90, 18)
	id := "review-" + strings.Repeat("a", 32)
	reads := 0
	m = m.WithRunStatus(func(_ context.Context, ws, run string, out io.Writer) int {
		require.Equal(t, m.workDir, ws)
		require.Equal(t, id, run)
		reads++
		fmt.Fprintf(out, `{"schema_version":1,"run_id":%q,"access":"edit","attempt":2,"turns":4,"outcome":"blocked","reason":"stale","next_action":"reverify","answer":"do not display","checks":[{"id":"green","required":false,"verdict":"passed","exit":0,"tests":0},{"id":"login\u001b[2J\n\u202e","required":true,"verdict":"stale","exit":1,"tests":null,"evidence":"evidence-123\u0007"}]}`, run)
		return 0
	})
	m.input = m.input.SetValue("keep draft")
	before := m.chat.GetMessages()
	step := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(AppModel)
		return cmd
	}
	cmd := step(SendMessageMsg{Content: "/run " + id})
	require.NotNil(t, cmd)
	require.Zero(t, reads)
	step(cmd())
	require.True(t, m.showInspector())
	screen := auditView(m)
	require.Contains(t, screen, "reverify")
	require.NotContains(t, screen, "do not display")
	require.NotContains(t, m.View(), "\x1b[2J")
	require.NotContains(t, screen, "\u202e")
	require.Less(t, strings.Index(screen, "login"), strings.Index(screen, "green"))
	step(tea.KeyMsg{Type: tea.KeyEnter})
	require.Contains(t, auditView(m), "count unknown")
	require.Contains(t, auditView(m), "evidence-123")
	require.NotContains(t, m.View(), "\a")
	step(tea.KeyMsg{Type: tea.KeyDown})
	require.Contains(t, auditView(m), "0 ran")
	step(tea.KeyMsg{Type: tea.KeyEsc})
	require.True(t, m.showInspector())
	step(tea.WindowSizeMsg{Width: 26, Height: 5})
	require.LessOrEqual(t, lipgloss.Width(m.View()), 26)
	require.LessOrEqual(t, lipgloss.Height(m.View()), 5)
	step(tea.KeyMsg{Type: tea.KeyF2})
	require.False(t, m.showInspector())
	require.Equal(t, "keep draft", m.input.Value())
	cmd = step(tea.KeyMsg{Type: tea.KeyF2})
	require.NotNil(t, cmd)
	late := cmd()
	step(tea.KeyMsg{Type: tea.KeyF3})
	step(late)
	require.False(t, m.showInspector())
	require.Empty(t, m.inspector.data.ID)
	require.Equal(t, 2, reads)
	require.Equal(t, before, m.chat.GetMessages())
}
func TestManagedInspectorNoID(t *testing.T) {
	m := newAuditApp(t, nil, 80, 16)
	model, _ := m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = model.(AppModel)
	require.Contains(t, auditView(m), "/run <managed run ID>")
	model, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = auditSend(t, model.(AppModel), "/run ../bad")
	require.Contains(t, auditView(m), "Use /run")
	require.Empty(t, m.chat.GetMessages())
}

func TestDiagnosticStaysInInspector(t *testing.T) {
	m := newAuditApp(t, nil, 80, 24).WithDiagnostic(func(ws, id, key string) (string, error) {
		return "private output\x1b[2J", nil
	})
	m.inspector.open = true
	m.inspector.detail = true
	m.inspector.data.Checks = []runCheck{{ID: "test", Evidence: "key"}}
	m, cmd := step(t, m, key('d'))
	require.NotNil(t, cmd)
	m, _ = step(t, m, cmd())
	require.Contains(t, auditView(m), "private output")
	require.NotContains(t, m.View(), "\x1b[2J")
	require.NotContains(t, chatText(m), "private output")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.True(t, m.showInspector())
}
