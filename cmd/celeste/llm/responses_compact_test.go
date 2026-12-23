package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

const testCompactWindow = `[{"type":"message","id":"retained","role":"user","content":"goal <x>"},{"type":"compaction","id":"cmp_123","encrypted_content":"opaque+/==","extension":9007199254740993},{"type":"configuration_update","id":"after","extra":{"key":"unknown"}}]`

func TestResponsesCompactionScopeAndReplay(t *testing.T) {
	var posts, turns atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		data, _ := io.ReadAll(r.Body)
		var req struct {
			Input               []json.RawMessage
			Model, Instructions string
		}
		if json.Unmarshal(data, &req) != nil || req.Model != "gpt-fixture" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("wrong request")
		}
		switch r.URL.Path {
		case "/v1/responses/compact":
			if posts.Add(1) == 1 {
				if len(req.Input) != 0 {
					t.Error("probe included transcript")
				}
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"empty input"}}`)
				return
			}
			if req.Instructions != "trusted prefix" || !strings.Contains(string(data), "old turn") || strings.Contains(string(data), "previous_response_id") {
				t.Error("bad compact request")
			}
			fmt.Fprintf(w, `{"object":"response.compaction","output":%s}`, testCompactWindow)
		case "/v1/responses":
			if turns.Add(1) == 1 {
				if !strings.Contains(string(data), "opaque+/==") {
					t.Error("missing compact replay")
				}
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":{"message":"cannot decrypt","code":"invalid_encrypted_content","type":"invalid_request_error"}}`)
				return
			}
			if !strings.Contains(string(data), "fallback goal") || strings.Contains(string(data), "opaque+/==") {
				t.Error("expected neutral retry")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"type\":\"response.completed\",\"response\":{\"id\":\"r\",\"status\":\"completed\",\"output\":[]}}\n\n")
		default:
			t.Errorf("unexpected URL %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	cfg := &Config{Model: "gpt-fixture", APIKey: "fixture", BaseURL: srv.URL + "/v1", Profile: "main-profile", NativeCompaction: true}
	b := NewResponsesBackend(cfg)
	c := NewClientWithBackend(cfg, nil, b)
	c.SetSystemPrompt("trusted prefix")
	pb, err := c.CompactResponses(t.Context(), userMsgs("old turn"))
	require.NoError(t, err)
	require.NotNil(t, pb)
	require.Equal(t, int32(2), posts.Load())
	require.NotContains(t, pb.Provider, cfg.Profile)
	msg := tui.AttachProviderBlocks(tui.ChatMessage{Role: "assistant", Content: "fallback goal"}, pb)
	session, err := json.MarshalIndent(tui.SessionMessagesFromChat([]tui.ChatMessage{msg}), "", "  ")
	require.NoError(t, err)
	var saved []config.SessionMessage
	require.NoError(t, json.Unmarshal(session, &saved))
	history := append(tui.ChatMessagesFromSession(saved), tui.ChatMessage{Role: "user", Content: "next"})
	req, replayed := b.request(history, nil)
	require.True(t, replayed)
	input := req.Input.([]json.RawMessage)
	require.Len(t, input, 4)
	var expected []json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(testCompactWindow), &expected))
	canonical, err := tui.NewProviderBlocks("expected", expected)
	require.NoError(t, err)
	require.Equal(t, canonical.Blocks, input[:3], "preserve order, IDs, extension precision and encrypted content")
	require.Contains(t, string(input[3]), "next")
	require.Greater(t, tui.EstimateMessageTokens(history[0]), tui.EstimateMessageTokens(tui.StripProviderBlocks(history)[0]))
	for _, change := range []func(*Config){
		func(v *Config) { v.Model = "other" },
		func(v *Config) { v.BaseURL = srv.URL + "/V1" },
		func(v *Config) { v.Profile = "other" },
		func(v *Config) { v.NativeCompaction = false },
	} {
		v := *cfg
		change(&v)
		req, replayed := NewResponsesBackend(&v).request(history, nil)
		require.False(t, replayed)
		wire, err := json.Marshal(req.Input)
		require.NoError(t, err)
		require.NotContains(t, string(wire), "opaque")
		require.Contains(t, string(wire), "fallback goal")
	}
	_, rejected, fallback, err := b.turn(t.Context(), history, nil, func(StreamEvent) {})
	require.NoError(t, err)
	require.True(t, rejected)
	require.False(t, fallback)
	require.Equal(t, int32(2), turns.Load())
	unscoped := *history[0].ProviderBlocks
	unscoped.Provider = b.providerKey()
	_, replayed = b.request([]tui.ChatMessage{tui.AttachProviderBlocks(history[0], &unscoped)}, nil)
	require.False(t, replayed, "ordinary response keys cannot replay an opaque compact window")
	history[0].Content += "!"
	_, replayed = b.request(history, nil)
	require.False(t, replayed)
	history[0].Content = "fallback goal"
	history[0].ProviderBlocks.Blocks = history[0].ProviderBlocks.Blocks[:2]
	_, replayed = b.request(history, nil)
	require.False(t, replayed, "a truncated window with a surviving compaction item is still unusable")
}

func TestResponsesCompactionFailure(t *testing.T) {
	for _, tc := range []struct {
		name     string
		code     int
		body     string
		fallback bool
	}{
		{"rejection", 400, `{"error":{"message":"Compaction not supported"}}`, true},
		{"missing", 404, `{"error":{"message":"no route"}}`, true},
		{"unrelated", 400, `{"error":{"message":"invalid prompt"}}`, false},
		{"ambiguous", 504, "fixture-private", false},
		{"truncated", 200, `{"object":"response.compaction","output":[`, false},
		{"incomplete", 200, `{"object":"response.compaction","status":"incomplete","output":` + testCompactWindow + `}`, false},
		{"missing ciphertext", 200, `{"object":"response.compaction","output":[{"type":"compaction"}]}`, false},
		{"not compacted", 200, `{"object":"response.compaction","output":[{"type":"message"}]}`, false},
		{"oversized", 200, strings.Repeat(" ", maxCompactBytes+1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				posts.Add(1)
				w.WriteHeader(tc.code)
				fmt.Fprint(w, tc.body)
			}))
			defer srv.Close()
			compactProbes.Store(endpointKey(srv.URL), CompactionSupported)
			defer compactProbes.Delete(endpointKey(srv.URL))
			cfg := &Config{Model: "gpt-test", NativeCompaction: true, BaseURL: srv.URL}
			c := NewClientWithBackend(cfg, nil, NewResponsesBackend(cfg))
			pb, err := c.CompactResponses(t.Context(), userMsgs("secret input"))
			require.Nil(t, pb)
			if tc.fallback {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				require.NotContains(t, err.Error(), "fixture-private")
				require.NotContains(t, err.Error(), "secret input")
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			_, err = c.CompactResponses(ctx, userMsgs("old turn"))
			require.ErrorIs(t, err, context.Canceled)
			require.Equal(t, int32(1), posts.Load())
		})
	}
}
