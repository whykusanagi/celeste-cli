package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

func (m AppModel) handleIntegrationsUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case GitStatusMsg:
		if msg.Repo {
			m.statusLine = m.statusLine.SetGit(msg.Branch, msg.Dirty, msg.Ahead, msg.Behind)
		} else {
			m.statusLine = m.statusLine.SetGit("", 0, 0, 0)
		}
		m = m.syncStatusLine()
		return m, gitPollCmd(m.workDir) // re-arm the poll

	case MCPConnectResultMsg:
		if msg.StartupEnabled != nil {
			m.mcpPanel.toggling = false
			if cfg, ok := m.mcpPanel.configs[msg.Name]; ok && msg.Err == nil {
				cfg.Enabled = *msg.StartupEnabled
				m.mcpPanel.configs[msg.Name] = cfg
			}
		}
		m.mcpPanel.notice = ""
		if msg.Err != nil {
			m.mcpPanel.notice = termsafe.Line(msg.Name + ": " + msg.Err.Error())
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("MCP %s: %s", termsafe.Line(msg.Name), termsafe.Line(msg.Err.Error())))
		}
		m.mcpPanel = m.mcpPanel.RefreshServers()
		return m, nil

	}
	return m.finishUpdate(cmds)
}
