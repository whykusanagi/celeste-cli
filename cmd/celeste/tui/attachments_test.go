package tui

import (
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

type imageRecorder struct {
	fakeToolLLMClient
	ep ActiveEndpoint
}

func (c *imageRecorder) ActiveEndpoint() ActiveEndpoint { return c.ep }

func TestStageImageThenSend(t *testing.T) {
	c := &imageRecorder{ep: ActiveEndpoint{Provider: "openai", Model: "gpt-4o"}}
	m := newAuditApp(t, c, 80, 24)
	path := filepath.Join(m.workDir, "写真 shot.png")
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, image.NewRGBA(image.Rect(0, 0, 40, 20))))
	require.NoError(t, f.Close())
	enter := tea.KeyMsg{Type: tea.KeyEnter}
	m.input = m.input.SetValue("/attach \"写真 shot.png\"")
	m, tab := step(t, m, tea.KeyMsg{Type: tea.KeyTab})
	require.Nil(t, tab)
	require.Empty(t, m.input.history)
	require.Contains(t, m.input.Value(), "写真 shot.png")
	m, cmd := step(t, m, enter)
	require.NotNil(t, cmd)
	loaded := cmd()
	require.Empty(t, c.turns)
	m, _ = step(t, m, loaded)
	require.Len(t, m.images, 1)
	require.Contains(t, auditView(m), "写真 shot.png")
	assertFrameFits(t, auditView(m), 80, 24)
	require.NoError(t, os.Remove(path))
	m.input = m.input.SetValue("Inspect this #other")
	c.ep.Model = "no-vision"
	m, _ = step(t, m, enter)
	require.Empty(t, c.turns)
	require.Equal(t, "Inspect this #other", m.input.Value())
	c.ep.Model = "gpt-4o"
	m, _ = step(t, m, enter)
	require.Len(t, c.turns, 1)
	h := c.turns[0].req.History
	last := h[len(h)-1]
	require.Len(t, last.Images, 1)
	require.Equal(t, 40, last.Images[0].Width)
	data, err := json.Marshal(last)
	require.NoError(t, err)
	require.NotContains(t, string(data), last.Images[0].Base64())
	require.NotContains(t, string(data), "shot.png")
	m, _ = feed(t, m, HistoryMsg{History: h})
	for _, msg := range m.chat.GetLLMMessages() {
		require.Empty(t, msg.Images)
	}
	require.Empty(t, m.images)
	require.Empty(t, m.input.Value())
	m, _ = step(t, m, loaded)
	require.Empty(t, m.images)
}
func TestReviewedPasteIsLiteralAtTurnBoundary(t *testing.T) {
	m, c := newQueueTestApp()
	raw := "  /quit\r\n\t日本語\r\n\r\n"
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(raw), Paste: true})
	require.Empty(t, c.turns)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Empty(t, m.input.Value())
	require.Len(t, c.turns, 1)
	h := c.turns[0].req.History
	require.Equal(t, "  /quit\n    日本語\n\n", h[len(h)-1].Content)
}

func TestReferencePaneIndependent(t *testing.T) {
	c := &fakeToolLLMClient{}
	m := newAuditApp(t, c, 120, 40)
	d := &diskSessions{mgr: config.NewSessionManager()}
	s := d.mgr.NewSession()
	s.Name = "Archive"
	s.Messages = []config.SessionMessage{{Role: "user", Content: strings.Repeat("unique-reference\n", 65)}}
	require.NoError(t, d.Save(s))
	m.sessionManager = d
	m.input = m.input.SetValue("active draft")
	m, _ = step(t, m, SendMessageMsg{Content: "/split " + s.ID})
	require.NotNil(t, m.reference)
	require.Contains(t, auditView(m), "unique-reference")
	assertFrameFits(t, auditView(m), 120, 40)
	y := m.reference.chat.viewport.YOffset
	m, _ = step(t, m, tea.KeyMsg{Alt: true, Type: tea.KeyUp})
	require.Less(t, m.reference.chat.viewport.YOffset, y)
	require.Equal(t, "active draft", m.input.Value())
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	require.NotNil(t, m.reference)
	require.NotContains(t, auditView(m), "unique-reference")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF5})
	require.Contains(t, auditView(m), "unique-reference")
	assertFrameFits(t, auditView(m), 80, 24)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, "active draft", m.input.Value())
	require.NotContains(t, auditView(m), "unique-reference")
	assertFrameFits(t, auditView(m), 80, 24)
	m, _ = step(t, m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = step(t, m, SendMessageMsg{Content: "active question"})
	require.Len(t, c.turns, 1)
	for _, msg := range c.turns[0].req.History {
		require.NotContains(t, msg.Content, "unique-reference")
	}
}

func TestGalleryDraft(t *testing.T) {
	c := &imageRecorder{ep: ActiveEndpoint{Provider: "openai", Model: "gpt-4o"}}
	m := newAuditApp(t, c, 80, 24)
	m.input = m.input.SetValue("keep my words")
	file := filepath.Join(m.workDir, "shot.png")
	f, err := os.Create(file)
	require.NoError(t, err)
	require.NoError(t, png.Encode(f, image.NewRGBA(image.Rect(0, 0, 32, 18))))
	require.NoError(t, f.Close())
	require.NoError(t, os.WriteFile(filepath.Join(m.workDir, ".private.png"), nil, 0600))
	open := tea.KeyMsg{Type: tea.KeyF7}
	m, read := step(t, m, open)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	m, _ = step(t, m, read())
	require.Nil(t, m.gallery)
	m, read = step(t, m, open)
	m, _ = step(t, m, read())
	require.Len(t, m.gallery.entries, 1)
	m, load := step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	m, _ = step(t, m, load())
	require.Len(t, m.images, 1)
	require.NoError(t, os.Remove(file))
	other := m.images[0]
	other.Name = "other.png"
	m.images = append(m.images, other)
	m, _ = step(t, m, open)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyUp})
	view := auditView(m)
	require.Contains(t, view, "▀")
	require.Contains(t, view, " B")
	assertFrameFits(t, view, 80, 24)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF8})
	require.Len(t, m.images, 1)
	require.Equal(t, "other.png", m.images[0].Name)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	require.Equal(t, "keep my words", m.input.Value())
	m.input = m.input.SetValue("/detach 2")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Len(t, m.images, 1)
	m.input = m.input.SetValue("/detach 1")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Empty(t, m.images)
	require.Empty(t, c.turns)
}

func TestPickedImageContained(t *testing.T) {
	ws := t.TempDir()
	_, err := pickedImage(ws, "../other.png")
	require.Error(t, err)
}
