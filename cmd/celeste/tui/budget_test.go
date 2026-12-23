package tui

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

func (d *diskSessions) ConsumeChatCap(s *config.Session) error {
	return d.mgr.ConsumeChatCap(s)
}

func TestChatBudgetScopeAndContinuation(t *testing.T) {
	m, d, _ := newSessionTestApp(t)
	c := &fakeToolLLMClient{}
	m.llmClient = c
	cfg := &config.Config{MaxToolIterations: 33}
	m = m.SetConfig(cfg)
	id := m.currentSession.(*config.Session).ID
	send := func(text string) { m, _ = step(t, m, SendMessageMsg{Content: text}) }
	for _, bad := range []string{"0", "-1", "201", "foo"} {
		send("/budget session " + bad)
	}
	n, _ := m.chatBudget()
	require.Equal(t, 33, n)
	send("/budget session 50")
	send("/budget 40")
	n, _ = m.chatBudget()
	require.Equal(t, 40, n)
	send("/budget next 26")
	send("inspect")
	require.Equal(t, 26, c.turns[0].req.ChatBudget)
	m, _ = feed(t, m, TurnDoneMsg{Stop: "cap", Notice: "Stopped"})
	saved, err := d.mgr.Load(id)
	require.NoError(t, err)
	require.True(t, saved.ChatCapped)
	require.Equal(t, 50, saved.ChatBudget)
	m = NewApp(c).SetConfig(cfg).SetSessionManager(d, saved).WithMessages(ChatMessagesFromSession(saved.Messages))
	stale := *saved
	send("/continue 0")
	require.Len(t, c.turns, 1)
	send("/continue")
	require.Len(t, c.turns, 2)
	require.Equal(t, 50, c.turns[1].req.ChatBudget)
	require.False(t, saved.ChatCapped)
	require.Error(t, d.mgr.ConsumeChatCap(&stale))
	require.Equal(t, 33, cfg.MaxToolIterations)
}
