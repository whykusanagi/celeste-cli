package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

type editableTurn struct {
	fakeTurn
	rev uint64
}

func (t *editableTurn) PendingSteers() ([]string, uint64) { return t.steers, t.rev }
func (t *editableTurn) RemoveSteer(i int, r uint64) bool {
	if t.rev != r {
		return false
	}
	t.steers = append(t.steers[:i], t.steers[i+1:]...)
	t.rev++
	return true
}

func TestQueuePanelRemoval(t *testing.T) {
	m := newAuditApp(t, &fakeToolLLMClient{}, 80, 24)
	h := &editableTurn{}
	m.turn = h
	m = m.enqueue("one", false).enqueue("two", true).enqueue("three", true)
	m.input = m.input.SetValue("draft")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF9})
	require.Contains(t, auditView(m), "one")
	assertFrameFits(t, auditView(m), 80, 24)
	del := tea.KeyMsg{Type: tea.KeyDelete}
	h.rev++
	m, _ = step(t, m, del)
	require.Len(t, h.steers, 1)
	m, _ = step(t, m, del)
	require.Empty(t, h.steers)
	require.Zero(t, m.loopSteers)
	m.turn = nil
	m, _ = step(t, m, del)
	require.Len(t, m.followUpQueue, 2, "turn ended, stale selection should only refresh")
	m, cmd := step(t, m, del)
	require.Nil(t, cmd)
	require.Equal(t, []string{"three"}, m.followUpQueue)
	require.Equal(t, "draft", m.input.Value())
	m, cmd = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	sent, ok := queuedSend(cmd)
	require.True(t, ok)
	require.Equal(t, "three", sent.Content)
	require.Nil(t, m.pending)
}
