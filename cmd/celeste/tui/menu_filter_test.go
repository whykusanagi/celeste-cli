package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"
)

func TestMenuFilterAndNarrowResize(t *testing.T) {
	m := NewApp(&fakeAgentLLMClient{})
	menu := NewMenuModel()
	m.viewMode, m.menuModel = "menu", &menu
	update := func(msg tea.Msg) tea.Cmd {
		next, cmd := m.Update(msg)
		m = next.(AppModel)
		return cmd
	}
	update(tea.WindowSizeMsg{Width: 24, Height: 5})
	text := func(s string) { update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}) }
	text("/")
	text("ShELL")
	require.Contains(t, m.View(), "/shell")
	choice := update(tea.KeyMsg{Type: tea.KeyEnter})
	require.Equal(t, "shell", choice().(menuItemSelectedMsg).command)
	text("q")
	require.Equal(t, "menu", m.viewMode)
	require.Nil(t, update(tea.KeyMsg{Type: tea.KeyEnter}))
	update(tea.KeyMsg{Type: tea.KeyEsc})
	require.False(t, m.menuModel.searching)
	for range len(menuItems) {
		update(tea.KeyMsg{Type: tea.KeyDown})
		require.LessOrEqual(t, lipgloss.Width(m.View()), 24)
		require.LessOrEqual(t, strings.Count(m.View(), "\n"), 4)
	}
	require.Contains(t, m.View(), "/exit")
	update(tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, "chat", m.viewMode)
}

func TestMenuGraphDiscovery(t *testing.T) {
	m := NewMenuModel()
	m.width, m.height = 48, 16
	step := func(k tea.KeyMsg) tea.Cmd {
		next, cmd := m.Update(k)
		m = next.(MenuModel)
		assertFrameFits(t, stripANSI(m.View()), m.width, m.height)
		return cmd
	}
	step(key('/'))
	step(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Graph")})
	frame := stripANSI(m.View())
	require.Contains(t, frame, "/graph")
	require.Contains(t, frame, "/index")
	require.Contains(t, frame, "Esc clear")
	selectName := func() string {
		cmd := step(tea.KeyMsg{Type: tea.KeyEnter})
		require.NotNil(t, cmd)
		return cmd().(menuItemSelectedMsg).command
	}
	require.Equal(t, "graph", selectName())
	step(tea.KeyMsg{Type: tea.KeyDown})
	require.Equal(t, "index", selectName())
	step(tea.KeyMsg{Type: tea.KeyEsc})
	require.Len(t, m.matches(), 20)
	for _, s := range []string{"undo", "rewind", "/undo", "/rewind"} {
		m.filter = []rune(s)
		require.Empty(t, m.matches())
	}
}

func TestMenuVisibleSelectionWhenShort(t *testing.T) {
	t.Setenv("CELESTE_ASCII", "1")
	for h := 1; h <= 8; h++ {
		m := MenuModel{width: 30, height: h, cursor: len(menuItems) - 1}
		frame := stripANSI(m.View())
		assertFrameFits(t, frame, m.width, h)
		require.Contains(t, frame, "> /exit")
		m.cursor, m.searching, m.filter = 0, true, []rune("graph")
		frame = stripANSI(m.View())
		assertFrameFits(t, frame, m.width, h)
		require.Contains(t, frame, "> /graph")
	}
}
