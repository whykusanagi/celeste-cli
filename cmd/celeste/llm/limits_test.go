package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestReportedRequestLimits(t *testing.T) {
	off := false
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: "a", OutputTokens: 4096, Tools: &off}, {ID: "b", OutputTokens: 16384}})()
	cfg := &Config{BaseURL: "https://api.venice.ai/api/v1", Model: "a"}
	defs := []tui.SkillDefinition{{Name: "read_file"}}
	require.Empty(t, allowedTools(cfg, defs))
	for _, tc := range []struct {
		id  string
		out int
	}{{"a", 4096}, {"b", 16384}, {"unknown", 0}} {
		cfg.Model = tc.id
		req := &openai.ChatCompletionRequest{Model: tc.id}
		b := NewOpenAIBackend(cfg)
		b.applyRequestLimits(req, nil, nil)
		require.Equal(t, tc.out, req.MaxCompletionTokens)
	}
	require.Equal(t, defs, allowedTools(cfg, defs))
	require.Equal(t, 1234, outputLimit(cfg, 1234))
}

func TestCompletionFitsCombinedWindow(t *testing.T) {
	m := providers.CatalogModel{ContextTokens: 32000, OutputTokens: 16000}
	cfg := &Config{ContextLimit: 4096}
	available := fitCompletion(m, cfg, "", []tui.ChatMessage{{Role: "user", Content: "test"}}, nil)
	require.Positive(t, available)
	require.Less(t, available, 4096)
}

func TestVeniceLimitsOnWire(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprint(enabled), func(t *testing.T) {
			const model = "deepseek-test"
			defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: model, ContextTokens: 1000000, OutputTokens: 262144, Tools: &enabled}})()
			requests := make(chan map[string]any, 3)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req map[string]any
				if r.URL.Path != "/chat/completions" || json.NewDecoder(r.Body).Decode(&req) != nil {
					http.Error(w, "bad request", 400)
					return
				}
				requests <- req
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"answer\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer srv.Close()
			cfg := &Config{BaseURL: "https://api.venice.ai/api/v1", Model: model, Timeout: 5 * time.Second}
			require.Equal(t, BackendTypeOpenAI, resolveBackendType(cfg))
			backend := NewOpenAIBackend(cfg)
			local := openai.DefaultConfig("fixture")
			local.BaseURL = srv.URL
			backend.client = openai.NewClientWithConfig(local)
			client := NewClientWithBackend(cfg, nil, backend)
			messages := []tui.ChatMessage{{Role: "user", Content: "test"}}
			defs := []tui.SkillDefinition{{Name: "read_file"}}
			_, err := client.SendMessageSync(t.Context(), messages, defs)
			require.NoError(t, err)
			require.NoError(t, client.SendMessageStream(t.Context(), messages, defs, func(StreamChunk) {}))
			require.NoError(t, client.SendMessageStreamEvents(t.Context(), messages, defs, func(StreamEvent) {}))
			require.Len(t, requests, 3)
			for range 3 {
				req := <-requests
				require.Equal(t, model, req["model"])
				require.Equal(t, float64(262144), req["max_completion_tokens"])
				require.NotContains(t, req, "max_tokens")
				require.Equal(t, enabled, req["tools"] != nil)
				if !enabled {
					require.NotContains(t, req, "tool_choice")
				} else if choice, ok := req["tool_choice"]; ok {
					require.Equal(t, "auto", choice)
				}
			}
		})
	}
}
