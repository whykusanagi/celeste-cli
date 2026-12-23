package main

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// A provider can reject text alone even below the configured threshold.
// A retry must keep the draft, hide the summary and preserve scrollback.
func TestChatTextOverflow(t *testing.T) {
	overflow := fakeprovider.Turn{Status: 400, Body: `{"error":{"message":"maximum context length exceeded","code":"context_length_exceeded"}}`}
	for _, tc := range []struct {
		name  string
		retry fakeprovider.Turn
	}{
		{"recovered", fakeprovider.Turn{Text: "finished"}},
		{"rejected again", overflow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			srv := fakeprovider.NewOpenAI(t, overflow, fakeprovider.Turn{Text: "remember objective"}, tc.retry)
			cfg := &config.Config{BaseURL: srv.BaseURL(), APIKey: "fixture", Model: "fake-model", Timeout: 10, ContextLimit: 128000}
			sm := config.NewSessionManager()
			session := sm.NewSession()
			session.Workspace = ws
			session.Model = cfg.Model
			session.Messages = []config.SessionMessage{
				{Role: "user", Content: "older input " + strings.Repeat("x", 104000), Hidden: true},
				{Role: "assistant", Content: "previous answer"},
			}
			require.NoError(t, sm.Save(session))
			prev := resumeSessionID
			resumeSessionID = session.ID
			t.Cleanup(func() { resumeSessionID = prev })
			app, deps, err := newChatApp(cfg, ws, home)
			require.NoError(t, err)
			cleanupChatDeps(t, deps)
			m, _ := app.Update(tea.WindowSizeMsg{Width: 140, Height: 36})
			m = drive(t, m, []tea.Msg{tui.SendMessageMsg{Content: "current request"}}, turnIdle, 30*time.Second)
			var bodies []string
			for _, req := range srv.Requests() {
				if req.Path == "/v1/chat/completions" {
					bodies = append(bodies, string(req.Raw))
				}
			}
			require.Equal(t, 3, len(bodies))
			require.Contains(t, bodies[0], "older input")
			require.Contains(t, bodies[1], "older input")
			require.NotContains(t, bodies[1], "current request")
			require.NotContains(t, bodies[2], "older input")
			require.Contains(t, bodies[2], "remember objective")
			require.Equal(t, 1, strings.Count(bodies[2], "current request"))
			if tc.retry.Text != "" {
				require.Equal(t, tc.retry.Text, lastAssistant(m))
			}
			saved, err := sm.Load(session.ID)
			require.NoError(t, err)
			require.True(t, saved.Messages[0].Compacted)
			var summaries, prompts int
			for _, msg := range saved.Messages {
				if strings.Contains(msg.Content, "remember objective") {
					summaries++
					require.True(t, msg.Hidden)
				}
				if msg.Content == "current request" {
					prompts++
					require.False(t, msg.Compacted)
				}
			}
			require.Equal(t, 1, summaries)
			require.Equal(t, 1, prompts)
		})
	}
}
