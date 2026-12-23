// Session picker panel — browsable list of saved sessions.
// Replaces the text-dump /session list with an interactive UI.
package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// SessionEntry is a display-ready session summary.
type SessionEntry struct {
	ID           string
	Name         string // set by /session rename, /fork and the first prompt
	Preview      string // first user message, truncated
	MessageCount int
	CreatedAt    time.Time
	UpdatedAt    time.Time
	ThisProject  bool // ran in the chat's project (2.0 W4 ruling 2)
}

// SessionPanelModel is the interactive session picker.
type SessionPanelModel struct {
	entries  []SessionEntry
	cursor   int
	width    int
	height   int
	selected string // ID of selected session (empty = none)
	pending  string // ID awaiting confirmation
	pickAt   time.Time
	deleted  string // confirmed request, applied by the parent
	current  string // ID of the chat's own session: marked, never deleted
	notice   string // shown above the key hints until the next key
	err      error
}

// NewSessionPanelModel loads sessions and creates the picker; workDir's
// project's sessions come first.
func NewSessionPanelModel(workDir string) SessionPanelModel {
	m := SessionPanelModel{}
	m.loadSessions(workDir)
	return m
}

func (m *SessionPanelModel) loadSessions(workDir string) {
	mgr := config.NewSessionManager()
	sessions, err := mgr.List()
	if err != nil {
		m.err = err
		return
	}

	mine, others := config.SortForWorkspace(sessions, workDir)
	sessions = append(mine, others...)
	// Every session /session list shows, the ones with no messages yet
	// included (a fresh fork, a new chat), so the two never disagree.
	m.entries = make([]SessionEntry, 0, len(sessions))
	for i := range sessions {
		s := &sessions[i]

		entry := SessionEntry{
			ID:           s.ID,
			Name:         s.Name,
			MessageCount: len(s.Messages),
			CreatedAt:    s.CreatedAt,
			UpdatedAt:    s.UpdatedAt,
			ThisProject:  i < len(mine),
		}

		// Extract first user message as preview
		for _, msg := range s.Messages {
			if msg.Role == "user" && strings.TrimSpace(msg.Content) != "" {
				entry.Preview = strings.Join(strings.Fields(msg.Content), " ")
				break
			}
		}
		if entry.Preview == "" {
			if len(s.Messages) == 0 {
				entry.Preview = "(no messages yet)"
			} else {
				entry.Preview = "(no user messages)"
			}
		}

		m.entries = append(m.entries, entry)
	}

}

// SetWidth updates the panel width.
func (m SessionPanelModel) SetWidth(w int) SessionPanelModel {
	m.width = w
	return m
}

// SetHeight updates the panel height.
func (m SessionPanelModel) SetHeight(h int) SessionPanelModel {
	m.height = h
	return m
}

// WithCurrent marks id as the chat's own session: its row says (current)
// and d or Backspace on it deletes nothing.
func (m SessionPanelModel) WithCurrent(id string) SessionPanelModel {
	m.current = id
	return m
}

// Selected returns the ID of the session the user chose (empty if none).
func (m SessionPanelModel) Selected() string { return m.selected }

// Deleted returns the ID of a session the user confirmed deleting (empty if none).
func (m SessionPanelModel) Deleted() string { return m.deleted }

// Update handles input for the session picker. A second, separate keypress is
// required to delete a saved session. Moving focus cancels the question.
func (m SessionPanelModel) Update(msg tea.Msg) (SessionPanelModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyMsg:
		m.notice = ""
		key := keyName(msg)
		if m.pending != "" {
			id := m.pending
			m.pending = ""
			switch key {
			case "d", "D":
				if !inBurst(m.pickAt) && m.cursor >= 0 && m.cursor < len(m.entries) && m.entries[m.cursor].ID == id && id != m.current && pickerCanConfirm(m.width, m.height) {
					m.deleted = id
				}
				return m, nil
			case "up", "down", "j", "k", "pgup", "pgdown":
			default:
				return m, nil
			}
		}
		switch key {
		case "up", "k":
			m.cursor--
		case "down", "j":
			m.cursor++
		case "pgup":
			m.cursor -= m.pageSize()
		case "pgdown":
			m.cursor += m.pageSize()
		case "enter":
			if len(m.entries) > 0 {
				m.selected = m.entries[m.cursor].ID
			}
		case "d", "D", "delete":
			if len(m.entries) == 0 {
				break
			}
			id := m.entries[m.cursor].ID
			switch {
			case id == m.current:
				m.notice = "Cannot delete the current session."
			case !pickerCanConfirm(m.width, m.height):
				m.notice = "Enlarge terminal to delete."
			default:
				m.pending = id
				m.pickAt = keyClock()
			}
		}
		m.cursor = max(0, min(m.cursor, len(m.entries)-1))
	}
	return m, nil
}

// Remove the displayed row only after the session store has confirmed deletion.
func (m *SessionPanelModel) finishDelete(err error) {
	id := m.deleted
	m.deleted = ""
	if err != nil {
		m.notice = "Could not delete session · " + termsafe.Line(err.Error())
		return
	}
	if m.cursor >= 0 && m.cursor < len(m.entries) && m.entries[m.cursor].ID == id {
		m.entries = slices.Delete(m.entries, m.cursor, m.cursor+1)
		m.cursor = max(0, min(m.cursor, len(m.entries)-1))
	}
}

const sessionRowsPerEntry = 2
const sessionChromeRows = 5 // title and rule, decision or notice, rule and keys

func (m SessionPanelModel) pageSize() int {
	if m.height <= 0 {
		return 10
	}
	return max((m.height-sessionChromeRows)/sessionRowsPerEntry, 1)
}

func (e SessionEntry) title() string {
	title := e.Name
	if title == "" {
		title = e.Preview
	} else if e.MessageCount > 0 && e.Preview != "" && title != e.Preview {
		title += " · " + e.Preview
	}
	if title == "" {
		title = e.ID
	}
	return termsafe.Line(collapseSpace(title))
}

func (m SessionPanelModel) View() string {
	w, h := pickerSize(m.width, m.height)
	detail := ""
	keys := "Esc close|↑↓ move|Enter resume|D delete"
	if w >= 66 {
		keys += "|PgUp/Dn page"
	}
	lines := []string{}
	switch {
	case m.err != nil:
		lines = append(lines, "  Error loading sessions · "+termsafe.Line(m.err.Error()))
		keys = "Esc close"
	case len(m.entries) == 0:
		lines = append(lines, "  No saved sessions.")
		keys = "Esc close"
	default:
		detail = fmt.Sprintf("%d / %d", m.cursor+1, len(m.entries))
		start := max(0, m.cursor-m.pageSize()+1)
		end := min(len(m.entries), start+m.pageSize())
		for i := start; i < end; i++ {
			e := m.entries[i]
			title := e.title()
			if m.current != "" && e.ID == m.current {
				title = "(current) " + title
			}
			if i == m.cursor {
				lines = append(lines, panelFocus(title, w))
			} else {
				lines = append(lines, "   "+panelLabel.Render(fitRow(title, w-4)))
			}
			// Keep the full ID for /session resume before any optional detail.
			meta := fmt.Sprintf("   %s  %d msgs  %s", termsafe.Line(e.ID), e.MessageCount, formatAge(e.UpdatedAt))
			if e.ThisProject {
				if w < 58 {
					meta = fmt.Sprintf("   %s  %d msgs  this project", termsafe.Line(e.ID), e.MessageCount)
				} else {
					meta += "  this project"
				}
			}
			lines = append(lines, panelMuted.Render(fitWidth(meta, w)))
		}
		if m.pending != "" {
			m.notice = "Delete “" + fitWidth(m.entries[m.cursor].title(), w-15) + "”?"
			keys = "Esc cancel|D confirm deletion"
		}
	}
	return pickerView(fmt.Sprintf("Sessions (%d)", len(m.entries)), detail, lines, m.notice, keys, w, h)
}

func formatAge(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "yesterday"
		}
		if days < 7 {
			return fmt.Sprintf("%dd ago", days)
		}
		return t.Format("Jan 2")
	}
}
