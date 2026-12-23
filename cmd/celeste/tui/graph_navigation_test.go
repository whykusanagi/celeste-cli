package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"
)

func TestGraphWorkflow(t *testing.T) {
	idx := smallIndexer(t)
	m := newAuditApp(t, nil, 80, 24).WithCodeGraphIndexer(idx)
	m.input = m.input.SetValue("keep this draft")
	press := func(msg tea.Msg) {
		t.Helper()
		var cmd tea.Cmd
		m, cmd = step(t, m, msg)
		for cmd != nil {
			result := cmd()
			if _, ok := result.(graphLoaded); !ok {
				t.Fatalf("unexpected command %T", result)
			}
			m, cmd = step(t, m, result)
		}
		if m.viewMode == "graph" {
			require.NoError(t, m.graphModel.err)
			assertFrameFits(t, auditView(m), m.width, m.height)
		}
	}
	press(SendMessageMsg{Content: "/graph"})
	require.Contains(t, auditView(m), "main.go")
	press(key('/'))
	press(key('界'))
	require.Equal(t, "界", m.graphModel.searchQuery)
	press(tea.KeyMsg{Type: tea.KeyBackspace})
	press(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("main.go"), Paste: true})
	press(tea.KeyMsg{Type: tea.KeyEnter})
	require.Len(t, m.graphModel.matches, 1)
	press(key('m'))
	require.Contains(t, auditView(m), "FILE MAP")
	press(key('t'))
	require.Contains(t, auditView(m), "main_test.go")
	esc := tea.KeyMsg{Type: tea.KeyEsc}
	press(tea.KeyMsg{Type: tea.KeyTab})
	press(tea.KeyMsg{Type: tea.KeyEnter})
	require.Contains(t, auditView(m), "main_test.go")
	require.Len(t, m.graphModel.trail, 1)
	press(esc)
	require.Equal(t, "main.go", m.graphModel.searchQuery)
	require.True(t, m.graphModel.tests)
	press(esc)
	press(tea.KeyMsg{Type: tea.KeyEnter})
	press(key('d'))
	require.Contains(t, auditView(m), "CALL GRAPH")
	require.Contains(t, auditView(m), "greet")
	press(key('t'))
	require.Contains(t, auditView(m), "TestGreet")
	press(tea.KeyMsg{Type: tea.KeyShiftTab})
	press(tea.KeyMsg{Type: tea.KeyEnter})
	require.Equal(t, "TestGreet", m.graphModel.symbols[0].Name)
	press(key('s'))
	require.Contains(t, auditView(m), "func TestGreet")
	press(esc)
	press(esc)
	require.True(t, m.graphModel.tests)
	press(key('s'))
	require.Contains(t, auditView(m), "func greet")
	for _, w := range []int{42, 80, 120} {
		press(tea.WindowSizeMsg{Width: w, Height: 24})
	}
	press(esc)
	require.Contains(t, auditView(m), "CALL GRAPH")
	press(esc)
	require.Contains(t, auditView(m), "CODE GRAPH")
	press(esc)
	require.False(t, m.graphModel.expanded)
	press(esc)
	require.Empty(t, m.graphModel.searchQuery)
	press(esc)
	require.Equal(t, "chat", m.viewMode)
	require.Equal(t, "keep this draft", m.input.Value())
}

func TestGraphDiscardsStaleRead(t *testing.T) {
	idx := smallIndexer(t)
	m := newAuditApp(t, nil, 80, 24).WithCodeGraphIndexer(idx)
	m, cmd := step(t, m, SendMessageMsg{Content: "/graph"})
	require.NotNil(t, cmd)
	old := cmd()
	m, _ = step(t, m, key('q'))
	m, cmd = step(t, m, SendMessageMsg{Content: "/graph"})
	m, _ = step(t, m, old)
	require.NotNil(t, m.graphModel.pending)
	require.Empty(t, m.graphModel.nodes)
	m, cmd = step(t, m, cmd())
	require.NotNil(t, cmd)
	m, _ = step(t, m, cmd())
	require.NotEmpty(t, m.graphModel.symbols)
}

func TestRenderHistoryMatchesFreshFrames(t *testing.T) {
	c := NewChatModel().SetSize(120, 28).AddUserMessage("draft").AddAssistantMessage("**Example** " + strings.Repeat("keep wrapping ", 12)).AddAssistantMessage("").SetTypingActive(true)
	for _, w := range []int{120, 42, 120} {
		c = c.SetSize(w, 28)
		for _, text := range []string{"a", "abc", "def"} {
			c = c.SetLastAssistantTyping(text, "▓")
			fresh := c
			fresh.historyRender = nil
			fresh = fresh.SetLastAssistantTyping(text, "▓")
			require.Equal(t, fresh.View(), c.View())
			require.LessOrEqual(t, lipgloss.Width(c.View()), w)
		}
	}
	require.LessOrEqual(t, lipgloss.Width(renderMarkdown("**Example** "+strings.Repeat("words ", 40), 42)), 42)
}

func TestGraphRefineRetainsCurrentRead(t *testing.T) {
	m := NewGraphModel(smallIndexer(t))
	m.nodes = []graphNode{{File: "main.go"}, {File: "main_test.go"}}
	cmd := m.filter()
	require.NotNil(t, cmd)
	pending := m.pending
	m.searching = true
	m.searchQuery = "MAI"
	require.Nil(t, m.filter())
	require.Same(t, pending, m.pending)
	require.Nil(t, m.apply(cmd().(graphLoaded)))
	require.NoError(t, m.err)
	require.NotEmpty(t, m.symbols)
	old := m.matches
	m.searchQuery = "MAIN_T"
	cmd = m.filter()
	require.NotNil(t, cmd)
	require.Equal(t, []int{0, 1}, old)
	require.Equal(t, []int{1}, m.matches)
	require.Empty(t, m.symbols)
	m.apply(cmd().(graphLoaded))
	require.NoError(t, m.err)
	require.NotEmpty(t, m.symbols)
	require.Equal(t, "main_test.go", m.symbols[0].File)
	m.searching = false
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	m = next.(GraphModel)
	require.Equal(t, "interface_method", m.filterKind)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(GraphModel)
	defer m.stopRead()
	require.Empty(t, m.filterKind)
	require.Equal(t, []int{1}, m.matches)
}
