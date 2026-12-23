package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

type shellSwitcher interface {
	SwitchShell(shellrun.Selection) error
}
type shellPicker struct {
	loading bool
	choices []shellrun.Selection
	pos     int
	problem string
}
type shellResults struct {
	owner   *shellPicker
	warning string
	choices []shellrun.Selection
}

type startupShell struct{ selection shellrun.Selection }

// WithShellProbe leaves the UI and file tools available while an interpreter
// starts. Only the update loop may install the result into the registry.
func (m AppModel) WithShellProbe(probe func() shellrun.Selection) AppModel {
	m.status = m.status.SetText("Checking shell… · file tools ready")
	m.shellProbe = func() tea.Msg { return startupShell{probe()} }
	return m
}

func (m *AppModel) finishShellProbe() {
	s := *m.pendingShell
	m.pendingShell = nil
	if m.shell.State != "checking" {
		return // A manual selection already won.
	}
	if !s.Ready() {
		m.status = m.status.SetText(s.Label() + " · /shell refresh")
		m.shell = s
		if warning := s.Warning(); warning != "" {
			m.chat = m.chat.AddPlainSystemMessage("Warning: " + warning)
		}
		return
	}
	if err := m.llmClient.(shellSwitcher).SwitchShell(s); err != nil {
		m.shell = shellrun.Selection{State: "unavailable"}
		m.status = m.status.SetText("Shell unavailable · /shell refresh")
		m.chat = m.chat.AddPlainSystemMessage("Shell setup · " + termsafe.Line(err.Error()) + " · retry /shell refresh")
		return
	}
	m.shell = s
	m.status = m.status.SetText("Shell · " + s.Label())
}

func (m AppModel) canShowPanel() bool {
	return m.viewMode == "chat" && !m.askPrompt.Active() && !m.permissionPrompt.Active() && !m.mcpPanel.Active()
}

func (m AppModel) shellBusy() bool {
	return m.turnActive() || m.dispatchPending || m.handingOff || m.summarizing || m.loopSteers != 0 || len(m.steerQueue)+len(m.followUpQueue) > 0
}

func (m AppModel) shellCommand(args []string) (tea.Model, tea.Cmd) {
	if len(args) > 1 || len(args) == 1 && args[0] != "refresh" {
		m.status = m.status.SetText("Use /shell or /shell refresh")
		return m, nil
	}
	if _, ok := m.llmClient.(shellSwitcher); !ok || m.shell.State == "disabled" {
		m.chat = m.chat.AddPlainSystemMessage(m.shell.Label() + " · " + termsafe.Line(m.shell.Path) + "\nChoose a shell at launch with --shell.")
		return m, nil
	}
	if m.shellBusy() {
		m.status = m.status.SetText("Wait for pending turns before changing shells")
		return m, nil
	}
	p := &shellPicker{loading: true}
	m.shellPicker = p
	ws := m.projectDir()
	refresh := len(args) > 0
	return m, func() tea.Msg {
		choices, warning := shellrun.ProbeChoices(ws, refresh)
		return shellResults{owner: p, choices: choices, warning: warning}
	}
}

func (m AppModel) shellKey(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.shellPicker
	if k.Paste {
		return m, nil
	}
	switch keyName(k) {
	case "ctrl+c", "esc":
		m.shellPicker = nil
	case "r":
		return m.shellCommand([]string{"refresh"})
	case "up":
		p.pos = max(0, p.pos-1)
	case "down":
		p.pos = min(max(0, len(p.choices)-1), p.pos+1)
	case "enter":
		if len(p.choices) == 0 {
			return m, nil
		}
		if m.shellBusy() {
			p.problem = "Pending turns · wait and try again"
			return m, nil
		}
		s := p.choices[p.pos]
		if m.shell.Path != s.Path || !m.shell.Pinned(m.projectDir()) {
			if err := m.llmClient.(shellSwitcher).SwitchShell(s); err != nil {
				p.problem = termsafe.Line(err.Error())
				return m, nil
			}
			m.shell = s
			m.chat = m.chat.AddPlainSystemMessage("Shell · " + s.Label() + " · " + termsafe.Line(s.Path) + "\nCommands require fresh approval for this session.")
		}
		m.shellPicker = nil
	}
	return m, nil
}

// panelRows keeps the selection visible and the last row for key hints.
func (m AppModel) panelRows(title string, rows []string, focus int, hints string) string {
	n := min(len(rows), max(0, m.height-2))
	start := min(max(0, focus-n/2), len(rows)-n)
	lines := []string{graphHeaderStyle.Render(title)}
	lines = append(lines, rows[start:start+n]...)
	if m.height >= 2 {
		lines = append(lines, panelKeys(hints, m.width))
	}
	return fitWidth(strings.Join(lines, "\n"), m.width)
}

func (m AppModel) shellView() string {
	p := m.shellPicker
	rows := []string{"  " + termsafe.Line(m.shell.Path), ""}
	for i, s := range p.choices {
		label := s.Dialect + " " + s.Version + "  " + termsafe.Line(s.Path)
		if i == p.pos {
			label = graphHeaderStyle.Render("› " + label)
		} else {
			label = "  " + label
		}
		rows = append(rows, label)
	}
	if p.loading {
		rows = append(rows, "  Checking interpreters…")
	} else if len(p.choices) == 0 && p.problem == "" {
		rows = append(rows, "  No supported shell found. Install a shell and refresh.")
	}
	rows = append(rows, "", "  Session only · commands will require approval.", p.problem)
	return m.panelRows(" Shell  ·  "+m.shell.Label(), rows, 2+p.pos, "↑↓ select|Enter use|r refresh|Esc cancel")
}
