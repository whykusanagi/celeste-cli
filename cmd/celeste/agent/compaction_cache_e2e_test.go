package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/compact"
	ctxmgr "github.com/whykusanagi/celeste-cli/v2/cmd/celeste/context"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/llm"
)

// #174: exercise the real Anthropic encoder, streaming usage decoder, agent
// loop and compactor. Only the local server knows what was cached. A hit
// requires the same marked tool list and static system block on the wire.
func TestAgentCacheSurvivesCompaction(t *testing.T) {
	for _, rung := range []string{"prune", "summary"} {
		t.Run(rung, func(t *testing.T) {
			const window, reads = 64_000, 12 // ~120k tokens of tool results
			const complete = "TASK_COMPLETE: read every file"
			srv := cachedFileReader(t, window, reads, complete)

			backend, err := llm.NewAnthropicBackend(&llm.Config{
				BaseURL: srv.BaseURL(), Model: "claude-haiku-4-5", APIKey: "test",
			})
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, backend.Close()) })
			runner, _ := newCompactionRunner(t, backend, window)
			static := strings.Repeat("Follow the review instructions.\n", 600)
			runner.client.SetSystemPromptParts(static, "Check this workspace.")
			runner.budget.SystemPromptTokens = ctxmgr.EstimateTokens(static)
			runner.budget.ToolDefinitionTokens = compact.DefinitionTokens(runner.client.GetSkills())
			if rung == "summary" {
				runner.pruned = nil
				runner.summarize = func(context.Context, string, string) (string, error) {
					return "## Goal\nread every file\n## Progress\nread the earlier files", nil
				}
			}
			var stats []TurnStats
			runner.options.OnTurnStats = func(s TurnStats) { stats = append(stats, s) }
			state, err := runner.RunGoal(t.Context(), "read every file")
			require.NoError(t, err)
			require.Equal(t, StatusCompleted, state.Status)
			require.Equal(t, complete, state.LastAssistantResponse)
			require.Positive(t, runner.budget.CompactCount)
			require.Len(t, stats, reads+1)
			require.Zero(t, stats[0].CacheReadTokens)
			require.Positive(t, stats[0].CacheWriteTokens)
			requests := srv.Requests()
			require.Len(t, requests, len(stats))
			var shrank bool
			for i := 1; i < len(stats); i++ {
				require.Equal(t, stats[0].CacheWriteTokens, stats[i].CacheReadTokens, "request %d", i)
				require.Equal(t, ctxmgr.EstimateBytes(len(requests[i].Raw)), stats[i].InputTokens)
				if stats[i].InputTokens < stats[i-1].InputTokens {
					t.Logf("prompt shrank %d -> %d, cached tokens %d -> %d", stats[i-1].InputTokens, stats[i].InputTokens, stats[i-1].CacheReadTokens, stats[i].CacheReadTokens)
					shrank = true
				}
			}
			require.True(t, shrank, "compaction must shrink the prompt on the wire")
		})
	}
}

func cachedFileReader(t *testing.T, window, reads int, complete string) *fakeprovider.Server {
	srv := fakeprovider.NewAnthropic(t)
	var mu sync.Mutex
	var cached string
	srv.Handle("/v1/messages", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests := srv.Requests()
		n := len(requests) - 1
		body := requests[n].Raw
		var req struct {
			Tools  json.RawMessage
			System []json.RawMessage
		}
		if err := json.Unmarshal(body, &req); err != nil || len(req.System) != 2 {
			t.Errorf("request %d: expected a static and dynamic system block, got %d (%v)", n, len(req.System), err)
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		input := ctxmgr.EstimateBytes(len(body))
		if input > window {
			t.Errorf("request %d exceeds context window: %d > %d", n, input, window)
			http.Error(w, "prompt is too long", http.StatusBadRequest)
			return
		}
		if n > 0 && !bytes.Contains(body, []byte(fmt.Sprintf("f%03d.go\\n", n-1)+strings.Repeat("x", 40_000))) {
			t.Errorf("request %d omitted the new file's contents", n)
		}
		prefix := string(req.Tools) + string(req.System[0])
		usage := map[string]int{"input_tokens": input}
		if bytes.Contains(req.Tools, []byte(`"cache_control"`)) && bytes.Contains(req.System[0], []byte(`"cache_control"`)) {
			k := "cache_creation_input_tokens"
			if prefix == cached {
				k = "cache_read_input_tokens"
			}
			usage[k] = ctxmgr.EstimateBytes(len(prefix))
			usage["input_tokens"] -= usage[k]
			cached = prefix
		}
		turn := fakeprovider.Turn{Text: complete}
		if n < reads {
			turn = fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{
				ID: fmt.Sprintf("toolu_%03d", n), Name: "read_file", Args: fmt.Sprintf(`{"path":"f%03d.go"}`, n),
			}}}
		}
		fakeprovider.WriteAnthropic(w, turn, usage)
	})

	return srv
}
