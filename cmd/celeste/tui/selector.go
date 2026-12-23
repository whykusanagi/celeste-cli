// Package tui provides the interactive selector component.
package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// SelectorItem represents an item in the selector.
type SelectorItem struct {
	ID          string // Model ID or config name
	DisplayName string // Human-readable name
	Description string // Additional info
	Badge       string // Optional badge (✓ for tool support, etc.)
}

// SelectorModel is a Bubble Tea component for arrow-key navigation.
type SelectorModel struct {
	title      string
	items      []SelectorItem
	selected   int    // Currently selected index
	offset     int    // Scroll offset for large lists
	height     int    // Visible height
	width      int    // Component width
	active     bool   // Whether selector is active
	confirmed  bool   // Whether user pressed Enter
	cancelled  bool   // Whether user pressed Escape
	footerText string // Footer instructions
}

// NewSelectorModel creates a new selector component.
func NewSelectorModel(title string, items []SelectorItem) SelectorModel {
	return SelectorModel{
		title:      title,
		items:      items,
		selected:   0,
		offset:     0,
		height:     10, // Default visible items
		width:      80,
		active:     true,
		footerText: "Esc cancel · ↑↓ navigate · Enter select",
	}
}

// SelectorResultMsg is sent when the selector completes.
type SelectorResultMsg struct {
	Selected  *SelectorItem // nil if cancelled
	Cancelled bool
}

// Init implements tea.Model.
func (m SelectorModel) Init() tea.Cmd {
	return nil
}

// Update implements tea.Model.
func (m SelectorModel) Update(msg tea.Msg) (SelectorModel, tea.Cmd) {
	if !m.active {
		return m, nil
	}

	switch msg := msg.(type) {
	case tea.KeyMsg:
		key := keyName(msg)
		if len(m.items) == 0 && key != "esc" && key != "ctrl+c" && key != "q" {
			return m, nil
		}
		switch key {
		case "up", "k":
			if m.selected > 0 {
				m.selected--
				// Scroll up if needed
				if m.selected < m.offset {
					m.offset = m.selected
				}
			}

		case "down", "j":
			if m.selected < len(m.items)-1 {
				m.selected++
				// Scroll down if needed
				if m.selected >= m.offset+m.height {
					m.offset = m.selected - m.height + 1
				}
			}

		case "pgup":
			// Jump up by page
			m.selected -= m.height
			if m.selected < 0 {
				m.selected = 0
			}
			m.offset = m.selected

		case "pgdown":
			// Jump down by page
			m.selected += m.height
			if m.selected >= len(m.items) {
				m.selected = len(m.items) - 1
			}
			// Adjust offset
			if m.selected >= m.offset+m.height {
				m.offset = m.selected - m.height + 1
			}

		case "home", "g":
			// Jump to top
			m.selected = 0
			m.offset = 0

		case "end", "G":
			// Jump to bottom
			m.selected = len(m.items) - 1
			m.offset = m.selected - m.height + 1
			if m.offset < 0 {
				m.offset = 0
			}

		case "enter":
			if m.selected < 0 || m.selected >= len(m.items) {
				return m, nil
			}
			// Confirm selection
			m.confirmed = true
			m.active = false
			return m, func() tea.Msg {
				return SelectorResultMsg{Selected: &m.items[m.selected]}
			}

		case "esc", "q", "ctrl+c":
			// Cancel selection
			m.cancelled = true
			m.active = false
			return m, func() tea.Msg {
				return SelectorResultMsg{
					Selected:  nil,
					Cancelled: true,
				}
			}
		}
	}

	return m, nil
}

// View implements tea.Model.
func (m SelectorModel) View() string {
	if !m.active && !m.confirmed && !m.cancelled {
		return ""
	}

	var b strings.Builder

	// Styles
	titleStyle := lipgloss.NewStyle().
		Bold(true).
		Foreground(ColorAccent)

	selectedStyle := lipgloss.NewStyle().
		Foreground(ColorAccentGlow).
		Background(lipgloss.Color("#3a1f3a")).
		Bold(true)

	itemStyle := lipgloss.NewStyle().
		Foreground(ColorPurpleNeon)

	badgeStyle := lipgloss.NewStyle().
		Foreground(ColorCyan)

	descStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#888888")).
		Faint(true)

	footerStyle := lipgloss.NewStyle().
		Foreground(ColorCyan).
		Italic(true)

	if len(m.items) == 0 {
		return fitWidth(footerStyle.Render("Esc cancel · No models available"), m.width)
	}
	// Keep the selection and exit visible after resize, even when a
	// provider returns long descriptions or hundreds of models.
	count := fmt.Sprintf("  %d/%d", m.selected+1, len(m.items))
	b.WriteString(titleStyle.Render(termsafe.Line(m.title) + count))
	b.WriteString("\n")
	visibleEnd := min(len(m.items), m.offset+m.height)
	// Render visible items
	for i := m.offset; i < visibleEnd; i++ {
		item := m.items[i]
		cursor := "  "
		if i == m.selected {
			cursor = "▶ "
		}

		// Format: [cursor] [name] [badge] [description]
		// Names, badges and descriptions can come from a provider's model
		// list: escaped before they are styled.
		line := fmt.Sprintf("%s%s", cursor, termsafe.Line(item.DisplayName))
		if item.Badge != "" {
			line += " " + badgeStyle.Render(termsafe.Line(item.Badge))
		}
		if item.Description != "" {
			line += " " + descStyle.Render("- "+termsafe.Line(item.Description))
		}

		if i == m.selected {
			b.WriteString(selectedStyle.Render(line))
		} else {
			b.WriteString(itemStyle.Render(line))
		}
		b.WriteString("\n")
	}

	b.WriteString(footerStyle.Render(m.footerText))
	return fitWidth(b.String(), m.width)
}

// SetHeight sets the visible height of the selector.
func (m SelectorModel) SetHeight(height int) SelectorModel {
	m.height = max(1, height)
	m.offset = max(0, min(m.selected, max(m.offset, m.selected-m.height+1)))
	return m
}

// SetWidth sets the width of the selector.
func (m SelectorModel) SetWidth(width int) SelectorModel {
	m.width = max(1, width)
	return m
}
