package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/memories"
)

// MemoryManagerModel is the interactive TUI for managing project memories.
type MemoryManagerModel struct {
	store     *memories.Store
	memories  []*memories.Memory
	cursor    int
	scroll    int
	width     int
	height    int
	confirmed int // index pending delete confirmation (-1 = none)
	expanded  int // index of fully expanded memory (-1 = none)
	message   string
	purge     map[*memories.Memory]bool // exact entries shown in the purge count
	pickAt    time.Time
	offset    int // expanded content, in terminal rows
}

// NewMemoryManagerModel creates a memory manager for the current project.
func NewMemoryManagerModel(workspace string) MemoryManagerModel {
	store := memories.NewStore(workspace)
	mems, err := store.List()
	var message string
	if err != nil {
		message = "Cannot load memories · " + termsafe.Line(err.Error())
	}

	// Sort: stale first, then by type, then by name
	sort.Slice(mems, func(i, j int) bool {
		iDays, _ := memories.CheckStaleness(mems[i])
		jDays, _ := memories.CheckStaleness(mems[j])
		if iDays != jDays {
			return iDays > jDays // oldest first
		}
		if mems[i].Type != mems[j].Type {
			return mems[i].Type < mems[j].Type
		}
		return mems[i].Name < mems[j].Name
	})

	return MemoryManagerModel{
		store:     store,
		message:   message,
		memories:  mems,
		confirmed: -1,
		expanded:  -1,
	}
}

func (m MemoryManagerModel) Init() tea.Cmd {
	return nil
}

func (m MemoryManagerModel) confirming() bool {
	return m.confirmed >= 0 || len(m.purge) > 0
}

func (m *MemoryManagerModel) cancelConfirmation() {
	m.confirmed = -1
	m.purge = nil
	m.message = ""
}

// Keep the selection on screen after resize, deletion and partial purge.
func (m *MemoryManagerModel) clamp() {
	last := len(m.memories) - 1
	m.cursor = max(0, min(m.cursor, last))
	visible := m.maxVisible()
	m.scroll = max(0, m.cursor-visible+1, min(m.scroll, m.cursor, last-visible+1))
}

func (m *MemoryManagerModel) remove() {
	kept := make([]*memories.Memory, 0, len(m.memories))
	removed, failed := 0, 0
	for i, mem := range m.memories {
		if i == m.confirmed || m.purge[mem] {
			if err := m.store.Delete(mem.Name); err == nil {
				removed++
				continue
			}
			failed++
		}
		kept = append(kept, mem)
	}
	m.memories = kept
	m.cancelConfirmation()
	m.expanded, m.offset = -1, 0
	m.clamp()
	m.message = fmt.Sprintf("Deleted %d", removed)
	if failed > 0 {
		m.message += fmt.Sprintf(" · Could not delete %d", failed)
	}
}

func (m MemoryManagerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clamp()
	case tea.KeyMsg:
		m.clamp()
		key := keyName(msg)
		if m.confirming() {
			deleteOne := (key == "d" || key == "D") && m.confirmed == m.cursor && m.cursor < len(m.memories)
			purge := (key == "p" || key == "P") && len(m.purge) > 0
			if (deleteOne || purge) && !inBurst(m.pickAt) && pickerCanConfirm(m.width, m.height) {
				m.remove()
				return m, nil
			}
			m.cancelConfirmation()
			if key != "up" && key != "down" && key != "j" && key != "k" {
				return m, nil
			}
		}
		if len(m.memories) == 0 {
			return m, nil
		}
		m.message = ""
		switch key {
		case "up", "k", "down", "j":
			if key == "up" || key == "k" {
				m.cursor--
			} else {
				m.cursor++
			}
			m.expanded, m.offset = -1, 0
			m.clamp()
		case "enter", " ":
			m.offset = 0
			if m.expanded == m.cursor {
				m.expanded = -1
			} else {
				m.expanded = m.cursor
			}
		case "pgup", "pgdown":
			if m.expanded == m.cursor {
				lines, rows := m.content()
				if key == "pgup" {
					m.offset -= rows
				} else {
					m.offset += rows
				}
				m.offset = max(0, min(m.offset, len(lines)-rows))
			}
		case "d", "D", "p", "P":
			if !pickerCanConfirm(m.width, m.height) {
				m.message = "Enlarge terminal to delete."
				break
			}
			m.pickAt = keyClock()
			if key == "d" || key == "D" {
				m.confirmed = m.cursor
			} else {
				m.purge = make(map[*memories.Memory]bool)
				for _, mem := range m.memories {
					if days, _ := memories.CheckStaleness(mem); days > 30 {
						m.purge[mem] = true
					}
				}
				if len(m.purge) == 0 {
					m.message = "No memories older than 30 days."
				}
			}
		}
	}
	return m, nil
}

func (m MemoryManagerModel) maxVisible() int {
	_, h := pickerSize(m.width, m.height)
	// Heading, selected item's details, decision slot and footer.
	return max(1, h-9)
}

func (m MemoryManagerModel) content() ([]string, int) {
	w, h := pickerSize(m.width, m.height)
	text := strings.ReplaceAll(termsafe.Text(m.memories[m.cursor].Content), "\t", "    ")
	return strings.Split(ansi.Wrap(text, max(1, w-4), ""), "\n"), max(1, h-9)
}

func memoryDetail(mem *memories.Memory, w int) string {
	kind := map[string]string{"project": "Project", "feedback": "Feedback", "reference": "Reference", "user": "User"}[mem.Type]
	if kind == "" {
		kind = "Memory"
	}
	age := ""
	if days, warning := memories.CheckStaleness(mem); days > 0 {
		age = fmt.Sprintf(" · %dd", days)
		if warning != "" {
			age += " stale"
		}
	}
	label := lipgloss.NewStyle().Foreground(ColorPurpleNeon).Render(kind + age)
	return fitWidth("  "+label+"   "+panelMuted.Render(termsafe.Line(collapseSpace(mem.Description))), w)
}

func (m MemoryManagerModel) View() string {
	w, h := pickerSize(m.width, m.height)
	m.clamp()
	lines := []string{}
	detail := ""
	keys := "Esc back|↑↓ move|Enter view|D delete|P purge"
	if w < 55 {
		keys = "Esc back|Enter view|D delete|P purge"
	}
	switch {
	case len(m.memories) == 0:
		keys = "Esc back"
		if m.message == "" {
			lines = []string{"  No memories saved for this project."}
			if w >= 62 {
				lines = append(lines, "  Celeste will save memories automatically during conversation.")
			}
			lines = append(lines, `  Or use: celeste remember "<text>"`)
		}
	default:
		detail = fmt.Sprintf("%d / %d", m.cursor+1, len(m.memories))
		mem := m.memories[m.cursor]
		if m.expanded == m.cursor || m.confirmed == m.cursor {
			lines = append(lines, panelFocus(mem.Name, w), "", memoryDetail(mem, w), "")
			content, rows := m.content()
			start := max(0, min(m.offset, len(content)-rows))
			for _, line := range content[start:min(len(content), start+rows)] {
				lines = append(lines, "  "+panelLabel.Render(line))
			}
			keys = "Esc back|Enter list|PgUp/Dn read|D delete"
		} else {
			end := min(m.scroll+m.maxVisible(), len(m.memories))
			for i := m.scroll; i < end; i++ {
				item := m.memories[i]
				if i == m.cursor {
					lines = append(lines, panelFocus(item.Name, w))
					continue
				}
				name := fitRow(termsafe.Line(item.Name), max(1, w/2))
				desc := fitRow(termsafe.Line(collapseSpace(item.Description)), w-lipgloss.Width(name)-7)
				lines = append(lines, "   "+panelLabel.Render(name)+"  "+panelMuted.Render(desc))
			}
			lines = append(lines, "", memoryDetail(mem, w), "", "  "+panelLabel.Render(fitRow(termsafe.Text(mem.Content), w-4)))
		}
		if m.confirmed == m.cursor {
			m.message = "Delete " + fitWidth(termsafe.Line(mem.Name), w-12) + "?"
			keys = "Esc cancel|D confirm deletion"
		} else if len(m.purge) > 0 {
			m.message = fmt.Sprintf("Purge %d older than 30 days?", len(m.purge))
			keys = "Esc cancel|P confirm purge"
		}
	}
	return pickerView("Memories", detail, lines, m.message, keys, w, h)
}
