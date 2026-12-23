package tui

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

type failedEndpointClient struct{ endpointClient }

func (*failedEndpointClient) SwitchEndpoint(string) error { return errors.New("keychain locked") }

func TestRejectedSwitchPreservesSession(t *testing.T) {
	for _, command := range []string{"/config work", "/endpoint venice", "/nsfw", "/safe", "continue #venice"} {
		t.Run(command, func(t *testing.T) {
			_, mgr, other := newSessionTestApp(t)
			other.SetEndpoint("work")
			other.SetModel("work-model")
			other.SetModelPinned(true)
			other.SetNSFWMode(true)
			client := &failedEndpointClient{endpointClient{ep: ActiveEndpoint{Provider: "openai", Model: "active", Pinned: true}}}
			m := NewApp(client).WithEndpoint("openai").SetSessionManager(mgr, other)
			require.Equal(t, "active", m.model)
			require.False(t, m.modelPinned)
			require.False(t, m.nsfwMode)
			if command == "/safe" {
				m.nsfwMode = true
				m.header = m.header.SetNSFWMode(true)
			}
			header, mode := m.header, m.nsfwMode
			m, cmd := step(t, m, SendMessageMsg{Content: command})
			require.Nil(t, cmd)
			require.Equal(t, header, m.header)
			require.Equal(t, mode, m.nsfwMode)
			require.Equal(t, "openai", m.endpoint)
			require.Contains(t, chatText(m), "keychain locked")
			require.NotContains(t, chatText(m), "Switched to")
			require.NotContains(t, chatText(m), "Loaded config")
			require.NotNil(t, m.heldSession)
			require.False(t, m.turnActive())
			if command == "continue #venice" {
				require.Equal(t, command, m.input.Value())
				require.NotContains(t, chatText(m), command)
			}
			m.persistSession()
			saved, err := mgr.mgr.Load(other.ID)
			require.NoError(t, err)
			require.Equal(t, "work", saved.GetEndpoint())
			require.Equal(t, "work-model", saved.GetModel())
			require.True(t, saved.GetNSFWMode())
			require.True(t, saved.GetModelPinned())
		})
	}
}

func TestRejectedSwitchPausesQueuedPrompts(t *testing.T) {
	m := NewApp(&failedEndpointClient{}).WithEndpoint("openai")
	m.followUpQueue = []string{"next"}
	m, cmd := step(t, m, SendMessageMsg{Content: "/config work"})
	require.Nil(t, cmd)
	require.True(t, m.endpointQueuePaused)
	m.input = m.input.SetValue("new draft")
	m, cmd = step(t, m, SendMessageMsg{Content: "private #venice"})
	require.Nil(t, cmd)
	require.Equal(t, "new draft", m.input.Value())
	require.Equal(t, []string{"private #venice", "next"}, m.followUpQueue)
	m.llmClient = &endpointClient{ep: ActiveEndpoint{Provider: "venice", Model: "active", Pinned: true}}
	m, cmd = step(t, m, SendMessageMsg{Content: "/endpoint venice"})
	require.False(t, m.endpointQueuePaused)
	send, ok := queuedSend(cmd)
	require.True(t, ok)
	require.Equal(t, "private #venice", send.Content)
}

func TestRoutingHintCannotSteerPreviousProvider(t *testing.T) {
	m := NewApp(&failedEndpointClient{}).WithEndpoint("openai")
	turn := &fakeTurn{}
	m.turn = turn
	m, _ = step(t, m, SendMessageMsg{Content: "private #venice"})
	require.Empty(t, turn.steers)
	require.Equal(t, []string{"private #venice"}, m.followUpQueue)
	m, _ = step(t, m, SendMessageMsg{Content: "/config set-key fake-secret"})
	require.NotContains(t, chatText(m), "fake-secret")
}
