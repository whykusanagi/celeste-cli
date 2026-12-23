package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestEscapeRecoversHeldImage(t *testing.T) {
	for _, width := range []int{24, 40, 80, 132} {
		c := &imageRecorder{ep: ActiveEndpoint{Provider: "custom", Model: "unknown"}}
		m := newAuditApp(t, c, width, 24)
		m.imageTarget, _ = m.imageEndpoint()
		m.images = []UserImage{{Name: strings.Repeat("長", 60)}}
		m.input = m.input.SetValue("my question")
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		require.Contains(t, auditView(m), "Esc remove")
		require.Empty(t, c.turns)
		m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
		require.Empty(t, m.images)
		require.Empty(t, m.imageTarget)
		require.Equal(t, "my question", m.input.Value())
		require.Empty(t, c.turns)
		m, cmd := step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
		require.NotNil(t, cmd)
		m, _ = step(t, m, cmd())
		require.Len(t, c.turns, 1)
		h := c.turns[0].req.History
		require.Empty(t, h[len(h)-1].Images)
		require.Equal(t, "my question", h[len(h)-1].Content)
	}
}
func TestEscapeImageLayers(t *testing.T) {
	m := checkApp()
	m.images = []UserImage{{Name: "one"}, {Name: "two"}}
	cancelled := false
	req := &imageRead{cancel: func() { cancelled = true }}
	m.imageRead = req
	key := func(k tea.KeyType) { m = checkStep(m, tea.KeyMsg{Type: k}) }
	key(tea.KeyEsc)
	require.True(t, cancelled)
	m = checkStep(m, imageLoaded{request: req, image: UserImage{Name: "late"}})
	require.Len(t, m.images, 2)
	key(tea.KeyF7)
	key(tea.KeyEsc)
	require.Nil(t, m.gallery)
	require.Len(t, m.images, 2)
	key(tea.KeyF7)
	key(tea.KeyUp)
	key(tea.KeyBackspace)
	require.Len(t, m.images, 1)
	require.Equal(t, "two", m.images[0].Name)
	key(tea.KeyEsc)
	key(tea.KeyF6)
	m = checkStep(m, bracketed("discard"))
	key(tea.KeyEsc)
	require.Len(t, m.images, 1)
	require.Equal(t, "unsent draft", m.input.Value())
	key(tea.KeyEsc)
	require.Empty(t, m.images)
	require.Equal(t, "unsent draft", m.input.Value())
}
func TestPasteReviewWithoutFunctionKeys(t *testing.T) {
	m := checkApp()
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyF6})
	m = checkStep(m, bracketed("\n/exit\n"))
	m = checkStep(m, pasteRefresh{})
	require.Contains(t, auditView(m), "Ctrl+R")
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyCtrlR})
	require.False(t, m.input.capture)
	require.True(t, m.input.multilinePaste)
	require.Equal(t, "unsent draft\n/exit\n", m.input.Value())
	require.Empty(t, m.input.history)
}
func TestEmptyPickerRecovery(t *testing.T) {
	for _, exit := range []tea.KeyType{tea.KeyEsc, tea.KeyCtrlC} {
		m := checkApp()
		m.selectorActive = true
		m.selector = NewSelectorModel("Pick a model", nil)
		m = checkStep(m, tea.KeyMsg{Type: tea.KeyEnter})
		require.Contains(t, auditView(m), "No models")
		m, cmd := step(t, m, tea.KeyMsg{Type: exit})
		require.NotNil(t, cmd)
		m = checkStep(m, cmd())
		require.False(t, m.selectorActive)
		require.Equal(t, "unsent draft", m.input.Value())
	}
}
func TestEditingDisarmsQuit(t *testing.T) {
	m := checkApp()
	m.interruptPending = true
	m.lastInterrupt = time.Now()
	m = checkStep(m, bracketed("more"))
	require.False(t, m.interruptPending)
	m, cmd := step(t, m, tea.KeyMsg{Type: tea.KeyCtrlC})
	require.Nil(t, cmd)
	require.Equal(t, "unsent draftmore", m.input.Value())
}

func TestPickerResizeAndPromptPriority(t *testing.T) {
	m := checkApp()
	items := make([]SelectorItem, 50)
	for i := range items {
		items[i].DisplayName = strings.Repeat("long ", 20)
	}
	items[49].DisplayName = "last"
	m.selectorActive = true
	m.selector = NewSelectorModel("Pick a model", items)
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEnd})
	m = checkStep(m, tea.WindowSizeMsg{Width: 35, Height: 10})
	view := auditView(m)
	require.Contains(t, view, "last")
	require.Contains(t, view, "Esc cancel")
	assertFrameFits(t, view, 35, 10)
	ch := make(chan PermissionResponse, 1)
	m = checkStep(m, PermissionRequestMsg{ToolName: "read_file", InputSummary: "private-file", Response: ch})
	require.NotContains(t, auditView(m), "Pick a model")
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Len(t, ch, 1)
	require.Equal(t, "deny", (<-ch).Decision)
	require.Contains(t, auditView(m), "Pick a model")
}
func TestEscImageBeforeTurnInterrupt(t *testing.T) {
	m, _ := newQueueTestApp()
	m, _ = step(t, m, SendMessageMsg{Content: "working"})
	m.images = []UserImage{{Name: "one"}}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Empty(t, m.images)
	require.False(t, m.interrupted)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.True(t, m.interrupted)
}
