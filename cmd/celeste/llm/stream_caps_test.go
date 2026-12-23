package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/require"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

// Streams past the caps: 160 argument deltas of 32 KiB (5 MiB) for one
// call, or one more tool call than a reply may hold. Each stream ends
// normally, so a backend without the caps returns no error.
const (
	floodDeltas    = 160
	floodDeltaSize = 32 << 10
	floodCalls     = 128 // the cap; streams send one more
)

func sseData(w io.Writer, event string, v any) {
	b, _ := json.Marshal(v)
	if event != "" {
		fmt.Fprintf(w, "event: %s\n", event)
	}
	fmt.Fprintf(w, "data: %s\n\n", b)
}

func chatChunk(w io.Writer, delta map[string]any, finish any) {
	sseData(w, "", map[string]any{"id": "c", "object": "chat.completion.chunk", "created": 0, "model": "m",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
}

func chatCall(i int, id, args string) map[string]any {
	call := map[string]any{"index": i, "function": map[string]any{"arguments": args}}
	if id != "" {
		call["id"], call["type"] = id, "function"
		call["function"].(map[string]any)["name"] = "read_file"
	}
	return map[string]any{"tool_calls": []any{call}}
}

func chatServer(t *testing.T, flood bool) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if flood {
			chatChunk(w, chatCall(0, "call_0", ""), nil)
			for range floodDeltas {
				chatChunk(w, chatCall(0, "", strings.Repeat("a", floodDeltaSize)), nil)
			}
		} else {
			for i := range floodCalls + 1 {
				chatChunk(w, chatCall(i, fmt.Sprintf("call_%d", i), "{}"), nil)
			}
		}
		chatChunk(w, map[string]any{}, "tool_calls")
		io.WriteString(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func anthropicServer(t *testing.T, flood bool) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sseData(w, "message_start", map[string]any{"type": "message_start", "message": map[string]any{
			"id": "msg", "type": "message", "role": "assistant", "model": "m", "content": []any{},
			"stop_reason": nil, "stop_sequence": nil, "usage": map[string]any{"input_tokens": 1, "output_tokens": 0}}})
		calls, deltas, size := floodCalls+1, 1, 2
		if flood {
			calls, deltas, size = 1, floodDeltas, floodDeltaSize
		}
		for i := range calls {
			sseData(w, "content_block_start", map[string]any{"type": "content_block_start", "index": i,
				"content_block": map[string]any{"type": "tool_use", "id": fmt.Sprintf("toolu_%d", i), "name": "read_file", "input": map[string]any{}}})
			for range deltas {
				sseData(w, "content_block_delta", map[string]any{"type": "content_block_delta", "index": i,
					"delta": map[string]any{"type": "input_json_delta", "partial_json": strings.Repeat("a", size)}})
			}
			sseData(w, "content_block_stop", map[string]any{"type": "content_block_stop", "index": i})
		}
		sseData(w, "message_delta", map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": "tool_use", "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 1}})
		sseData(w, "message_stop", map[string]any{"type": "message_stop"})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func googleServer(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		parts := make([]any, floodCalls+1)
		for i := range parts {
			parts[i] = map[string]any{"functionCall": map[string]any{"name": "read_file", "args": map[string]any{}}}
		}
		sseData(w, "", map[string]any{"candidates": []any{map[string]any{
			"content": map[string]any{"role": "model", "parts": parts}, "finishReason": "STOP"}}})
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// runAllPaths sends one request on each of b's three paths and returns
// their errors.
func runAllPaths(b LLMBackend) map[string]error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, sync := b.SendMessageSync(ctx, hello, nil)
	return map[string]error{
		"sync":   sync,
		"stream": b.SendMessageStream(ctx, hello, nil, func(StreamChunk) {}),
		"events": b.SendMessageStreamEvents(ctx, hello, nil, func(StreamEvent) {}),
	}
}

// Aikido 806869862: a stream that keeps sending argument deltas or new
// tool-call indices ends with an error at the cap on every backend path.
func TestStreamToolCallCaps(t *testing.T) {
	const tooBig, tooMany = "bytes of tool arguments", "tool calls in one response"
	openaiB := func(url string) LLMBackend { return NewOpenAIBackend(&Config{APIKey: "k", BaseURL: url, Model: "m"}) }
	xaiB := func(url string) LLMBackend {
		b, err := NewXAIBackend(&Config{APIKey: "k", BaseURL: url, Model: "grok-4-1-fast", Timeout: 30}, tools.NewRegistry())
		require.NoError(t, err)
		return b
	}
	anthropicB := func(url string) LLMBackend {
		b, err := NewAnthropicBackend(&Config{APIKey: "k", BaseURL: url, Model: "claude-x", Timeout: 30 * time.Second})
		require.NoError(t, err)
		return b
	}
	googleB := func(url string) LLMBackend {
		b, err := NewGoogleBackend(&Config{APIKey: "k", BaseURL: url, Model: "gemini-test"})
		require.NoError(t, err)
		return b
	}
	cases := []struct {
		name string
		b    LLMBackend
		want string
	}{
		{"openai args", openaiB(chatServer(t, true)), tooBig},
		{"openai calls", openaiB(chatServer(t, false)), tooMany},
		{"xai args", xaiB(chatServer(t, true)), tooBig},
		{"xai calls", xaiB(chatServer(t, false)), tooMany},
		{"anthropic args", anthropicB(anthropicServer(t, true)), tooBig},
		{"anthropic calls", anthropicB(anthropicServer(t, false)), tooMany},
		{"google calls", googleB(googleServer(t)), tooMany},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for path, err := range runAllPaths(c.b) {
				require.Error(t, err, path)
				require.Contains(t, err.Error(), c.want, path)
			}
		})
	}
}

// endlessResponses is a Responses stream: one function call followed by
// argument deltas, or one call more than a reply may hold, then
// response.completed.
type endlessResponses struct {
	flood bool
	sent  int
}

func (s *endlessResponses) Recv() (openai.ResponseStreamEvent, error) {
	var raw string
	n := s.sent
	s.sent++
	switch {
	case s.flood && n == 0:
		raw = `{"type":"response.output_item.added","output_index":0,"item":{"id":"fc_0","type":"function_call","call_id":"call_0","name":"read_file","arguments":""}}`
	case s.flood && n <= floodDeltas:
		raw = `{"type":"response.function_call_arguments.delta","item_id":"fc_0","output_index":0,"delta":"` + strings.Repeat("a", floodDeltaSize) + `"}`
	case !s.flood && n <= floodCalls:
		raw = fmt.Sprintf(`{"type":"response.output_item.added","output_index":%d,"item":{"id":"fc_%d","type":"function_call","call_id":"call_%d","name":"read_file","arguments":""}}`, n, n, n)
	default:
		raw = `{"type":"response.completed","response":{"id":"r","status":"completed","output":[]}}`
	}
	var ev openai.ResponseStreamEvent
	err := json.Unmarshal([]byte(raw), &ev)
	return ev, err
}

func TestResponsesStreamToolCallCaps(t *testing.T) {
	_, err := readResponses(&endlessResponses{flood: true}, func(StreamEvent) {})
	require.Error(t, err)
	require.Contains(t, err.Error(), "bytes of tool arguments")
	_, err = readResponses(&endlessResponses{}, func(StreamEvent) {})
	require.Error(t, err)
	require.Contains(t, err.Error(), "tool calls in one response")
}
