package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type pasteRefresh struct{}

func normalizePasteBreaks(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// Explicit F6 capture is independent of delivery speed. For unmarked
// text, use cadence only to enter capture, never to finish it.
func (m InputModel) rawSeparator(k tea.KeyMsg, prev, now time.Time) bool {
	if k.Alt || k.Paste || !m.burstBaseOK || m.rapidText == 0 {
		return false
	}
	switch k.Type {
	case tea.KeyEnter, tea.KeyCtrlJ, tea.KeyTab:
		gap := now.Sub(prev)
		return gap < sameReadGap || (m.rapidText >= 2 && gap < burstWindow) || (m.rapidText >= 5 && gap < pasteRestoreGap)
	}
	return false
}
func (m *InputModel) stageText(r []rune) {
	if m.captureOverflow {
		return
	}
	// Each CRLF can consume one extra rune before normalization.
	if len(m.captureBuffer)+len(r) > m.CharLimit()+maxInputLines {
		m.captureOverflow = true
		m.captureBuffer = nil
		m.notice = "Paste too long"
		return
	}
	for _, c := range r {
		if c == '\r' || (c == '\n' && (len(m.captureBuffer) == 0 || m.captureBuffer[len(m.captureBuffer)-1] != '\r')) {
			m.captureBreaks++
		}
		m.captureBuffer = append(m.captureBuffer, c)
	}
	m.notice = fmt.Sprintf("Paste mode · %d lines", 1+m.captureBreaks)
}

func (m InputModel) finishCapture(cancel bool) (InputModel, tea.Cmd) {
	data, raw, overflow := m.captureBuffer, m.captureRaw, m.captureOverflow
	m.capture, m.captureRaw, m.captureOverflow = false, false, false
	m.captureBuffer = nil
	m.captureBreaks = 0
	m.notice = ""
	m.clipboard = nil
	m.rapidText = 0
	var cmd tea.Cmd
	if !cancel && !overflow {
		text := normalizePasteBreaks(string(data))
		if m.admit([]rune(text), true) {
			m.textArea.InsertString(text)
			m.textArea, cmd = m.textArea.Update(clipboardPasteMsg{})
			m.notePaste(text)
			m.refreshSuggestions()
		} else {
			overflow = true
		}
	} else if overflow && !cancel {
		m.notice = "Paste too long. Draft unchanged."
	}
	if raw && (cancel || overflow) {
		m.restoreBurstBase()
		m.refreshSuggestions()
	}
	m.burstBaseOK = false
	return m, cmd
}

func (m *InputModel) notePaste(s string) {
	m.burstBaseOK = false
	if strings.Contains(s, "\n") {
		m.multilinePaste = true
	}
	if n := strings.Count(s, "\n"); n >= 3 {
		if !strings.HasSuffix(s, "\n") {
			n++
		}
		m.pastedInfo = fmt.Sprintf("%d lines pasted · review before sending", n)
	}
}
