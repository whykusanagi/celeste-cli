package fakeprovider

import (
	"encoding/json"
	"net/http"
	"testing"
)

// NewAnthropic serves POST /v1/messages as a streaming Anthropic endpoint.
// Pair it with llm.Config{Backend: llm.BackendTypeAnthropic}.
func NewAnthropic(t testing.TB, turns ...Turn) *Server {
	return newServer(t, "", writeAnthropic, turns)
}

// AnthropicImageLimit makes s answer 400 "image exceeds 5 MB maximum", as the
// real API does, to any request carrying a base64 image whose data is longer
// than n, wherever the image block sits (a message or a tool_result).
func AnthropicImageLimit(s *Server, n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reject = func(body map[string]any) string {
		if !hasImageOver(body["messages"], n) {
			return ""
		}
		return `{"type":"error","error":{"type":"invalid_request_error","message":"image exceeds 5 MB maximum"}}`
	}
}

// hasImageOver walks decoded JSON for an image block with source.data
// longer than n.
func hasImageOver(v any, n int) bool {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			if hasImageOver(e, n) {
				return true
			}
		}
	case map[string]any:
		if v["type"] == "image" {
			if src, ok := v["source"].(map[string]any); ok {
				if data, ok := src["data"].(string); ok && len(data) > n {
					return true
				}
			}
		}
		for _, e := range v {
			if hasImageOver(e, n) {
				return true
			}
		}
	}
	return false
}

func writeAnthropic(w http.ResponseWriter, turn Turn) {
	WriteAnthropic(w, turn, map[string]int{"input_tokens": 100, "output_tokens": 0})
}

// WriteAnthropic streams a turn with request-dependent message_start usage
// from a custom test handler. The final delta reports output tokens only.
func WriteAnthropic(w http.ResponseWriter, turn Turn, usage map[string]int) {
	w.Header().Set("Content-Type", "text/event-stream")
	message := map[string]any{
		"id": "msg_fake", "type": "message", "role": "assistant", "model": "fake-model",
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": usage,
	}
	if turn.Transformations != "" {
		message["input_transformations"] = json.RawMessage(turn.Transformations)
	}
	sse(w, "message_start", map[string]any{"type": "message_start", "message": message})
	idx := 0
	block := func(start map[string]any, deltas ...map[string]any) {
		sse(w, "content_block_start", map[string]any{"type": "content_block_start", "index": idx, "content_block": start})
		for _, d := range deltas {
			sse(w, "content_block_delta", map[string]any{"type": "content_block_delta", "index": idx, "delta": d})
		}
		sse(w, "content_block_stop", map[string]any{"type": "content_block_stop", "index": idx})
		idx++
	}
	if th := turn.Thinking; th != nil {
		block(map[string]any{"type": "thinking", "thinking": "", "signature": ""},
			map[string]any{"type": "thinking_delta", "thinking": th.Text},
			map[string]any{"type": "signature_delta", "signature": th.Signature})
	}
	if turn.RedactedThinking != "" {
		block(map[string]any{"type": "redacted_thinking", "data": turn.RedactedThinking})
	}
	if turn.Text != "" {
		block(map[string]any{"type": "text", "text": ""}, map[string]any{"type": "text_delta", "text": turn.Text})
	}
	for _, tc := range turn.ToolCalls {
		block(map[string]any{"type": "tool_use", "id": tc.ID, "name": tc.Name, "input": map[string]any{}},
			map[string]any{"type": "input_json_delta", "partial_json": tc.Args})
	}
	stop := "end_turn"
	if len(turn.ToolCalls) > 0 {
		stop = "tool_use"
	}
	sse(w, "message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": 10}})
	sse(w, "message_stop", map[string]any{"type": "message_stop"})
}
