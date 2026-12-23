package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/mcp"
)

func TestMCPPanelStartupToggleRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".mcp.json")
	const original = `{"editor":{"theme":"dark"},"mcpServers":{"x":{"command":"test","enabled":true,"custom":9007199254740993},"other":{"command":"keep"}}}`
	require.NoError(t, os.WriteFile(p, []byte(original), 0600))
	configs := map[string]mcp.ServerConfig{"x": {Command: "test", Enabled: true, Origin: p}}
	var m AppModel
	m.mcpPanel.SetManager(nil, configs)
	m.mcpPanel.Show()
	space := tea.KeyMsg{Type: tea.KeySpace}
	for _, enabled := range []bool{false, true} {
		next, cmd := m.mcpPanel.Update(space)
		require.NotNil(t, cmd)
		_, duplicate := next.Update(space)
		require.Nil(t, duplicate)
		m.mcpPanel = next
		result := cmd().(MCPConnectResultMsg)
		require.NoError(t, result.Err)
		model, _ := m.handleIntegrationsUpdate(result)
		m = model.(AppModel)
		require.Equal(t, enabled, m.mcpPanel.current().Enabled)
		require.True(t, configs["x"].Enabled)
		disk, err := mcp.LoadConfig(p)
		require.NoError(t, err)
		require.Equal(t, enabled, disk.Servers["x"].Enabled)
	}
	data, err := os.ReadFile(p)
	require.NoError(t, err)
	require.JSONEq(t, original, string(data))
	require.Contains(t, string(data), "9007199254740993")
	require.NoError(t, os.Remove(p))
	next, cmd := m.mcpPanel.Update(space)
	m.mcpPanel = next
	result := cmd().(MCPConnectResultMsg)
	require.Error(t, result.Err)
	model, _ := m.handleIntegrationsUpdate(result)
	panel := model.(AppModel).mcpPanel
	require.True(t, panel.current().Enabled)
	require.False(t, panel.toggling)
}
