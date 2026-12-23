package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/collections"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// CollectionsModel is the TUI model for collections management
type CollectionsModel struct {
	collections   []collections.Collection
	activeIDs     map[string]bool
	cursor        int
	loading       bool
	request       uint64
	notice        string
	manager       *collections.Manager
	width, height int
	err           error
}

// NewCollectionsModel creates a new collections model
func NewCollectionsModel(manager *collections.Manager) CollectionsModel {
	return CollectionsModel{
		manager:   manager,
		activeIDs: make(map[string]bool),
		width:     80,
		height:    24,
	}
}

// Init initializes the model
func (m CollectionsModel) Init() tea.Cmd {
	return m.loadCollections
}

// A slow result from a previous visit must not replace a newer list or
// prune active IDs using an obsolete response.
func (m *CollectionsModel) reload() tea.Cmd {
	m.loading = true
	m.request++
	return m.Init()
}

func (m CollectionsModel) loadCollections() tea.Msg {
	cols, err := m.manager.ListCollections()
	return collectionsLoadedMsg{collections: cols, err: err, request: m.request}
}

type collectionsLoadedMsg struct {
	collections []collections.Collection
	err         error
	request     uint64
}

// persist leaves the displayed selection unchanged on failure.
func (m *CollectionsModel) persist(ids []string, enabled bool) {
	if err := m.manager.SaveEnabled(ids, enabled); err != nil {
		m.notice = "Could not save collections"
		LogInfo("Error saving collections: " + termsafe.Line(err.Error()))
		return
	}
	m.notice = ""
	m.activeIDs = m.manager.GetActiveCollectionIDs()
}

func (m CollectionsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		if msg.Paste || isTextBurst(msg) || m.loading || m.err != nil || len(m.collections) == 0 {
			return m, nil
		}
		switch msg.String() {
		case " ":
			col := m.collections[m.cursor]
			if pickerFits(m.width, m.height, termsafe.Line(col.Name)) && col.ID != "" {
				m.persist([]string{col.ID}, !m.activeIDs[col.ID])
			}
		default:
			m.cursor = pickerMove(msg.String(), m.cursor, len(m.collections), max(1, m.height-pickerReserved))
		}
	case collectionsLoadedMsg:
		if msg.request != m.request {
			return m, nil
		}
		m.loading = false
		m.err, m.collections = msg.err, msg.collections
		m.cursor, m.notice = 0, ""
		if m.err != nil {
			return m, nil
		}
		m.activeIDs = m.manager.GetActiveCollectionIDs()
		// Reconcile only a successful nonempty response, in one profile write.
		if len(m.collections) > 0 {
			valid := make(map[string]bool, len(m.collections))
			for _, col := range m.collections {
				valid[col.ID] = true
			}
			var stale []string
			for id := range m.activeIDs {
				if !valid[id] {
					stale = append(stale, id)
				}
			}
			if len(stale) > 0 {
				m.persist(stale, false)
			}
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	}
	return m, nil
}

// Preserve the provider's order across a toggle. Render and navigate
// the same slice, so the row under the cursor never changes groups.
func (m CollectionsModel) View() string {
	w, h := m.width, m.height
	if w < 32 || h <= pickerReserved {
		return fitWidth(chrome("Esc back · resize to 32×10"), w)
	}
	count := len(m.collections)
	if m.loading || m.err != nil || count == 0 {
		message := "No collections found"
		if m.loading {
			message = chrome("Loading collections…")
		} else if m.err != nil {
			message = chrome("Error loading collections · ") + termsafe.Line(m.err.Error())
		}
		rows := []string{panelHeading("Collections", "", w), "", "  " + panelMuted.Render(message)}
		return pickerBody(rows, h, w, "", "", "", "Esc back")
	}
	rows := []string{panelHeading("Collections", fmt.Sprintf("%d / %d", m.cursor+1, count), w)}
	columns := func(name, docs, state string) string { return padRight(name, w-24) + " " + padRight(docs, 10) + state }
	rows = append(rows, panelMuted.Render("   "+columns("Name", "Docs", "Status")))
	start, end := pickerWindow(m.cursor, count, h)
	name, detail := "", ""
	for i := start; i < end; i++ {
		col := m.collections[i]
		n := termsafe.Line(col.Name)
		docs := fmt.Sprint(col.DocumentCount)
		state := "inactive"
		if m.activeIDs[col.ID] {
			state = "active"
		}
		if i == m.cursor {
			rows = append(rows, panelFocus(columns(n, docs, state), w))
			name = n
			detail = state + chrome(" · ") + termsafe.Line(col.ID)
		} else {
			if m.activeIDs[col.ID] {
				state = panelKey.Render(state)
			}
			rows = append(rows, "   "+columns(panelMuted.Render(n), docs, state))
		}
	}
	hints := "↑↓ move|Space toggle|Esc back"
	if w < 40 {
		hints = "Space toggle|Esc back"
	}
	return pickerBody(rows, h, w, name, detail, m.notice, hints)
}
