package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/compact"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/llm"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestChatResponsesCompaction(t *testing.T) {
	for _, tc := range []struct {
		name                     string
		probes, posts, summaries int32
		failed                   bool
	}{
		{"native", 1, 1, 0, false},
		{"disabled", 0, 0, 1, false},
		{"focused", 0, 0, 1, false},
		{"too-large-input", 0, 0, 1, false},
		{"no-route", 1, 0, 1, false},
		{"model-refused", 1, 1, 1, false},
		{"interrupted", 1, 1, 0, true},
		{"growth", 1, 1, 0, true},
		{"local-lore", 0, 0, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var probes, posts, summaries atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/responses/compact" {
					t.Errorf("unexpected route %s", r.URL.Path)
				}
				w.Header().Set("Content-Type", "application/json")
				data, _ := io.ReadAll(r.Body)
				var body struct{ Input []json.RawMessage }
				if json.Unmarshal(data, &body) != nil {
					t.Error("invalid request")
				}
				if len(body.Input) == 0 {
					probes.Add(1)
					if tc.name == "no-route" {
						w.WriteHeader(404)
					} else {
						w.WriteHeader(400)
					}
					fmt.Fprint(w, `{"error":{"message":"probe"}}`)
					return
				}
				posts.Add(1)
				if !strings.Contains(string(data), "original objective") || strings.Contains(string(data), "keep tail") {
					t.Error("wrong cut")
				}
				switch tc.name {
				case "model-refused":
					w.WriteHeader(400)
					fmt.Fprint(w, `{"error":{"message":"compaction not supported"}}`)
				case "interrupted":
					fmt.Fprint(w, `{"object":"response.compaction","output":[`)
				default:
					opaque := "encrypted-only"
					if tc.name == "growth" {
						opaque = strings.Repeat("oversized", 10000)
					}
					fmt.Fprintf(w, `{"object":"response.compaction","output":[{"type":"compaction","encrypted_content":"%s"}]}`, opaque)
				}
			}))
			defer srv.Close()
			cfg := &config.Config{Model: "synthetic", BaseURL: srv.URL + "/v1", APIKey: "fixture", NativeCompaction: tc.name != "disabled", ContextLimit: 40_000}
			lc := llm.ConfigFrom(cfg)
			lc.Backend = llm.BackendTypeOpenAIResponses
			a := &TUIClientAdapter{baseConfig: cfg, client: llm.NewClient(lc, nil)}
			a.state = func() string { return "current state" }
			a.summarize = func(_ context.Context, _, _ string) (string, error) {
				summaries.Add(1)
				return "client fallback", nil
			}
			msgs := userTurn("original objective")
			for i := range 4 {
				id := fmt.Sprintf("id%d", i)
				name := "read_file"
				if i == 0 && tc.name == "local-lore" {
					name = "persona_lore"
				}
				msgs = append(msgs, tui.ChatMessage{Role: "assistant", ToolCalls: []tui.ToolCallInfo{{Name: name, ID: id, Arguments: "{}"}}}, tui.ChatMessage{Role: "tool", Name: name, ToolCallID: id, Content: strings.Repeat("x", 16000)})
			}
			if tc.name == "too-large-input" {
				msgs[0].Content += strings.Repeat("x", 200000)
			}
			msgs = append(msgs, userTurn("keep tail")...)
			before, err := json.Marshal(msgs)
			require.NoError(t, err)
			focus := ""
			if tc.name == "focused" {
				focus = "focus on status"
			}
			outcome, err := a.SummarizeContext(t.Context(), msgs, focus)
			require.Equal(t, tc.probes, probes.Load())
			require.Equal(t, tc.posts, posts.Load())
			require.Equal(t, tc.summaries, summaries.Load())
			after, marshalErr := json.Marshal(msgs)
			require.NoError(t, marshalErr)
			require.Equal(t, before, after)
			if tc.failed {
				require.Error(t, err)
				require.Empty(t, outcome.Messages)
				if tc.name == "growth" {
					require.True(t, errors.Is(err, tui.ErrNothingToSummarize))
				}
				return
			}
			require.NoError(t, err)
			require.Positive(t, outcome.Cut)
			require.NotEqual(t, "tool", msgs[outcome.Cut].Role)
			if tc.name == "native" {
				require.Len(t, outcome.Messages, 2)
				require.Contains(t, outcome.Messages[0].Content, "original objective")
				require.NotContains(t, outcome.Messages[0].Content, "encrypted-only")
				require.NotContains(t, outcome.Messages[0].Content, "xxxxxxxx")
				require.NotNil(t, tui.CurrentBlocks(outcome.Messages[0]))
				require.Contains(t, outcome.Messages[1].Content, "current state")
				require.Equal(t, compact.Estimate(append(outcome.Messages, msgs[outcome.Cut:]...)), outcome.TokensAfter)
			} else {
				require.Contains(t, outcome.Messages[0].Content, "client fallback")
				require.Nil(t, tui.CurrentBlocks(outcome.Messages[0]))
			}
		})
	}
}
