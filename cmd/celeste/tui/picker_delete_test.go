package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/memories"
)

func TestPickerSessionDeleteCancelAndPersist(t *testing.T) {
	m, mgr, other := newSessionTestApp(t)
	humanPace(t)
	key := func(k tea.Msg) { m, _ = step(t, m, k) }
	key(tea.WindowSizeMsg{Width: 48, Height: 16})
	key(SendMessageMsg{Content: "/session"})
	key(tea.KeyMsg{Type: tea.KeyBackspace})
	require.Equal(t, "chat", m.viewMode)
	key(SendMessageMsg{Content: "/session"})
	key(tea.KeyMsg{Type: tea.KeyDelete})
	screen := stripANSI(m.View())
	require.Contains(t, screen, "Delete “Other notes")
	require.Contains(t, screen, "Esc cancel")
	require.Contains(t, screen, "D confirm deletion")
	key(tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, "sessions", m.viewMode)
	require.Empty(t, m.sessionPanel.pending)
	_, err := mgr.mgr.Load(other.ID)
	require.NoError(t, err)
	key(runeKey('d'))
	key(runeKey('D'))
	_, err = mgr.mgr.Load(other.ID)
	require.Error(t, err)
	require.Empty(t, m.sessionPanel.entries)
	require.Contains(t, stripANSI(m.View()), "No saved sessions")
}

func TestPickerSessionDeleteFailureRetainsRow(t *testing.T) {
	m, mgr, other := newSessionTestApp(t)
	humanPace(t)
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 48, Height: 16})
	m, _ = step(t, m, SendMessageMsg{Content: "/session"})
	m, _ = step(t, m, runeKey('d'))
	require.NoError(t, mgr.Delete(other.ID))
	m, _ = step(t, m, runeKey('d'))
	require.Len(t, m.sessionPanel.entries, 1)
	require.Empty(t, m.sessionPanel.pending)
	require.Contains(t, stripANSI(m.View()), "Could not delete session")
}

func memoryPickerFixture(t *testing.T) MemoryManagerModel {
	t.Helper()
	s := memories.NewStoreWithBase(t.TempDir())
	m := MemoryManagerModel{store: s, width: 48, height: 16, confirmed: -1, expanded: -1}
	for _, name := range []string{"older", "latest"} {
		mem := memories.NewMemory(name, "description", "project", "demo", strings.Repeat("contents\n", 40)+"last")
		if name == "older" {
			mem.Created = time.Now().Add(-40 * 24 * time.Hour).Format(time.RFC3339)
		}
		require.NoError(t, s.Save(mem))
		m.memories = append(m.memories, mem)
	}
	return m
}

func TestMemoryPickerPurgeAndDelete(t *testing.T) {
	m := memoryPickerFixture(t)
	humanPace(t)
	key := func(k tea.Msg) {
		next, _ := m.Update(k)
		m = next.(MemoryManagerModel)
		view := m.View()
		assertFitsWidth(t, view, m.width)
		require.Equal(t, m.height, lipgloss.Height(view))
	}
	key(runeKey('j'))
	require.Contains(t, stripANSI(m.View()), "P purge")
	key(enterKey)
	key(tea.KeyMsg{Type: tea.KeyPgDown})
	require.Positive(t, m.offset)
	key(runeKey('p'))
	require.Contains(t, stripANSI(m.View()), "Purge 1 older than 30 days?")
	entries, err := m.store.List()
	require.NoError(t, err)
	require.Len(t, entries, 2)
	key(tea.KeyMsg{Type: tea.KeyEsc})
	require.False(t, m.confirming())
	key(runeKey('P'))
	key(runeKey('p'))
	require.Len(t, m.memories, 1)
	require.Equal(t, "latest", m.memories[0].Name)
	require.Zero(t, m.cursor)
	require.Zero(t, m.scroll)
	require.Zero(t, m.offset)
	require.Equal(t, -1, m.expanded)
	key(runeKey('D'))
	require.Contains(t, stripANSI(m.View()), "Delete latest?")
	require.NotContains(t, stripANSI(m.View()), `\x1b`)
	key(runeKey('d'))
	entries, err = m.store.List()
	require.NoError(t, err)
	require.Empty(t, entries)
	key(runeKey('d'))
	key(runeKey('p'))
	require.False(t, m.confirming())
}

func TestMemoryPickerPartialPurgeKeepsFailedEntries(t *testing.T) {
	m := memoryPickerFixture(t)
	humanPace(t)
	missing := *m.memories[0]
	missing.Name = "missing"
	m.memories = append(m.memories, &missing)
	m.cursor = 2
	for range 2 {
		next, _ := m.Update(runeKey('p'))
		m = next.(MemoryManagerModel)
	}
	require.Len(t, m.memories, 2)
	require.Equal(t, 1, m.cursor)
	require.Equal(t, "missing", m.memories[m.cursor].Name)
	require.Contains(t, stripANSI(m.View()), "Could not delete 1")
}

func TestPickerRejectsBurstAndHiddenConfirmation(t *testing.T) {
	advance := stoppedKeyClock(t)
	p := SessionPanelModel{entries: []SessionEntry{{ID: "1", Name: "one"}, {ID: "2", Name: "two"}}, width: 48, height: 16}
	m := memoryPickerFixture(t)
	key := func(k tea.Msg) {
		p, _ = p.Update(k)
		next, _ := m.Update(k)
		m = next.(MemoryManagerModel)
	}
	key(runeKey('d'))
	key(runeKey('d'))
	require.Empty(t, p.deleted)
	require.Len(t, m.memories, 2)
	key(runeKey('d'))
	key(tea.WindowSizeMsg{Width: 18, Height: 4})
	advance(time.Second)
	key(runeKey('d'))
	require.Empty(t, p.deleted)
	require.Len(t, m.memories, 2)
	key(tea.WindowSizeMsg{Width: 48, Height: 16})
	key(runeKey('d'))
	key(runeKey('j'))
	require.Empty(t, p.pending)
	require.False(t, m.confirming())
}

func TestMemoryPickerCancelFromApp(t *testing.T) {
	humanPace(t)
	m := NewApp(nil)
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 48, Height: 16})
	panel := memoryPickerFixture(t)
	m.memoryManager = &panel
	m.viewMode = "memories"
	for _, action := range []rune{'p', 'D'} {
		m, _ = step(t, m, runeKey(action))
		require.True(t, m.memoryManager.confirming())
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
		require.Equal(t, "memories", m.viewMode)
		require.False(t, m.memoryManager.confirming())
		require.Len(t, m.memoryManager.memories, 2)
	}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, "chat", m.viewMode)
}

func TestPickerRejectsUntrustedStyles(t *testing.T) {
	const forged = "demo\x1b[2J\x1b[38;2;0;0;0m"
	p := SessionPanelModel{entries: []SessionEntry{{ID: "1", Name: forged}}, width: 48, height: 16}
	m := memoryPickerFixture(t)
	m.memories[0].Name = forged
	for _, view := range []string{p.View(), m.View()} {
		assertFitsWidth(t, view, 48)
		require.NotContains(t, view, "\x1b[2J")
		require.NotContains(t, view, "\x1b[38;2;0;0;0m")
		require.Contains(t, stripANSI(view), `demo\x1b`)
	}
}
