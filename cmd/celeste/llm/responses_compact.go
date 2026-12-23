package llm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/sashabaranov/go-openai"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// Compact output is an indivisible input window, including the retained
// messages, IDs and unknown fields. Ordinary Responses replay strips IDs.
// https://developers.openai.com/api/docs/guides/compaction
const maxCompactBytes = 8 << 20

var errCompactWindow = errors.New("invalid or incomplete OpenAI compact window; history retained")

// Key the canonical window to its original profile and exact endpoint path.
// Include the array itself so a partially restored window cannot be replayed.
// The hash guards against accidental truncation, not deliberate tampering.
func (b *ResponsesBackend) compactKey(items []json.RawMessage) string {
	if !b.config.NativeCompaction || b.config.Model == "" || len(items) == 0 {
		return ""
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	if err := enc.Encode([]string{b.config.Profile, b.baseURL, b.config.Model}); err != nil {
		return ""
	}
	if err := enc.Encode(items); err != nil {
		return ""
	}
	return tui.ResponsesCompactPrefix + hex.EncodeToString(h.Sum(nil))
}

func (b *ResponsesBackend) compactReplay(msg tui.ChatMessage) ([]json.RawMessage, bool) {
	pb := tui.CurrentBlocks(msg)
	if pb == nil || msg.Role != "assistant" || !strings.HasPrefix(pb.Provider, tui.ResponsesCompactPrefix) {
		return nil, false
	}
	return tui.ReplayBlocks(msg, b.compactKey(pb.Blocks))
}

// CompactResponses returns nil without an error only before submission or
// on a definite refusal. Do not bill a second model call on ambiguous errors.
func (c *Client) CompactResponses(ctx context.Context, head []tui.ChatMessage) (*tui.ProviderBlocks, error) {
	c.mu.RLock()
	b, ok := c.backend.(*ResponsesBackend)
	c.mu.RUnlock()
	if !ok || !b.config.NativeCompaction || b.config.Model == "" || len(head) == 0 {
		return nil, nil
	}
	for _, m := range head {
		// A compacted window may retain plaintext input items. The session
		// codec intentionally omits image bytes and local lore on disk.
		if len(m.Images) > 0 || m.Role == "tool" && (m.Name == "persona_lore" || m.Metadata["type"] == "image") {
			return nil, nil
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if b.ProbeCompaction(ctx) != CompactionSupported {
		return nil, ctx.Err()
	}
	original, _ := b.request(head, nil)
	// Send only standalone endpoint fields. Decoding the SDK's []any would
	// round numeric extension fields through float64. Read RawMessages instead.
	data, err := json.Marshal(openai.CompactResponseRequest{
		Model: original.Model, Input: original.Input, Instructions: original.Instructions,
	})
	if err != nil {
		return nil, errCompactWindow
	}
	if len(data) > maxCompactBytes {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, b.config.RequestCap())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(b.baseURL, "/")+"/responses/compact", bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("invalid OpenAI compaction endpoint")
	}
	req.Header.Set("Authorization", "Bearer "+b.config.APIKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := b.httpClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("OpenAI compaction failed; history retained")
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, maxCompactBytes+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(body) > maxCompactBytes || !utf8.Valid(body) {
		return nil, errCompactWindow
	}
	if res.StatusCode != http.StatusOK {
		if compactRefused(res.StatusCode, body) {
			return nil, nil
		}
		return nil, errors.New("OpenAI compaction unsuccessful; history retained")
	}
	return b.compactedBlocks(body)
}

func compactRefused(status int, body []byte) bool {
	var reply struct {
		Error struct {
			Code    string
			Message string
		}
	}
	_ = json.Unmarshal(body, &reply)
	err := &openai.APIError{HTTPStatusCode: status, Code: reply.Error.Code, Message: reply.Error.Message}
	if isUnsupportedEndpoint(err) || isBlocksRejection(err) {
		return true
	}
	return (status == 400 || status == 422) && isCompactionRejection(string(body))
}

func (b *ResponsesBackend) compactedBlocks(body []byte) (*tui.ProviderBlocks, error) {
	var result struct {
		Object     string
		Output     []json.RawMessage
		Status     string
		Error      json.RawMessage
		Incomplete json.RawMessage `json:"incomplete_details"`
	}
	if json.Unmarshal(body, &result) != nil || result.Object != "response.compaction" ||
		result.Status != "" && result.Status != "completed" ||
		result.Error != nil && string(result.Error) != "null" ||
		result.Incomplete != nil && string(result.Incomplete) != "null" {
		return nil, errCompactWindow
	}
	found := false
	for _, raw := range result.Output {
		var item struct {
			Type      string
			Status    string
			Encrypted string `json:"encrypted_content"`
		}
		if json.Unmarshal(raw, &item) != nil || strings.TrimSpace(item.Type) == "" || item.Status == "incomplete" || item.Status == "in_progress" || item.Status == "failed" {
			return nil, errCompactWindow
		}
		if item.Type == "compaction" {
			if strings.TrimSpace(item.Encrypted) == "" {
				return nil, errCompactWindow
			}
			found = true
		}
	}
	if !found {
		return nil, errCompactWindow
	}
	pb, err := tui.NewProviderBlocks(b.compactKey(result.Output), result.Output)
	if err != nil {
		return nil, errCompactWindow
	}
	return pb, nil
}
