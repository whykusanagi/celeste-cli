package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

func TestVeniceCapabilityRefresh(t *testing.T) {
	yes, no := true, false
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{
		{ID: "deepseek-v4-1-flash", ContextTokens: 1000000, OutputTokens: 262144, Tools: &yes, ImageInput: &yes, MultipleImages: &no},
		{ID: "deepseek-v4-pro", ContextTokens: 200000, Tools: &yes, ImageInput: &no},
		{ID: "no-tools", Tools: &no},
	})()
	ep := ActiveEndpoint{Provider: "venice", BaseURL: "https://api.venice.ai/api/v1", APIKey: "fake-private-key", Model: "deepseek-v4-1-flash"}
	c := &endpointClient{ep: ep}
	m := newAuditApp(t, c, 96, 24).WithEndpoint("venice")
	m.model = ep.Model
	m.contextTracker = &config.ContextTracker{}
	_, cmd := m.limitsCommand([]string{"refresh"})
	result := cmd()
	m, _ = step(t, m, result)
	require.Equal(t, 1000000, m.contextTracker.MaxTokens)
	require.True(t, m.skillsEnabled)
	require.Contains(t, chatText(m), "262144")
	require.NotContains(t, chatText(m), ep.APIKey)
	target, ok := m.imageEndpoint()
	require.True(t, ok)
	m.imageTarget = target
	m.images = []UserImage{{Name: "a"}, {Name: "b"}}
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Empty(t, c.turns)
	require.Len(t, m.images, 2)
	m = m.applyModel("deepseek-v4-pro", "")
	m, _ = step(t, m, result)
	require.Equal(t, 200000, m.contextTracker.MaxTokens)
	_, ok = m.imageEndpoint()
	require.False(t, ok)
	m = m.applyModel("no-tools", "")
	require.False(t, m.skillsEnabled)
}

func TestFuguClipboardSubmitWithSparseCatalog(t *testing.T) {
	defer providers.SetCatalogForTest("sakana", []providers.CatalogModel{{ID: "fugu"}})()
	ep := ActiveEndpoint{Provider: "sakana", BaseURL: "https://api.sakana.ai/v1", Model: "fugu", APIKey: "test-only"}
	c := &imageRecorder{ep: ep}
	m := newAuditApp(t, c, 120, 32).WithEndpoint("sakana")
	m.model = ep.Model
	m = m.showLimits(ep, "")
	require.Contains(t, chatText(m), "Images  yes (model default)")
	target, supported := m.imageEndpoint()
	require.True(t, supported)
	req := &imageRead{target: target}
	m.imageRead = req
	m = m.loadedImage(imageLoaded{request: req, image: UserImage{Name: "Clipboard", Format: "png", Data: []byte("test")}})
	m.input = m.input.SetValue("check status of this graph")
	require.NotContains(t, m.imageRow(), "Held")
	require.Empty(t, c.turns)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Len(t, c.turns, 1)
	h := c.turns[0].req.History
	require.Equal(t, "check status of this graph\n[Attached 1 image(s) for this turn only]", h[len(h)-1].Content)
	require.Len(t, h[len(h)-1].Images, 1)
	require.Empty(t, m.images)
}

func TestFuguExplicitRefusalKeepsDraft(t *testing.T) {
	no := false
	defer providers.SetCatalogForTest("sakana", []providers.CatalogModel{{ID: "fugu", ImageInput: &no}})()
	ep := ActiveEndpoint{Provider: "sakana", BaseURL: "https://api.sakana.ai/v1", Model: "fugu", ImageInput: true}
	c := &imageRecorder{ep: ep}
	m := newAuditApp(t, c, 120, 32).WithEndpoint("sakana")
	m.imageTarget, _ = m.imageEndpoint()
	m.images = []UserImage{{Name: "Clipboard"}}
	m.input = m.input.SetValue("keep my text")
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	require.Empty(t, c.turns)
	require.Contains(t, auditView(m), "does not accept images")
	require.Len(t, m.images, 1)
	m, _ = step(t, m, tea.KeyMsg{Type: tea.KeyF8})
	require.Empty(t, m.images)
	require.Equal(t, "keep my text", m.input.Value())
}
