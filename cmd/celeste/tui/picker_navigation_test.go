package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/collections"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/mcp"
)

// The first selection used to be above the visible terminal while Space
// still wrote that server to disk. Exercise the app's sizing and routing.
func TestMCPPanelOnlyChangesVisibleServer(t *testing.T) {
	m := newAuditApp(t, nil, 80, 24)
	path := filepath.Join(t.TempDir(), "mcp.json")
	servers := map[string]any{}
	for i := range 18 {
		servers[fmt.Sprintf("local-probe-%02d", i)] = map[string]any{"command": "unused", "enabled": false}
	}
	data, err := json.Marshal(map[string]any{"mcpServers": servers})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	cfg, err := mcp.LoadConfig(path)
	require.NoError(t, err)
	for name, server := range cfg.Servers {
		server.Origin = path
		cfg.Servers[name] = server
	}
	m.mcpPanel.SetManager(nil, cfg.Servers)
	m = auditSend(t, m, "/mcp")
	for _, tt := range []struct {
		width, height int
		move          tea.KeyType
		name          string
	}{
		{80, 24, tea.KeyHome, "local-probe-00"},
		{48, 16, tea.KeyEnd, "local-probe-17"},
		{48, 16, tea.KeyPgUp, "local-probe-10"},
		{80, 24, tea.KeyHome, "local-probe-00"},
	} {
		m = resize(t, m, tt.width, tt.height)
		m, _ = step(t, m, tea.KeyMsg{Type: tt.move})
		frame := auditView(m)
		assertFrameFits(t, frame, tt.width, tt.height)
		require.Contains(t, frame, chrome("› ")+tt.name)
		require.Equal(t, 2, strings.Count(frame, tt.name))
		require.Contains(t, frame, "Esc back")
		var cmd tea.Cmd
		m, cmd = step(t, m, tea.KeyMsg{Type: tea.KeySpace})
		require.NotNil(t, cmd)
		res := cmd().(MCPConnectResultMsg)
		require.NoError(t, res.Err)
		require.Equal(t, tt.name, res.Name)
		m, _ = step(t, m, res)
		disk, err := mcp.LoadConfig(path)
		require.NoError(t, err)
		for name, before := range cfg.Servers {
			want := before.Enabled
			if tt.name == name {
				want = !want
			}
			require.Equal(t, want, disk.Servers[name].Enabled, name)
		}
		cfg = disk
	}
}

func TestMCPPanelBlocksHiddenAndPastedActions(t *testing.T) {
	p := mcpPanelAt(80)
	p.SetSize(40, 5)
	for _, k := range []tea.KeyMsg{key('c'), key('r'), {Type: tea.KeySpace}} {
		_, cmd := p.Update(k)
		require.Nil(t, cmd)
	}
	require.Contains(t, stripANSI(p.View()), "Esc back")
	p.SetSize(48, 16)
	p.servers[0].Name = strings.Repeat("x", 60)
	_, cmd := p.Update(tea.KeyMsg{Type: tea.KeySpace})
	require.Nil(t, cmd)
	require.Contains(t, stripANSI(p.View()), "Widen")
	p.SetSize(80, 24)
	_, cmd = p.Update(tea.KeyMsg{Type: tea.KeySpace, Paste: true})
	require.Nil(t, cmd)
	p, _ = p.Update(tea.KeyMsg{Type: tea.KeyEsc})
	require.False(t, p.Active())
}

func TestMCPApprovalMustSeeLastPage(t *testing.T) {
	p, fa := approvalPanel("pending")
	p.SetSize(48, 16)
	p, _ = p.Update(key('a'))
	p.confirmText = strings.Repeat("command detail\n", 24) + "last line"
	for i := 0; i < 2; i++ {
		frame := stripANSI(p.View())
		assertFrameFits(t, frame, 48, 16)
		require.NotContains(t, frame, "y approve")
		_, cmd := p.Update(key('y'))
		require.Nil(t, cmd)
		for n := 0; n < 8 && !strings.Contains(stripANSI(p.View()), "y approve"); n++ {
			p, _ = p.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		}
		require.Contains(t, stripANSI(p.View()), "last line")
		if i == 0 {
			p.SetSize(47, 16)
		}
	}
	_, cmd := p.Update(key('y'))
	require.NotNil(t, cmd)
	_ = cmd()
	require.Equal(t, []string{"repo"}, fa.approved)
}

func TestCollectionsSelectionAndFailedWrites(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := &config.Config{Collections: &config.CollectionsConfig{ActiveCollections: []string{"id-01"}}}
	manager := collections.NewManager(nil, cfg)
	m := NewCollectionsModel(manager)
	update := func(msg tea.Msg) { next, _ := m.Update(msg); m = next.(CollectionsModel) }
	var cols []collections.Collection
	for i := range 20 {
		cols = append(cols, collections.Collection{ID: fmt.Sprintf("id-%02d", i), Name: fmt.Sprintf("Project %02d", i)})
	}
	update(tea.WindowSizeMsg{Width: 48, Height: 16})
	update(collectionsLoadedMsg{collections: cols})
	for i := range 20 {
		frame := stripANSI(m.View())
		assertFrameFits(t, frame, 48, 16)
		require.Contains(t, frame, chrome("› ")+cols[i].Name)
		require.Contains(t, frame, "Esc back")
		update(key('j'))
	}
	update(tea.KeyMsg{Type: tea.KeySpace})
	require.True(t, m.activeIDs["id-19"])
	require.True(t, manager.GetActiveCollectionIDs()["id-19"])
	require.Contains(t, stripANSI(m.View()), chrome("› ")+"Project 19")
	path := filepath.Join(home, ".celeste", "config.json")
	require.NoError(t, os.WriteFile(path, []byte("corrupt"), 0600))
	update(tea.KeyMsg{Type: tea.KeySpace})
	require.Contains(t, stripANSI(m.View()), "Could not save")
	require.True(t, m.activeIDs["id-19"])
	require.True(t, manager.GetActiveCollectionIDs()["id-19"])
	update(collectionsLoadedMsg{collections: cols[:2]})
	require.Contains(t, stripANSI(m.View()), "Could not save")
	require.True(t, m.activeIDs["id-19"])
	require.True(t, manager.GetActiveCollectionIDs()["id-19"])
	require.Equal(t, 0, m.cursor)
}

func TestCollectionsNoInteractionWithoutData(t *testing.T) {
	m := NewCollectionsModel(collections.NewManager(nil, &config.Config{}))
	m.loading = true
	require.Contains(t, stripANSI(m.View()), "Loading")
	for _, tt := range []struct {
		msg    collectionsLoadedMsg
		status string
	}{
		{collectionsLoadedMsg{}, "No collections found"},
		{collectionsLoadedMsg{err: errors.New("bad\nresponse")}, "Error loading collections"},
	} {
		updated, _ := m.Update(tt.msg)
		m = updated.(CollectionsModel)
		frame := stripANSI(m.View())
		require.Contains(t, frame, tt.status)
		assertFrameFits(t, frame, 80, 24)
	}
}

func TestCollectionsDiscardStaleResponse(t *testing.T) {
	m := NewCollectionsModel(collections.NewManager(nil, &config.Config{}))
	_ = m.reload()
	old := m.request
	_ = m.reload()
	update := func(msg collectionsLoadedMsg) { next, _ := m.Update(msg); m = next.(CollectionsModel) }
	update(collectionsLoadedMsg{request: old, err: errors.New("old")})
	require.True(t, m.loading)
	update(collectionsLoadedMsg{request: m.request, collections: []collections.Collection{{ID: "new", Name: "Current list"}}})
	update(collectionsLoadedMsg{request: old, err: errors.New("old")})
	require.Contains(t, stripANSI(m.View()), "Current list")
}
