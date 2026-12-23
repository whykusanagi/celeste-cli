// Package tui provides the Bubble Tea-based terminal UI for Celeste CLI.
// This file contains the MCP server status panel, accessed via /mcp command.
package tui

import (
	"context"
	"fmt"
	"maps"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/mcp"
)

// MCPPanelModel displays MCP server connection status and tool counts, and
// dispatches runtime connect/disconnect/toggle actions.
type MCPPanelModel struct {
	active  bool
	servers []MCPServerInfo
	cursor  int
	width   int
	height  int

	manager  *mcp.Manager
	configs  map[string]mcp.ServerConfig // discovered server configs, keyed by name
	toggling bool                        // serialize config writes, including different rows in one file

	approval MCPApproval // nil: no server needs approval
	// confirm is the server whose approval waits for a y (#411); "" when
	// no confirmation is showing. confirmText describes it.
	confirm       string
	confirmText   string
	confirmOffset int
	notice        string
}

// MCPApproval reports and records the approval of a workspace MCP server
// for the /mcp panel, in the same trust store the chat's launch prompt and
// `celeste mcp trust` use.
type MCPApproval interface {
	// State is "approved", "declined" or "pending" for a workspace
	// server, "" for one that needs no approval (a home config).
	State(name string, cfg mcp.ServerConfig) string
	// Describe is what the person must see before approving: the source
	// file, command, args and env names (never values), one per line,
	// already safe to print.
	Describe(name string, cfg mcp.ServerConfig) string
	// Approve records the approval.
	Approve(name string, cfg mcp.ServerConfig) error
}

// SetApproval injects the approval store, so the panel shows each
// workspace server's approval and can approve one after a confirmation.
func (m *MCPPanelModel) SetApproval(a MCPApproval) { m.approval = a }

// NewMCPPanelModel creates a new MCP panel model.
func NewMCPPanelModel() MCPPanelModel {
	return MCPPanelModel{}
}

// Init initializes the model (no-op).
func (m MCPPanelModel) Init() tea.Cmd {
	return nil
}

// SetSize updates the component dimensions.
func (m *MCPPanelModel) SetSize(width, height int) {
	m.width, m.height = max(1, width), max(1, height)
	m.confirmOffset = 0
}

// Active returns whether the MCP panel is currently displayed.
func (m MCPPanelModel) Active() bool {
	return m.active
}

// SetManager injects the MCP manager and discovered configs so the panel can
// connect/disconnect servers and toggle their enabled flag at runtime.
func (m *MCPPanelModel) SetManager(manager *mcp.Manager, configs map[string]mcp.ServerConfig) {
	m.manager = manager
	m.configs = maps.Clone(configs)
}

// Show activates the MCP panel and refreshes its rows from live state.
func (m *MCPPanelModel) Show() {
	m.active = true
	m.cursor = 0
	m.confirm, m.confirmText, m.notice = "", "", ""
	m.servers = m.rowsFromStatus()
}

// rowsFromStatus merges live server status with the discovered configs so both
// connected and configured-but-disconnected servers appear, sorted by name.
func (m MCPPanelModel) rowsFromStatus() []MCPServerInfo {
	connected := map[string]mcp.ServerInfo{}
	if m.manager != nil {
		for _, s := range m.manager.ServerStatus() {
			connected[s.Name] = s
		}
	}

	rows := make([]MCPServerInfo, 0, len(m.configs))
	for name, cfg := range m.configs {
		row := MCPServerInfo{
			Name:      name,
			Transport: cfg.Transport,
			Enabled:   cfg.Enabled,
			Origin:    cfg.Origin,
		}
		if m.approval != nil {
			row.Approval = m.approval.State(name, cfg)
		}
		if s, ok := connected[name]; ok {
			row.Connected = true
			row.ToolCount = s.ToolCount
			row.Transport = s.Transport
		}
		rows = append(rows, row)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}

// RefreshServers rebuilds the panel rows from current manager state.
func (m MCPPanelModel) RefreshServers() MCPPanelModel {
	m.servers = m.rowsFromStatus()
	if m.cursor >= len(m.servers) {
		m.cursor = 0
	}
	return m
}

// current returns the selected server row, or nil when there is none.
func (m MCPPanelModel) current() *MCPServerInfo {
	if m.cursor < 0 || m.cursor >= len(m.servers) {
		return nil
	}
	return &m.servers[m.cursor]
}

// connectCmd dispatches an async connect (runs off the Update loop, so an OAuth
// handshake can block safely). 60s is the ceiling for a first-login handshake.
func (m MCPPanelModel) connectCmd(name string) tea.Cmd {
	mgr := m.manager
	cfg := m.configs[name]
	return func() tea.Msg {
		if mgr == nil {
			return MCPConnectResultMsg{Name: name, Err: fmt.Errorf("no MCP manager")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		return MCPConnectResultMsg{Name: name, Err: mgr.Connect(ctx, name, cfg)}
	}
}

// disconnectCmd dispatches an async disconnect.
func (m MCPPanelModel) disconnectCmd(name string) tea.Cmd {
	mgr := m.manager
	return func() tea.Msg {
		if mgr == nil {
			return MCPConnectResultMsg{Name: name, Err: fmt.Errorf("no MCP manager")}
		}
		return MCPConnectResultMsg{Name: name, Err: mgr.Disconnect(name)}
	}
}

// toggleEnabledCmd persists the enabled flag to the server's owning config file.
// Only files celeste can write (its Origin) are affected.
func (m MCPPanelModel) toggleEnabledCmd(name string, enabled bool) tea.Cmd {
	path := m.configs[name].Origin
	return func() tea.Msg {
		if path == "" {
			return MCPConnectResultMsg{Name: name, StartupEnabled: &enabled, Err: fmt.Errorf("no config file to write for %q", name)}
		}
		return MCPConnectResultMsg{Name: name, StartupEnabled: &enabled, Err: mcp.SetServerEnabled(path, name, enabled)}
	}
}

// needsApproval reports whether row is a workspace server not approved
// (declined or pending): it connects only after a confirmation.
func (m MCPPanelModel) needsApproval(row *MCPServerInfo) bool {
	return m.approval != nil && (row.Approval == "declined" || row.Approval == "pending")
}

// askApproval shows the confirmation for row.
func (m MCPPanelModel) askApproval(row *MCPServerInfo) MCPPanelModel {
	m.confirm = row.Name
	m.confirmOffset = 0
	m.confirmText = m.approval.Describe(row.Name, m.configs[row.Name])
	return m
}

// approveCmd records the approval, then connects the server.
func (m MCPPanelModel) approveCmd(name string) tea.Cmd {
	a, cfg, connect := m.approval, m.configs[name], m.connectCmd(name)
	return func() tea.Msg {
		if err := a.Approve(name, cfg); err != nil {
			return MCPConnectResultMsg{Name: name, Err: fmt.Errorf("not approved: %w", err)}
		}
		return connect()
	}
}

// Update handles messages for the MCP panel.
func (m MCPPanelModel) Update(msg tea.Msg) (MCPPanelModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.SetSize(msg.Width, msg.Height)
	case tea.KeyMsg:
		if !m.active || msg.Paste || isTextBurst(msg) {
			break
		}
		w, h := m.dimensions()
		if m.confirm != "" {
			return m.confirmKey(msg.String(), w, h)
		}
		switch msg.String() {
		case "esc", "q", "ctrl+c":
			m.active = false
			return m, nil
		case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
			m.cursor = pickerMove(msg.String(), m.cursor, len(m.servers), max(1, h-pickerReserved))
			m.notice = ""
			return m, nil
		}
		row := m.current()
		if row == nil || !pickerFits(w, h, termsafe.Line(row.Name)) {
			return m, nil
		}
		switch msg.String() {
		case "a", "A":
			if m.needsApproval(row) {
				return m.askApproval(row), nil
			}
		case "c", "C":
			if !row.Connected {
				if m.needsApproval(row) {
					return m.askApproval(row), nil
				}
				return m, m.connectCmd(row.Name)
			}
		case "d", "D":
			if row.Connected {
				return m, m.disconnectCmd(row.Name)
			}
		case "r", "R":
			if m.needsApproval(row) {
				return m.askApproval(row), nil
			}
			return m, tea.Sequence(m.disconnectCmd(row.Name), m.connectCmd(row.Name))
		case " ":
			if !m.toggling {
				m.toggling = true
				return m, m.toggleEnabledCmd(row.Name, !row.Enabled)
			}
		}
	}
	return m, nil
}

// Both server and collection pickers reserve two heading rows, a column
// header, four context rows, and two footer rows. Never act on a name
// that cannot be shown in full in the context area.
const pickerReserved = 9

func pickerFits(w, h int, name string) bool {
	return w >= 32 && h > pickerReserved && name != "" && lipgloss.Width(name) <= w-4
}

func pickerMove(k string, pos, count, page int) int {
	switch k {
	case "up", "k":
		pos--
	case "down", "j":
		pos++
	case "pgup":
		pos -= page
	case "pgdown":
		pos += page
	case "home":
		pos = 0
	case "end":
		pos = count - 1
	}
	return max(0, min(count-1, pos))
}

func pickerWindow(pos, count, h int) (int, int) {
	n := min(count, max(0, h-pickerReserved))
	start := min(max(0, pos-n/2), count-n)
	return start, start + n
}

// The heading contains its own second line. Allocate the remaining
// six lines to the selected target, status and shortcuts.
func pickerBody(lines []string, h, w int, name, detail, notice, hints string) string {
	for len(lines) < h-7 {
		lines = append(lines, "")
	}
	if name != "" && !pickerFits(w, h, name) {
		notice = "Widen to see the full name"
		hints = "↑↓ move|Esc back"
	}
	lines = append(lines, "", "  "+panelKey.Render(name), "  "+panelMuted.Render(detail), "  "+panelMuted.Render(notice), panelRule(w), panelKeys(hints, w))
	return fitWidth(strings.Join(lines, "\n"), w)
}

func (m MCPPanelModel) dimensions() (int, int) {
	if m.width == 0 && m.height == 0 {
		return 80, 24
	}
	return m.width, m.height
}

// Review the full command before enabling approval. A resize restarts
// the review so previously unseen lines cannot scroll out of sight.
func (m MCPPanelModel) approvalLines(w int) []string {
	text := termsafe.Text(m.confirmText) + "\n\nStarting it runs this command with your permissions or connects to this URL."
	return strings.Split(ansi.Hardwrap(text, w-4, true), "\n")
}

func (m MCPPanelModel) confirmKey(k string, w, h int) (MCPPanelModel, tea.Cmd) {
	if pickerFits(w, h, termsafe.Line(m.confirm)) {
		page := h - 6
		last := max(0, len(m.approvalLines(w))-page)
		switch k {
		case "up", "down", "pgup", "pgdown":
			m.confirmOffset = pickerMove(k, m.confirmOffset, last+1, page)
			return m, nil
		case "y", "Y":
			if m.confirmOffset < last {
				return m, nil
			}
			name := m.confirm
			m.confirm, m.confirmText = "", ""
			return m, m.approveCmd(name)
		}
	}
	m.confirm, m.confirmText = "", ""
	return m, nil
}

func (m MCPPanelModel) approvalView(w, h int) string {
	name := termsafe.Line(m.confirm)
	if !pickerFits(w, h, name) {
		return fitWidth(chrome("Esc cancel · widen to review"), w)
	}
	lines := m.approvalLines(w)
	end := min(m.confirmOffset+h-6, len(lines))
	rows := []string{panelHeading("Approve MCP server", fmt.Sprintf(chrome("%d–%d / %d"), m.confirmOffset+1, end, len(lines)), w), "  " + panelKey.Render(name), ""}
	for _, s := range lines[m.confirmOffset:end] {
		rows = append(rows, "  "+s)
	}
	for len(rows) < h-3 {
		rows = append(rows, "")
	}
	hints := "y approve and connect|Esc cancel"
	if end < len(lines) {
		hints = "PgDn more|Esc cancel"
	} else if w < 40 {
		hints = "y approve|Esc cancel"
	}
	rows = append(rows, panelRule(w), panelKeys(hints, w))
	return fitWidth(strings.Join(rows, "\n"), w)
}

func (m MCPPanelModel) View() string {
	if !m.active {
		return ""
	}
	w, h := m.dimensions()
	if w < 32 || h <= pickerReserved {
		return fitWidth(chrome("Esc back · resize to 32×10"), w)
	}
	if m.confirm != "" {
		return m.approvalView(w, h)
	}
	count := len(m.servers)
	rows := []string{panelHeading("MCP Servers", fmt.Sprintf("%d / %d", min(m.cursor+1, count), count), w)}
	total := 0
	for _, s := range m.servers {
		if s.Connected {
			total += s.ToolCount
		}
	}
	columns := func(name, connection, startup string) string {
		if w < 44 {
			return padRight(name, w-14) + " " + startup
		}
		return padRight(name, w-29) + " " + padRight(connection, 15) + startup
	}
	rows = append(rows, panelMuted.Render("   "+columns("Server", "Connection", "Startup")))
	start, end := pickerWindow(m.cursor, count, h)
	name, detail := "", ""
	for i := start; i < end; i++ {
		srv := m.servers[i]
		n := termsafe.Line(srv.Name)
		startup := "disabled"
		if srv.Enabled {
			startup = "enabled"
		}
		state := "disconnected"
		if srv.Connected {
			state = fmt.Sprintf("%d tools", srv.ToolCount)
			if srv.ToolCount == 1 {
				state = "1 tool"
			}
		} else if m.needsApproval(&srv) {
			state = srv.Approval
		}
		if i == m.cursor {
			rows = append(rows, panelFocus(columns(n, state, startup), w))
			name = n
			detail = state
			if srv.Transport != "" {
				detail += chrome(" · ") + termsafe.Line(srv.Transport)
			}
			detail += chrome(" · startup ") + startup
			if m.needsApproval(&srv) {
				detail = chrome("A approve · ") + detail
			}
		} else {
			if srv.Connected {
				state = panelKey.Render(state)
			}
			rows = append(rows, "   "+columns(panelLabel.Render(n), state, startup))
		}
	}
	if count == 0 {
		rows = append(rows, "   No MCP servers configured")
	}
	hints := "Esc back"
	if row := m.current(); row != nil {
		action := "C connect"
		if m.needsApproval(row) {
			action = "A approve"
		} else if row.Connected {
			action = "D disconnect"
		}
		hints = "↑↓ move|Space toggle|" + action + "|R reconnect|Esc back"
		if w < 38 {
			hints = "Space toggle|Esc back"
		}
	}
	notice := m.notice
	if m.toggling {
		notice = chrome("Saving startup setting…")
	}
	if notice == "" {
		notice = fmt.Sprintf("%d external tools available", total)
		if total == 1 {
			notice = "1 external tool available"
		}
	}
	return pickerBody(rows, h, w, name, detail, notice, hints)
}
