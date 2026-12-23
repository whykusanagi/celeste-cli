package tui

import (
	"strings"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestPolishedPanelResizeAndReturn(t *testing.T) {
	for _, command := range []string{"/menu", "/persona", "/memories", "/session", "/mcp", "/tools"} {
		t.Run(command, func(t *testing.T) {
			m := newAuditApp(t, &fakeToolLLMClient{skills: []SkillDefinition{{Name: "lookup", Description: "Search the current project"}}}, 120, 40)
			m = auditSend(t, m, command)
			for _, size := range []tea.WindowSizeMsg{{Width: 48, Height: 16}, {Width: 80, Height: 24}, {Width: 48, Height: 16}} {
				m, _ = step(t, m, size)
				frame := auditView(m)
				assertFrameFits(t, frame, size.Width, size.Height)
				require.Contains(t, frame, "Esc")
				require.NotContains(t, frame, "Enter send")
				require.NotContains(t, frame, "\\x1b[")
				require.False(t, strings.ContainsAny(frame, "✨🔥⚙🎭🧠📋🟢🔴"))
			}
			var cmd tea.Cmd
			m, cmd = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
			if cmd != nil && command == "/tools" {
				m, _ = step(t, m, cmd())
			}
			require.Equal(t, "chat", m.viewMode)
			assertFrameFits(t, auditView(m), 48, 16)
			require.Contains(t, auditView(m), "Enter send")
		})
	}
}

func TestPersonaCompactFocusAndSaveHint(t *testing.T) {
	m := auditSend(t, newAuditApp(t, nil, 48, 16), "/persona")
	for i, name := range []string{"Flirt", "Warmth", "Speech", "Lewdness", "R18"} {
		if i > 0 {
			m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyDown})
		}
		frame := auditView(m)
		assertFrameFits(t, frame, 48, 16)
		require.Contains(t, frame, "Persona")
		require.Contains(t, frame, "› "+name)
		require.Contains(t, frame, "Esc save")
	}
}

func TestQuestionOwnsFocusOverPicker(t *testing.T) {
	m := auditSend(t, newAuditApp(t, nil, 48, 16), "/persona")
	response := make(chan PermissionResponse, 1)
	m, _ = step(t, m, PermissionRequestMsg{ToolName: "bash", InputSummary: "Run project checks", Response: response})
	frame := auditView(m)
	assertFrameFits(t, frame, 48, 16)
	require.Contains(t, frame, "Esc")
	require.NotContains(t, frame, "Risk:")
	require.NotContains(t, frame, "Enter send")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Len(t, response, 1)
	require.Equal(t, "deny", (<-response).Decision)
	require.Contains(t, auditView(m), "Persona")
}

func TestSkillsFilterUnicodeAndPastedLines(t *testing.T) {
	s := NewSkillsBrowserModel([]SkillDefinition{{Name: "lookup"}})
	s.width, s.height = 48, 16
	u, _ := s.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("one\ntwo界"), Paste: true})
	u, _ = u.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	s = u.(SkillsBrowserModel)
	require.True(t, utf8.ValidString(s.query))
	require.Equal(t, "one two", s.query)
	assertFrameFits(t, stripANSI(s.View()), 48, 16)
}

func TestChatBudgetOnlyAppearsOnce(t *testing.T) {
	m := newAuditApp(t, nil, 80, 24)
	m.header = m.header.SetContextUsage(100, 1000000)
	m.contextBar.maxTokens = 1000000
	m.contextBar.usedTokens = 100
	frame := auditView(m)
	require.NotContains(t, strings.Split(frame, "\n")[0], "1.0M")
	require.Contains(t, frame, "tokens:")
}

func TestCompactPermissionFitsAndKeepsDenial(t *testing.T) {
	m := newAuditApp(t, nil, 48, 16)
	ch := make(chan PermissionResponse, 1)
	m, _ = step(t, m, PermissionRequestMsg{ToolName: "bash", InputSummary: "run checks" + strings.Repeat("\nmore", 100), RiskLevel: "write", Response: ch})
	frame := auditView(m)
	assertFrameFits(t, frame, 48, 16)
	for _, s := range []string{"run checks", "not shown", "Risk: write", "Esc"} {
		require.Contains(t, frame, s)
	}
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 32, Height: 8})
	require.Contains(t, auditView(m), "Esc deny")
	m, _ = step(t, m, runeKey('a'))
	require.Empty(t, m.permissionPrompt.pick.Decision)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Len(t, ch, 1)
	require.Equal(t, "deny", (<-ch).Decision)
}

func TestPasteAfterImageRemovalShowsOnlyCurrentActions(t *testing.T) {
	m := newAuditApp(t, nil, 48, 16)
	m.status = m.status.SetText(imageRemovedStatus)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF6})
	m, _ = step(t, m, bracketed("line1\nline2"))
	m, _ = step(t, m, pasteRefresh{})
	frame := auditView(m)
	require.NotContains(t, frame, imageRemovedStatus)
	require.Equal(t, 1, strings.Count(frame, "Esc cancel"))
	require.Contains(t, frame, "Ctrl+R")
	require.Contains(t, frame, "2 lines")
	assertFrameFits(t, frame, 48, 16)
}
