package tui

import (
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// A terminal can materialize a screenshot as a single local file instead
// of passing Ctrl+V through. Never parse prose, lists, URLs or commands as
// paths, expand shell expressions, or probe UNC shares on paste.
func pastedImagePath(s string) string {
	if len(s) > 32768 || strings.ContainsAny(s, "\x00\r\n\t") {
		return ""
	}
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		s = s[1 : len(s)-1]
	}
	if !filepath.IsAbs(s) || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "\\\\") {
		return ""
	}
	if filepath.Separator == '/' {
		// A single leading slash followed by a command and arguments is not
		// a path. Do not swallow e.g. "/attach /tmp/screenshot.png".
		head, _, _ := strings.Cut(s[1:], "/")
		if strings.Contains(head, " ") {
			return ""
		}
		s = strings.ReplaceAll(s, "\\ ", " ")
	}
	switch strings.ToLower(filepath.Ext(s)) {
	case ".png", ".jpg", ".jpeg":
		return s
	}
	return ""
}

func (m AppModel) acceptsImagePaste() bool {
	return !m.input.capture && (m.input.multilinePaste || !strings.HasPrefix(strings.TrimSpace(m.input.Value()), "/"))
}

// Reuse the explicit attachment reader and its identity, endpoint, and
// byte checks. Do not insert the local path in the question or history.
func (m AppModel) stageImageFile(path string, reset bool) (AppModel, tea.Cmd, bool) {
	if m.imageRead != nil || len(m.images) >= 4 || m.handingOff {
		m.status = m.status.SetText("Image not added · wait or remove with Esc (limit 4)")
		return m, nil, true
	}
	if reset {
		m.resetComposer()
	}
	target, _ := m.imageEndpoint()
	req := &imageRead{target: target}
	m.imageRead = req
	return m, func() tea.Msg { im, err := loadUserImage(path); return imageLoaded{req, im, err} }, true
}

// In normal chat prefer text when a clipboard offers both formats. F6
// capture is text-only. An empty text result can be a native screenshot.
func (m AppModel) beginClipboardPaste() (AppModel, tea.Cmd, bool) {
	if m.imageRead != nil {
		m.status = m.status.SetText("Paste pending · Esc cancel")
		return m, nil, true
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.requestClipboard()
	target, _ := m.imageEndpoint()
	m.imageRead = &imageRead{target: target, paste: m.input.clipboard}
	return m, cmd, true
}

func (m AppModel) finishClipboardPaste(msg clipboardPasteMsg) (tea.Model, tea.Cmd) {
	req := m.imageRead
	m.imageRead = nil
	if m.input.clipboard != msg.request {
		return m, nil
	}
	m.input.clipboard = nil
	path := pastedImagePath(msg.text)
	if !m.acceptsImagePaste() || (msg.text != "" && path == "") {
		msg.request = nil
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		m.skills = m.skills.SetCurrentInput(m.input.Value())
		return m, cmd
	}
	if target, _ := m.imageEndpoint(); target != req.target {
		m.status = m.status.SetText("Model changed · paste the image again")
		return m, nil
	}
	if path != "" {
		next, cmd, _ := m.stageImageFile(path, false)
		return next, cmd
	}
	if len(m.images) >= 4 || m.handingOff {
		m.status = m.status.SetText("Image not added · wait or remove with Esc (limit 4)")
		return m, nil
	}
	readReq, read := clipboardAttachment(req.target)
	m.imageRead = readReq
	return m, func() tea.Msg { return read() }
}
