package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// A reference is a snapshot, never the active session or turn history.
type referencePane struct {
	chat ChatModel
	name string
}

func (m AppModel) splitVisible() bool { return m.reference != nil && m.width >= 110 }

func (m *AppModel) sizeChats(h int) {
	h = max(1, h)
	w := m.width
	if m.peek && m.reference != nil {
		m.reference.chat = m.reference.chat.SetSize(m.width, max(1, m.height-2))
	} else if m.splitVisible() {
		w = (m.width - 1) * 3 / 5
		m.reference.chat = m.reference.chat.SetSize(m.width-w-1, max(1, h-1))
	}
	m.chat = m.chat.SetSize(w, h)
	if !m.chat.userScrolled {
		m.chat.viewport.GotoBottom()
	}
}

func (m AppModel) pinReference(id string) AppModel {
	m.peek = false
	if id == "off" {
		m.reference = nil
		m.sizeChats(m.chat.height)
		m.status = m.status.SetText("Reference closed")
		return m
	}
	if id == "" || m.sessionManager == nil {
		m.status = m.status.SetText("Use /split <session ID> from /session list or /split off")
		return m
	}
	raw, err := m.sessionManager.Load(id)
	s, ok := raw.(*config.Session)
	if err != nil || !ok || s == nil {
		m.status = m.status.SetText("Could not open reference session")
		return m
	}
	name := s.Name
	if name == "" {
		name = s.ID
	}
	m.reference = &referencePane{name: termsafe.Line(name), chat: NewChatModel()}
	m.sizeChats(m.chat.height)
	m.reference.chat = m.reference.chat.RestoreMessages(ChatMessagesFromSession(s.Messages))
	m.status = m.status.SetText("Read-only reference pinned")
	return m
}

func (m AppModel) chatView(h int) string {
	if !m.splitVisible() || h < 3 {
		return m.chat.shrunk(h).View()
	}
	left := m.chat.shrunk(h - 1)
	right := m.reference.chat.shrunk(h - 1)
	lw, rw := left.width, right.width
	title := graphHeaderStyle.Render(padRight(" Conversation", lw)) + graphBarStyle.Render("│") + graphHotStyle.Render(padRight(" Reference · "+m.reference.name, rw))
	leftRows, rightRows := strings.Split(left.View(), "\n"), strings.Split(right.View(), "\n")
	rows := []string{title}
	for i := 0; i < h-1; i++ {
		a, b := "", ""
		if i < len(leftRows) {
			a = leftRows[i]
		}
		if i < len(rightRows) {
			b = rightRows[i]
		}
		rows = append(rows, padRight(a, lw)+graphBarStyle.Render("│")+fitWidth(b, rw))
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}

func (m *AppModel) scrollReference(key string) {
	k := tea.KeyPgDown
	if strings.HasSuffix(key, "up") {
		k = tea.KeyPgUp
	}
	m.reference.chat, _ = m.reference.chat.Update(tea.KeyMsg{Type: k})
}

func (m AppModel) referenceView() string {
	rows := strings.Split(m.reference.chat.View(), "\n")
	return m.panelRows(" Reference · "+m.reference.name, rows, 0, "↑↓ scroll|PgUp/Dn page|Esc return")
}
