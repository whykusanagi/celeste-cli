package llm

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sashabaranov/go-openai"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/imagefit"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/openaiid"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// Responses API input items (2.0 W8). Field order is fixed by the structs,
// so the same history always encodes to the same bytes (prompt caching).
type respMessage struct {
	Type    string `json:"type"`
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type respContentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type respFunctionCall struct {
	Type      string `json:"type"`
	CallID    string `json:"call_id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type respFunctionCallOutput struct {
	Type   string `json:"type"`
	CallID string `json:"call_id"`
	Output string `json:"output"`
}

// responsesInput converts the history to Responses input items. A message
// whose blocks came from this endpoint and model (key) is sent as its
// recorded output items, in order, instead of its neutral view (2.0 F3
// precedence); replayed reports whether any message was. The system prompt
// is not here: it goes in the request's instructions.
func responsesInput(messages []tui.ChatMessage, key string, lim imagefit.Limits) ([]json.RawMessage, bool) {
	return responsesInputScoped(messages, key, lim, nil)
}

func responsesInputScoped(messages []tui.ChatMessage, key string, lim imagefit.Limits, b *ResponsesBackend) (items []json.RawMessage, replayed bool) {
	add := func(v any) {
		if b, err := json.Marshal(v); err == nil {
			items = append(items, b)
		}
	}
	for _, msg := range messages {
		if b != nil {
			if raw, ok := b.compactReplay(msg); ok {
				items = append(items, raw...)
				replayed = true
				continue
			}
		}
		if raws, ok := tui.ReplayBlocks(msg, key); ok {
			// ReplayBlocks gives us a private slice. Fall back for the
			// whole message if any item requires a scoped window.
			valid := true
			for i, raw := range raws {
				raws[i] = replayItem(raw)
				if raws[i] == nil {
					valid = false
					break
				}
			}
			if valid {
				items = append(items, raws...)
				replayed = true
				continue
			}
		}
		switch msg.Role {
		case "tool":
			add(respFunctionCallOutput{Type: "function_call_output", CallID: msg.ToolCallID, Output: msg.Content})
			if part, name, ok := imagePart(msg.Metadata, lim); ok {
				if part.Type == "input_text" { // the image can't be sent: its note
					add(respMessage{Type: "message", Role: "user", Content: []respContentPart{part}})
				} else {
					add(respMessage{Type: "message", Role: "user", Content: []respContentPart{
						{Type: "input_text", Text: fmt.Sprintf("[Attached image from tool result: %s]", name)},
						part,
					}})
				}
			}
		case "assistant":
			if msg.Content != "" {
				add(respMessage{Type: "message", Role: "assistant", Content: msg.Content})
			}
			for _, tc := range msg.ToolCalls {
				add(respFunctionCall{Type: "function_call", CallID: tc.ID, Name: tc.Name, Arguments: tc.Arguments})
			}
		default: // user, system
			if msg.Role == "user" && len(msg.Images) > 0 {
				var parts []respContentPart
				if msg.Content != "" {
					parts = append(parts, respContentPart{Type: "input_text", Text: msg.Content})
				}
				for _, im := range msg.Images {
					parts = append(parts, respContentPart{Type: "input_image", ImageURL: im.DataURL(), Detail: "auto"})
				}
				add(respMessage{Type: "message", Role: "user", Content: parts})
				continue
			}
			if msg.Content != "" {
				add(respMessage{Type: "message", Role: msg.Role, Content: msg.Content})
			}
		}
	}
	return items, replayed
}

// imagePart returns a tool result's image (metadata type "image") fitted to
// lim as an input_image part, with the file name for the caption; an image
// that can't be fitted comes back as an input_text part carrying the note
// (#239).
func imagePart(md map[string]any, lim imagefit.Limits) (respContentPart, string, bool) {
	img, note, ok := fitToolImage(md, lim)
	if !ok {
		return respContentPart{}, "", false
	}
	if note != "" {
		return respContentPart{Type: "input_text", Text: note}, img.Name, true
	}
	return respContentPart{Type: "input_image", ImageURL: img.DataURL(), Detail: "auto"}, img.Name, true
}

// openAIImageLimits are the image limits for an OpenAI-compatible endpoint:
// no base URL is api.openai.com, and an unknown or local server gets
// Universal (ruling 6).
func openAIImageLimits(baseURL string) imagefit.Limits {
	if baseURL == "" {
		baseURL = openAIDefaultBaseURL
	}
	return imagefit.ForProvider(providers.DetectProvider(baseURL))
}

// replayItem returns a stored output item as an input item. Requests use
// store=false, so OpenAI keeps no items to resolve ids against: every item
// but a reasoning item is sent without its "id". A reasoning item is sent
// byte for byte (its encrypted_content is what the API reads). raw itself
// is never modified (block bytes are read-only, F3).
func replayItem(raw json.RawMessage) json.RawMessage {
	var head struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &head) != nil || head.Type == "reasoning" {
		return raw
	}
	// Compaction items must arrive through compactReplay, never an
	// ordinary response key shared by two profiles on the same model.
	if head.Type == "compaction" {
		return nil
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return raw
	}
	if _, ok := fields["id"]; !ok {
		return raw
	}
	delete(fields, "id")
	out, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	return out
}

// responsesTools converts skill definitions to Responses function tools:
// flat (name, description and parameters next to type) and explicitly not
// strict, because the Responses API defaults function tools to strict
// schemas that celeste's tool schemas do not satisfy.
func responsesTools(tools []tui.SkillDefinition) []openai.Tool {
	var out []openai.Tool
	for _, t := range tools {
		params, err := json.Marshal(t.Parameters)
		if err != nil {
			tui.LogInfo(fmt.Sprintf("Skipping invalid tool '%s': failed to marshal parameters: %v", t.Name, err))
			continue
		}
		fields := map[string]any{"name": t.Name, "parameters": json.RawMessage(params), "strict": false}
		if t.Description != "" {
			fields["description"] = t.Description
		}
		out = append(out, openai.Tool{Type: openai.ToolTypeFunction, Parameters: fields})
	}
	return out
}

// openAIReasoningModel reports an OpenAI model that reasons, takes a
// reasoning effort (reasoning.effort on Responses, reasoning_effort on Chat
// Completions) and accepts include reasoning.encrypted_content: the o1, o3,
// o4 and gpt-5 families, except their -chat variants, plus gpt-6-astra and
// its -YYYY-MM-DD snapshots. Other gpt-6 variants are not included. OpenAI
// rejects encrypted reasoning for non-reasoning models, so this predicate
// gates include and the effort on both APIs.
func openAIReasoningModel(model string) bool {
	m := strings.ToLower(model)
	if strings.Contains(m, "-chat") {
		return false // gpt-5-chat, gpt-5.1-chat-latest: chat variants do not reason
	}
	if openaiid.IsAstra(m) {
		return true
	}
	for _, p := range []string{"o1", "o3", "o4", "gpt-5"} {
		if strings.HasPrefix(m, p) {
			return true
		}
	}
	return false
}

// reasoningEffort maps celeste's thinking level to an OpenAI-style
// reasoning effort (low, medium, high; max is high). "" sends none.
func reasoningEffort(tc ThinkingConfig) string {
	if !tc.Enabled {
		return ""
	}
	switch tc.Level {
	case "low", "medium", "high":
		return tc.Level
	case "max":
		return "high"
	}
	return ""
}

// openAIEffort returns an effort only for enabled reasoning models.
// Astra accepts low, medium, high, xhigh and max without remapping max.
// Other models retain reasoningEffort's mapping; gpt-5-pro takes only high.
// Disabled thinking and unsupported levels send no effort.
func openAIEffort(model string, tc ThinkingConfig) string {
	if !tc.Enabled || !openAIReasoningModel(model) {
		return ""
	}
	if openaiid.IsAstra(model) {
		switch tc.Level {
		case "low", "medium", "high", "xhigh", "max":
			return tc.Level
		}
		return ""
	}
	effort := reasoningEffort(tc)
	if m := strings.ToLower(model); effort != "" && (m == "gpt-5-pro" || strings.HasPrefix(m, "gpt-5-pro-")) {
		return "high"
	}
	return effort
}
