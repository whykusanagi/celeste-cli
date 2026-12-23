package llm

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/anthropics/anthropic-sdk-go/option"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

const compactBeta = "compact-2026-09-04"

func (b *AnthropicBackend) hasCompaction(msgs []tui.ChatMessage) bool {
	for _, m := range msgs {
		if m.Role != "assistant" {
			continue
		}
		blocks, _ := tui.ReplayBlocks(m, b.providerKey())
		for _, raw := range blocks {
			var h struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &h) == nil && h.Type == "compaction" {
				return true
			}
		}
	}
	return false
}

// CompactAnthropic returns nil blocks only if no compaction was requested,
// or the endpoint explicitly refused it. Never issue a second summary after
// an ambiguous timeout or an invalid successful response.
func (c *Client) CompactAnthropic(ctx context.Context, head []tui.ChatMessage) (string, *tui.ProviderBlocks, error) {
	c.mu.RLock()
	b, ok := c.backend.(*AnthropicBackend)
	c.mu.RUnlock()
	if !ok || !b.config.NativeCompaction || len(head) == 0 {
		return "", nil, nil
	}
	model := b.config.Model
	if model == "" || strings.ContainsAny(model, "/\\") || model == "." || model == ".." {
		return "", nil, nil
	}
	opts := []option.RequestOption{option.WithHeader("anthropic-beta", compactBeta), option.WithMaxRetries(0)}
	var info struct {
		Capabilities struct {
			Compaction json.RawMessage `json:"compaction"`
		} `json:"capabilities"`
	}
	if err := b.client.Get(ctx, "v1/models/"+url.PathEscape(model), nil, &info, opts...); err != nil {
		return "", nil, ctx.Err()
	}
	var capability struct {
		Supported bool `json:"supported"`
	}
	raw := info.Capabilities.Compaction
	if string(raw) != "true" && (json.Unmarshal(raw, &capability) != nil || !capability.Supported) {
		return "", nil, nil
	}
	req, extra := b.prepare(head, c.GetSkills())
	opts = append(opts, extra...)
	opts = append(opts, option.WithJSONSet("compaction", map[string]string{"type": "summarize"}))
	var reply struct {
		Stop    string            `json:"stop_reason"`
		Content []json.RawMessage `json:"content"`
	}
	if err := b.client.Post(ctx, "v1/messages", req.params, &reply, opts...); err != nil {
		if body, bad := anthropicBadRequest(err); bad && isCompactionRejection(body) {
			return "", nil, nil
		}
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		return "", nil, errors.New("provider compaction failed; history retained")
	}
	var block struct{ Type, Content, Signature string }
	if reply.Stop != "compaction" || len(reply.Content) != 1 || json.Unmarshal(reply.Content[0], &block) != nil || block.Type != "compaction" || strings.TrimSpace(block.Content) == "" || strings.TrimSpace(block.Signature) == "" {
		return "", nil, errors.New("invalid signed compaction response; history retained")
	}
	pb, err := tui.NewProviderBlocks(b.providerKey(), reply.Content)
	return block.Content, pb, err
}

var compactionField = regexp.MustCompile(`\bcompaction\b`)

// Only an explicit refusal of the feature permits a second summary request.
// A tool argument named "compact" or an unrelated 400 isn't such a refusal.
func isCompactionRejection(body string) bool {
	var failure struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(body), &failure) != nil {
		return false
	}
	message := strings.ToLower(failure.Error.Message)
	if !compactionField.MatchString(message) && !strings.Contains(message, compactBeta) {
		return false
	}
	// Providers may quote the offending field, e.g. Invalid `signature`.
	message = strings.NewReplacer("`", "", "'", "", "\"", "").Replace(message)
	for _, hint := range []string{"unsupported", "not supported", "does not support", "unknown", "not available", "not enabled", "not permitted", "unrecognized", "unexpected field", "invalid signature"} {
		if strings.Contains(message, hint) {
			return true
		}
	}
	return false
}
