package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
)

type switchRecorder struct {
	fakeToolLLMClient
	calls int
}

func (r *switchRecorder) SwitchShell(shellrun.Selection) error { r.calls++; return nil }

func TestShellPicker(t *testing.T) {
	c := &switchRecorder{}
	m := newAuditApp(t, c, 80, 24)
	first, probe := m.shellCommand(nil)
	m = first.(AppModel)
	old := probe()
	m, refresh := step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m, _ = step(t, m, old)
	require.True(t, m.shellPicker.loading)
	m, _ = step(t, m, refresh())
	require.NotEmpty(t, m.shellPicker.choices)
	assertFrameFits(t, auditView(m), 80, 24)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter, Paste: true})
	require.Zero(t, c.calls)
	m.followUpQueue = []string{"pending"}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Zero(t, c.calls)
	require.True(t, m.dispatchPending)
	m.dispatchPending = false
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Equal(t, 1, c.calls)
	require.Nil(t, m.shellPicker)
	require.Equal(t, "session", m.shell.Source)
}

func TestStartupShellRunsBetweenTurns(t *testing.T) {
	c := &switchRecorder{}
	m := newAuditApp(t, c, 80, 24).WithShell(shellrun.Selection{State: "checking"})
	called := false
	m = m.WithShellProbe(func() shellrun.Selection {
		called = true
		return shellrun.Selection{State: "ready", Dialect: "powershell", Source: "auto"}
	})
	cmd := m.Init()
	require.NotNil(t, cmd)
	require.False(t, called)
	m.streaming = true
	m, _ = step(t, m, m.shellProbe())
	require.Equal(t, "checking", m.shell.State)
	require.Zero(t, c.calls)
	m.streaming = false
	m, _ = step(t, m, pasteRefresh{})
	require.Equal(t, 1, c.calls)
	require.Equal(t, "powershell", m.shell.Dialect)
	require.Nil(t, m.pendingShell)
	m.shell = shellrun.Selection{State: "ready", Dialect: "bash", Source: "session"}
	m, _ = step(t, m, startupShell{shellrun.Selection{State: "ready", Dialect: "pwsh"}})
	require.Equal(t, "bash", m.shell.Dialect)
	require.Equal(t, 1, c.calls)
}

func TestStartupShellTimeout(t *testing.T) {
	c := &switchRecorder{}
	m := newAuditApp(t, c, 80, 24).WithShell(shellrun.Selection{State: "checking"})
	m, _ = step(t, m, startupShell{shellrun.Selection{State: "timeout", Dialect: "powershell", TimeoutMS: 20000}})
	require.Zero(t, c.calls)
	require.Equal(t, "timeout", m.shell.State)
	m.shellPicker = &shellPicker{problem: "powershell startup timed out"}
	require.NotContains(t, m.shellView(), "No supported shell")
}
