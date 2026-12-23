package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestApprovalPanel(t *testing.T) {
	for _, size := range [][2]int{{26, 5}, {44, 12}, {80, 24}, {120, 32}} {
		m := newAuditApp(t, nil, size[0], size[1])
		ch := make(chan PermissionResponse, 1)
		m, _ = step(t, m, PermissionRequestMsg{Digest: strings.Repeat("a", 64), ToolName: "bash", InputSummary: "test\x1b[2J", Arguments: strings.Repeat("one two three\n", 42), Response: ch, Forced: true})
		assertFrameFits(t, auditView(m), size[0], size[1])
		require.NotContains(t, m.View(), "\x1b[2J")
		require.NotContains(t, auditView(m), "Always allow")
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a"), Paste: true})
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		require.Empty(t, ch)
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnd})
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyTab})
		if size[0] >= 44 {
			require.Equal(t, "allow_once", m.permissionPrompt.pick.Decision)
		} else {
			require.Empty(t, m.permissionPrompt.pick.Decision)
		}
		m, _ = step(t, m, tea.WindowSizeMsg{Width: 25, Height: 6})
		require.Empty(t, m.permissionPrompt.pick.Decision)
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
		require.Equal(t, "deny", (<-ch).Decision)
		require.False(t, m.permissionPrompt.Active())
	}
}

func TestApprovalRequiresDeliberateConfirmation(t *testing.T) {
	for k, decision := range map[rune]string{'a': "allow_once", 'A': "always_allow", 'D': "always_deny"} {
		m := newAuditApp(t, nil, 80, 24)
		ch := make(chan PermissionResponse, 1)
		m, _ = step(t, m, PermissionRequestMsg{Digest: strings.Repeat("a", 64), ToolName: "bash", Arguments: "{}", Response: ch})
		m, _ = step(t, m, key(k))
		require.Empty(t, ch)
		require.Equal(t, decision, m.permissionPrompt.pick.Decision)
		m.permissionPrompt.pickAt = keyClock().Add(-time.Second)
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		require.Len(t, ch, 1)
		require.Equal(t, decision, (<-ch).Decision)
		require.False(t, m.permissionPrompt.Active())
	}
}
