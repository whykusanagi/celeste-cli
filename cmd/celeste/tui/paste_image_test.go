package tui

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
)

func TestPastedImagePath(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "pasted-image-20261220-173640 test.PNG")
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 320, 320))))
	require.NoError(t, os.WriteFile(file, b.Bytes(), 0600))
	for _, mode := range []string{"terminal", "quoted", "unmarked", "ctrl-v"} {
		t.Run(mode, func(t *testing.T) {
			c := &imageRecorder{ep: ActiveEndpoint{Provider: "sakana", BaseURL: "https://api.sakana.ai/v1", Model: "fugu"}}
			m := newAuditApp(t, c, 120, 30)
			const prompt = "identify the graph"
			var cmd tea.Cmd
			if mode != "unmarked" {
				m.input = m.input.SetValue(prompt)
			}
			switch mode {
			case "terminal":
				m, cmd = step(t, m, bracketed(file))
			case "quoted":
				m, cmd = step(t, m, bracketed("'"+file+"' "))
			case "unmarked":
				m.input = m.input.SetValue(file)
				m, cmd = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			case "ctrl-v":
				m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyCtrlV})
				m, cmd = step(t, m, clipboardPasteMsg{request: m.input.clipboard, text: file})
			}
			require.NotNil(t, cmd)
			require.NotNil(t, m.imageRead)
			require.Empty(t, m.input.history)
			require.NotContains(t, m.input.Value(), file)
			if mode == "unmarked" {
				m.input = m.input.SetValue(prompt)
			}
			m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			require.Empty(t, c.turns)
			m, _ = step(t, m, cmd())
			require.Len(t, m.images, 1)
			require.Equal(t, 320, m.images[0].Width)
			require.Equal(t, prompt, m.input.Value())
			require.Empty(t, c.turns)
			m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
			require.Len(t, c.turns, 1)
			h := c.turns[0].req.History
			last := h[len(h)-1]
			require.Len(t, last.Images, 1)
			require.Equal(t, b.Bytes(), last.Images[0].Data)
			require.Contains(t, last.Content, prompt)
			encoded, err := json.Marshal(h)
			require.NoError(t, err)
			require.NotContains(t, string(encoded), "pasted-image-")
			require.NotContains(t, string(encoded), "iVBOR")
			require.Empty(t, m.input.history)
		})
	}
}

func TestPastedImageBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pasted-image-0.jpeg")
	require.Equal(t, path, pastedImagePath(path))
	if runtime.GOOS != "windows" {
		require.Equal(t, "/tmp/my screenshot.jpg", pastedImagePath("/tmp/my\\ screenshot.jpg "))
	}
	for _, text := range []string{"/attach " + path, "/model foo.png", "look at " + path, "https://example.org/test.png", "file://example.org/file.png", path + "\n/help", path + "\r\n", "./local.png", "//server/share/secret.png", "\\\\server\\share\\secret.png"} {
		require.Empty(t, pastedImagePath(text), text)
	}
	m := checkApp()
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyF6})
	m = checkStep(m, bracketed(path))
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyCtrlR})
	require.Nil(t, m.imageRead)
	require.Equal(t, "unsent draft"+path, m.input.Value())
	m.input = m.input.SetValue("/attach ")
	m = checkStep(m, bracketed(path))
	require.Nil(t, m.imageRead)
	require.Equal(t, "/attach "+path, m.input.Value())
}

func TestPastedImageFallbackAndCancel(t *testing.T) {
	m := checkApp()
	ctrlV := tea.KeyMsg{Type: tea.KeyCtrlV}
	m = checkStep(m, ctrlV)
	first := m.input.clipboard
	require.NotNil(t, first)
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	m = checkStep(m, clipboardPasteMsg{request: first, text: "late"})
	require.Equal(t, "unsent draft", m.input.Value())
	require.Nil(t, m.imageRead)
	m = checkStep(m, ctrlV)
	m = checkStep(m, clipboardPasteMsg{request: m.input.clipboard, text: "\r\n/exit"})
	require.Equal(t, "unsent draft\n/exit", m.input.Value())
	require.Nil(t, m.imageRead)
	require.True(t, m.input.multilinePaste)
	m = checkApp()
	m = checkStep(m, ctrlV)
	m, cmd := step(t, m, clipboardPasteMsg{request: m.input.clipboard})
	require.NotNil(t, cmd)
	req := m.imageRead
	require.NotNil(t, req)
	require.NotNil(t, req.cancel)
	m = checkStep(m, tea.KeyMsg{Type: tea.KeyEsc})
	m = checkStep(m, imageLoaded{request: req, image: UserImage{Name: "Clipboard"}})
	require.Empty(t, m.images)
	require.Equal(t, "unsent draft", m.input.Value())
}

func TestPastedImageMissingNeverSendsPath(t *testing.T) {
	c := &imageRecorder{}
	m := newAuditApp(t, c, 120, 30)
	m.input = m.input.SetValue("draft")
	path := filepath.Join(t.TempDir(), "pasted-image-404.png")
	m, read := step(t, m, bracketed(path))
	require.NotNil(t, read)
	m = checkStep(m, read())
	require.Empty(t, c.turns)
	require.Empty(t, m.input.history)
	require.Equal(t, "draft", m.input.Value())
	require.Contains(t, m.status.text, "Attachment failed")
	require.Nil(t, m.imageRead)
}
