package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/llm"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// #199: cross the threshold in the chat loop, then tear down the app and
// resume from disk. The server must see exactly one summary and the saved
// block on subsequent turns. A provider without the beta gets one local summary.
func TestAnthropicCompactionAcrossChatResume(t *testing.T) {
	const beta = "compact-2026-09-04"
	const block = `{"type":"compaction","content":"server summary","signature":"signed-fixture","extra":"preserved"}`
	for _, supported := range []bool{true, false} {
		t.Run(fmt.Sprintf("native=%t", supported), func(t *testing.T) {
			home, ws := t.TempDir(), t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			srv := fakeprovider.NewAnthropic(t, fakeprovider.Turn{Text: "before"})
			srv.Handle("/v1/models/claude-x", func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"capabilities":{"compaction":{"supported":%t}}}`, supported)
			})
			if supported {
				srv.Push(fakeprovider.Turn{Status: 200, Body: `{"stop_reason":"compaction","content":[` + block + `]}`})
			}
			srv.Push(fakeprovider.Turn{Text: "after"}, fakeprovider.Turn{Text: "resumed"})
			cfg := &config.Config{BaseURL: srv.BaseURL(), APIKey: "fixture", Model: "claude-x", Timeout: 10, ContextLimit: 40_000, NativeCompaction: true}
			sm := config.NewSessionManager()
			session := sm.NewSession()
			session.Workspace = ws
			session.Model = cfg.Model
			// 26k history tokens exceed the 24k trigger, even before adding
			// the prompt. Hide the fixture to avoid rendering 100 KiB of text.
			session.Messages = []config.SessionMessage{
				{Role: "user", Content: "original objective " + strings.Repeat("x", 104_000), Hidden: true},
				{Role: "assistant", Content: "previous reply"},
			}
			require.NoError(t, sm.Save(session))
			prev := resumeSessionID
			resumeSessionID = session.ID
			t.Cleanup(func() { resumeSessionID = prev })
			var fallback atomic.Int32
			load := func(t *testing.T) tea.Model {
				app, deps, err := newChatApp(cfg, ws, home)
				require.NoError(t, err)
				cleanupChatDeps(t, deps)
				lc := llm.ConfigFrom(cfg)
				lc.Backend = llm.BackendTypeAnthropic
				deps.adapter.client.UpdateConfig(lc)
				deps.adapter.summarize = func(context.Context, string, string) (string, error) {
					fallback.Add(1)
					return "client summary", nil
				}
				m, _ := app.Update(tea.WindowSizeMsg{Width: 140, Height: 36})
				return m
			}
			send := func(t *testing.T, m tea.Model, prompt, reply string) tea.Model {
				return drive(t, m, []tea.Msg{tui.SendMessageMsg{Content: prompt}}, func(m tea.Model) bool {
					if reply == "before" && !hasChatLine(m, "Context compacted:") {
						return false
					}
					return turnIdle(m) && lastAssistant(m) == reply
				}, 30*time.Second)
			}
			if !t.Run("compact", func(t *testing.T) {
				m := send(t, load(t), "keep tail", "before")
				send(t, m, "continue", "after")
			}) {
				return
			}
			saved, err := config.NewSessionManager().Load(session.ID)
			require.NoError(t, err)
			require.NotEmpty(t, saved.Messages)
			require.True(t, saved.Messages[0].Compacted)
			send(t, load(t), "resume", "resumed")
			var probes, summaries, replays int
			for _, req := range srv.Requests() {
				header := strings.Join(req.Header.Values("anthropic-beta"), ",")
				switch req.Path {
				case "/v1/models/claude-x":
					probes++
					require.Contains(t, header, beta)
				case "/v1/messages":
					if req.Body["compaction"] != nil {
						summaries++
						require.Contains(t, header, beta)
						require.Equal(t, map[string]any{"type": "summarize"}, req.Body["compaction"])
						require.Contains(t, string(req.Raw), "original objective")
						require.NotContains(t, string(req.Raw), "keep tail")
					} else if !strings.Contains(string(req.Raw), "original objective") {
						replays++
						require.Contains(t, string(req.Raw), "keep tail")
						if supported {
							require.Contains(t, header, beta)
							require.Equal(t, 1, strings.Count(string(req.Raw), block))
						} else {
							require.NotContains(t, header, beta)
							require.Contains(t, string(req.Raw), "client summary")
						}
					}
				}
			}
			require.Equal(t, 1, probes)
			require.Equal(t, 2, replays)
			require.Equal(t, 1, summaries+int(fallback.Load()))
			require.Equal(t, supported, summaries == 1)
			require.Zero(t, srv.Remaining())
		})
	}
}
