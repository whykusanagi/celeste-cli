package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// Inspectors occupy the reference column only while open. Neither pane
// shares a cursor with the composer or the pinned conversation.
func (m AppModel) reviewWidth() int {
	if m.width < 120 || m.height < 28 || !m.canShowPanel() || m.changes == nil && !m.inspector.open {
		return 0
	}
	return min(54, max(40, m.width/3))
}

// Reflow on a layout transition, never on streaming frames or scroll events.
func (m *AppModel) syncReviewLayout() {
	w := m.reviewWidth()
	if w > 0 {
		if m.feedHeight == 0 || m.chat.width != m.width-w-1 || m.chat.height != m.height-2 {
			m.feedHeight = max(1, m.height-8)
			m.chat = m.chat.SetSize(m.width-w-1, m.height-2)
			if !m.chat.userScrolled {
				m.chat.viewport.GotoBottom()
			}
		}
	} else if m.feedHeight > 0 {
		m.feedFocus = false
		m.sizeChats(m.feedHeight)
		m.feedHeight = 0
	}
}

func (m AppModel) reviewView() string {
	w := m.reviewWidth()
	panel := func(width, height int) string {
		if m.inspector.open {
			return m.inspector.render(width, height)
		}
		m.width, m.height = width, height
		return m.changeView()
	}
	if w == 0 {
		return panel(m.width, m.height)
	}
	left := m.width - w - 1
	title := func(s string, n int, focus bool) string {
		style := graphHeaderStyle
		if focus {
			return graphCursorStyle.Render(padRight(chrome(" › ")+s, n))
		}
		return style.Render(padRight("   "+s, n))
	}
	name := "Checks"
	if m.changes != nil {
		name = "Changes"
		if m.changes.kind == "impact" {
			name = "Impact"
		}
	}
	divider := graphBarStyle.Render(chrome("│"))
	rows := []string{title("Conversation", left, m.feedFocus) + divider + title(name+chrome("  ·  Tab focus"), w, !m.feedFocus)}
	feed := strings.Split(m.chat.View(), "\n")
	side := strings.Split(panel(w, m.height-1), "\n")
	footer := chrome(" Esc return   ·   Tab focus   ·   ↑↓ scroll")
	if draft := m.input.Value(); draft != "" {
		footer = " Draft  " + termsafe.Line(draft)
	}
	for i := 0; i < m.height-1; i++ {
		a, b := "", ""
		if i < len(feed) {
			a = feed[i]
		}
		if i == m.height-2 {
			a = graphKeyStyle.Render(fitRow(footer, left))
		}
		if i < len(side) {
			b = side[i]
		}
		rows = append(rows, padRight(a, left)+divider+padRight(b, w))
	}
	return lipgloss.JoinVertical(lipgloss.Left, rows...)
}
