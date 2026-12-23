package llm

import (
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
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestNativeCompactionSignedReplay(t *testing.T) {
	for _, mode := range []string{"supported", "unsupported", "unsigned", "refusal", "ambiguous", "unrelated"} {
		t.Run(mode, func(t *testing.T) {
			var posts atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if !strings.Contains(strings.Join(r.Header.Values("anthropic-beta"), ","), compactBeta) {
					t.Error("missing compact beta")
				}
				switch r.URL.Path {
				case "/v1/models/claude-x":
					fmt.Fprintf(w, `{"capabilities":{"compaction":{"supported":%t}}}`, mode != "unsupported")
				case "/v1/messages":
					raw, _ := io.ReadAll(r.Body)
					if posts.Add(1) == 1 {
						if !strings.Contains(string(raw), `"compaction":{"type":"summarize"}`) || !strings.Contains(string(raw), "old text") {
							t.Errorf("unexpected request %s", raw)
						}
						if mode == "ambiguous" {
							w.WriteHeader(http.StatusGatewayTimeout)
							fmt.Fprint(w, `{"type":"error","error":{"message":"outcome unknown"}}`)
							return
						}
						if mode == "unrelated" {
							w.WriteHeader(http.StatusBadRequest)
							fmt.Fprint(w, `{"type":"error","error":{"message":"tool compact has invalid parameters"}}`)
							return
						}
						if mode == "refusal" {
							w.WriteHeader(400)
							fmt.Fprint(w, `{"type":"error","error":{"type":"invalid_request_error","message":"compaction unsupported"}}`)
							return
						}
						sig := "signed-content"
						if mode == "unsigned" {
							sig = ""
						}
						fmt.Fprintf(w, `{"stop_reason":"compaction","content":[{"type":"compaction","content":"short summary","signature":%q,"extra":"keep-me"}]}`, sig)
						return
					}
					if !strings.Contains(string(raw), "signed-content") || !strings.Contains(string(raw), "keep-me") || strings.Contains(string(raw), "old text") {
						t.Errorf("bad replay: %s", raw)
					}
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
				default:
					t.Errorf("wrong path %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			cfg := &Config{NativeCompaction: true, APIKey: "test", BaseURL: srv.URL, Model: "claude-x"}
			b, err := NewAnthropicBackend(cfg)
			require.NoError(t, err)
			c := &Client{config: cfg, backend: b}
			text, pb, err := c.CompactAnthropic(t.Context(), []tui.ChatMessage{{Role: "user", Content: "old text"}})
			if mode == "unsigned" || mode == "ambiguous" || mode == "unrelated" {
				require.Equal(t, int32(1), posts.Load())
				require.Error(t, err)
				require.Nil(t, pb)
				return
			}
			require.NoError(t, err)
			if mode != "supported" {
				require.Nil(t, pb)
				if mode == "unsupported" {
					require.Zero(t, posts.Load())
				}
				return
			}
			require.NotNil(t, pb)
			require.Equal(t, "short summary", text)
			msg := tui.AttachProviderBlocks(tui.ChatMessage{Role: "assistant", Content: text}, pb)
			encoded, err := json.Marshal(tui.SessionMessagesFromChat([]tui.ChatMessage{msg}))
			require.NoError(t, err)
			var saved []config.SessionMessage
			require.NoError(t, json.Unmarshal(encoded, &saved))
			restored := tui.ChatMessagesFromSession(saved)
			require.True(t, b.hasCompaction(restored))
			require.False(t, (&AnthropicBackend{config: &Config{Model: "other"}}).hasCompaction(restored))
			stream, _, err := b.open(t.Context(), append(restored, tui.ChatMessage{Role: "user", Content: "next"}), nil)
			require.NoError(t, err)
			require.NoError(t, stream.Close())
			require.Equal(t, int32(2), posts.Load())
		})
	}
}

// A saved signed summary can outlive the profile setting or the provider's
// willingness to replay it. Keep the neutral summary usable in either case.
func TestAnthropicSavedCompactionFallback(t *testing.T) {
	for _, tc := range []struct {
		name    string
		enabled bool
		failure string
	}{
		{"disabled", false, ""},
		{"signature", true, "Invalid `signature` in `compaction` block"},
		{"unrelated", true, "Invalid signature in tool argument compaction_mode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := fakeprovider.NewAnthropic(t)
			if tc.failure != "" {
				srv.Push(fakeprovider.Turn{Status: 400, Body: fmt.Sprintf(`{"type":"error","error":{"type":"invalid_request_error","message":%q}}`, tc.failure)})
			}
			srv.Push(fakeprovider.Turn{Text: "ok"})
			cfg := &Config{APIKey: "fixture", Model: "claude-x", BaseURL: srv.BaseURL(), NativeCompaction: tc.enabled}
			backend, err := NewAnthropicBackend(cfg)
			require.NoError(t, err)
			pb, err := tui.NewProviderBlocks(backend.providerKey(), []json.RawMessage{json.RawMessage(`{"type":"compaction","content":"summary","signature":"opaque"}`)})
			require.NoError(t, err)
			msg := tui.AttachProviderBlocks(tui.ChatMessage{Role: "assistant", Content: "plain summary"}, pb)
			result, err := backend.SendMessageSync(t.Context(), []tui.ChatMessage{msg, {Role: "user", Content: "continue"}}, nil)
			requests := srv.Requests()
			if tc.name == "unrelated" {
				require.Error(t, err)
				require.Len(t, requests, 1)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "ok", result.Content)
			require.True(t, result.BlocksRejected)
			if tc.enabled {
				require.Len(t, requests, 2)
				require.Contains(t, string(requests[0].Raw), "opaque")
			} else {
				require.Len(t, requests, 1)
			}
			plain := requests[len(requests)-1]
			require.NotContains(t, plain.Header.Get("anthropic-beta"), compactBeta)
			require.NotContains(t, string(plain.Raw), "opaque")
			require.Contains(t, string(plain.Raw), "plain summary")
		})
	}
}
