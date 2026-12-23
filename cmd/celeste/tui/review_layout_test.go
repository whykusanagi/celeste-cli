package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestWideInspectorAndMemory(t *testing.T) {
	m := newAuditApp(t, nil, 120, 28)
	m.input = m.input.SetValue("pending draft")
	m.chat = m.chat.AddPlainSystemMessage("original message")
	m.reference = &referencePane{name: "reference", chat: NewChatModel()}
	m.sizeChats(m.chat.height)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF2})
	m.inspector.data.Memory = &inspectorMemory{Rejected: []inspectorNote{{Text: "hypothesis\x1b[2J", Source: "worker", Evidence: "tool-3"}}}
	for _, size := range [][2]int{{120, 28}, {160, 48}, {119, 32}, {120, 27}, {80, 24}, {60, 16}, {120, 32}} {
		w, h := size[0], size[1]
		m, _ = step(t, m, tea.WindowSizeMsg{Width: w, Height: h})
		screen := auditView(m)
		assertFrameFits(t, screen, w, h)
		require.Contains(t, screen, "Managed checks")
		require.Equal(t, w >= 120 && h >= 28, strings.Contains(screen, "original message"))
	}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyTab})
	require.True(t, m.feedFocus)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyTab})
	m, _ = step(t, m, key('m'))
	require.Contains(t, auditView(m), "hypothesis")
	require.NotContains(t, m.View(), "\x1b[2J")
	require.NotContains(t, chatText(m), "hypothesis")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, "pending draft", m.input.Value())
	require.Contains(t, auditView(m), "Reference")
	require.Zero(t, m.feedHeight)
}
