package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
)

type astraRecorder struct {
	endpointClient
	level string
}

func (c *astraRecorder) SetThinkingLevel(level string) { c.level = level }

func TestAstraEffortAndLimits(t *testing.T) {
	c := &astraRecorder{}
	c.ep = ActiveEndpoint{Provider: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-6-astra"}
	m := newAuditApp(t, c, 120, 34)
	m.provider, m.model = c.ep.Provider, c.ep.Model

	for _, level := range []string{"xhigh", "max", "off"} {
		m, _ = step(t, m, SendMessageMsg{Content: "/effort " + level})
		require.Equal(t, level, c.level)
		require.Equal(t, level, m.effort)
	}
	m, _ = step(t, m, SendMessageMsg{Content: "/limits"})
	for _, s := range []string{"1050000 tokens", "128000 tokens · model default", "Images  yes", "Reasoning  yes"} {
		require.Contains(t, chatText(m), s)
	}
	_, supported := m.imageEndpoint()
	require.True(t, supported)
	m, _ = step(t, m, SendMessageMsg{Content: "/effort xhigh"})
	m, _ = step(t, m, SelectorResultMsg{Selected: &SelectorItem{ID: "gpt-4o-mini"}})
	require.Empty(t, m.effort)
	require.Equal(t, "off", c.level)
	m, _ = step(t, m, SendMessageMsg{Content: "/effort xhigh"})
	require.Equal(t, "off", c.level)
}
