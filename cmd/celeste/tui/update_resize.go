package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func (m *AppModel) resize(msg tea.WindowSizeMsg) {
	m.width = msg.Width
	m.height = msg.Height
	m.ready = true

	// Calculate component heights - RPG menu layout
	headerHeight := 1
	inputHeight := 3  // 1 border + 1 text + 1 typeahead hint line
	skillsHeight := 1 // collapsed skills panel: active-skill signal only (usually empty)
	statusHeight := 1
	statusLineHeight := 1 // segmented status line
	hintsHeight := 1      // contextual key hints
	chatHeight := m.height - headerHeight - inputHeight - skillsHeight - statusHeight - statusLineHeight - hintsHeight

	// Ensure minimum chat height on very short terminals.
	if chatHeight < 5 {
		chatHeight = 5
	}

	// Update component sizes
	m.header = m.header.SetWidth(m.width)
	m.sizeChats(chatHeight)
	m.input = m.input.SetWidth(m.width)
	m.skills = m.skills.SetSize(m.width, skillsHeight)
	m.status = m.status.SetWidth(m.width)
	m.statusLine = m.statusLine.SetWidth(m.width)

	// Resize new components
	if m.selectorActive {
		m.selector = m.selector.SetWidth(m.width).SetHeight(m.height - 2)
	}
	if m.sessionPanel != nil {
		*m.sessionPanel = m.sessionPanel.SetWidth(m.width).SetHeight(m.height)
	}
	m.toolProgress.SetSize(m.width, 0)
	m.contextBar.SetSize(m.width, 0)
	m.permissionPrompt.SetSize(m.width, m.height)
	// The ask modal may take what is left after the fixed rows and a
	// few rows of chat (or split panel), so a tall question scrolls
	// inside it instead of running off the top of the screen.
	m.askPrompt.SetSize(m.width, max(m.height-askReservedRows, 4))
	m.mcpPanel.SetSize(m.width, m.height)

	// Resize split panel if active: available height = total minus header/status/input
	if m.splitPanel != nil {
		panelH, _ := m.splitPanelRows(lipgloss.Height(m.header.View()), lipgloss.Height(m.status.View())+lipgloss.Height(m.input.View()), nil)
		m.splitPanel.Resize(m.width, panelH)
	}

}
