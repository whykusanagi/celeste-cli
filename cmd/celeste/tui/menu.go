package tui

import (
	"fmt"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// MenuModel is the TUI model for interactive command menu
type MenuModel struct {
	cursor        int
	searching     bool
	filter        []rune
	width, height int
}

// MenuItem represents a command in the menu
type MenuItem struct {
	Name        string
	Description string
}

// menuItems are the commands /menu offers. Selecting one sends "/<name>"
// with no arguments, so each must do something useful bare; exit quits
// (TestMenuListsKnownAnd20Commands). One keypress sends it with no
// confirmation, so nothing here changes files or takes back chat: /undo
// and /rewind stay out. Keep the default list within 24 rows.
var menuItems = []MenuItem{
	{"help", "Show available commands"},
	{"clear", "Clear chat history"},
	{"session", "Pick a saved session"},
	{"plan", "Plan with read-only tools"},
	{"diff", "Review changes in this session"},
	{"run", "Open a managed run"},
	{"shell", "Choose the session shell"},
	{"budget", "Review the turn limit"},
	{"fork", "Copy this session"},
	{"compact", "Summarize older turns"},
	{"handoff", "Start from a summary"},
	{"context", "Inspect token usage"},
	{"costs", "Show session costs"},
	{"memories", "Manage project memories"},
	{"grimoire", "Show the project grimoire"},
	{"index", "Inspect the code graph index"},
	{"tools", "Browse available tools"},
	{"mcp", "Show MCP servers and tools"},
	{"persona", "Personality sliders"},
	{"exit", "Exit the application"},
}

// NewMenuModel creates a new menu model
func NewMenuModel() MenuModel {
	return MenuModel{}
}

// Init initializes the model
func (m MenuModel) Init() tea.Cmd {
	return nil
}

func (m MenuModel) matches() []MenuItem {
	query := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(string(m.filter))), "/")
	if query == "" {
		return menuItems
	}
	// Search adds the read-only browser without exposing commands that
	// cannot safely run with a single Enter or growing the default page.
	var rows []MenuItem
	if strings.Contains("graph", query) {
		rows = append(rows, MenuItem{"graph", "Explore the code graph"})
	}
	for _, item := range menuItems {
		if strings.Contains(strings.ToLower(item.Name+" "+item.Description), query) {
			rows = append(rows, item)
		}
	}
	return rows
}

func (m MenuModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = k.Width, k.Height
	case tea.KeyMsg:
		if k.Paste {
			return m, nil
		}
		if m.searching {
			switch k.Type {
			case tea.KeyEsc:
				m.filter, m.searching, m.cursor = nil, false, 0
				return m, nil
			case tea.KeyBackspace:
				if len(m.filter) > 0 {
					m.filter = m.filter[:len(m.filter)-1]
					m.cursor = 0
				}
				return m, nil
			case tea.KeyRunes, tea.KeySpace:
				chars := k.Runes
				if k.Type == tea.KeySpace {
					chars = []rune{' '}
				}
				for _, r := range chars {
					if unicode.IsPrint(r) && len(m.filter) < 64 {
						m.filter = append(m.filter, r)
					}
				}
				m.cursor = 0
				return m, nil
			}
		}
		rows := m.matches()
		switch keyName(k) {
		case "/":
			m.searching = true
			m.cursor = 0
		case "up", "k":
			m.cursor = max(m.cursor-1, 0)
		case "down", "j":
			if m.cursor+1 < len(rows) {
				m.cursor++
			}
		case "enter", " ":
			if m.cursor < len(rows) {
				name := rows[m.cursor].Name
				return m, func() tea.Msg { return menuItemSelectedMsg{command: name} }
			}
		}
	}
	return m, nil
}

type menuItemSelectedMsg struct{ command string }

func (m MenuModel) View() string {
	w, h := m.width, m.height
	if w <= 0 {
		w = 80
	}
	if h <= 0 {
		h = 24
	}
	rows := m.matches()
	detail := fmt.Sprintf("%d / %d", min(len(rows), m.cursor+1), len(rows))
	title := "Commands"
	hint := "/ search|↑↓ move|Enter select|Esc back"
	if m.searching {
		title = "Command search"
		hint = "↑↓ move|Enter open|Esc clear"
	}
	// Keep the active row visible even in very short terminals.
	var lines []string
	if h >= 5 {
		lines = append(lines, strings.Split(panelHeading(title, detail, w), "\n")...)
	}
	if m.searching && h >= 3 {
		cursor := "▏"
		if asciiMode() {
			cursor = "|"
		}
		lines = append(lines, fitWidth(panelMuted.Render("  Find   ")+
			panelLabel.Render(elideLeft(string(m.filter), w-10))+panelAccent.Render(cursor), w))
	}
	var footer []string
	if h >= 2 {
		if h >= 6 {
			footer = append(footer, panelRule(w))
		}
		footer = append(footer, panelKeys(hint, w))
	}
	if h-len(lines)-len(footer) > max(1, len(rows)) {
		lines = append(lines, "")
	}
	count := h - len(lines) - len(footer)
	first := max(0, min(m.cursor-count/2, len(rows)-count))
	if len(rows) == 0 {
		lines = append(lines, fitWidth(panelMuted.Render("  No matches"), w))
	}
	for i := first; i < min(len(rows), first+count); i++ {
		item := rows[i]
		name := padRight("/"+item.Name, 13)
		if i == m.cursor {
			lines = append(lines, panelFocus(name+item.Description, w))
		} else {
			lines = append(lines, fitWidth("   "+graphHotStyle.Render(name)+panelMuted.Render(item.Description), w))
		}
	}
	for len(lines) < h-len(footer) {
		lines = append(lines, "")
	}
	return strings.Join(append(lines, footer...), "\n")
}
