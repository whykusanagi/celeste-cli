package compact

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestResumedSummaryKeepsFirstRealReply(t *testing.T) {
	const evidence = "Verifier rejected the stale revision."
	for _, kind := range []string{"local", "native", "native-state", "ack"} {
		t.Run(kind, func(t *testing.T) {
			head := SummaryMessages("Initial objective", "", kind == "ack")
			if strings.HasPrefix(kind, "native") {
				head[0].Role = "assistant"
				pb, err := tui.NewProviderBlocks("anthropic", []json.RawMessage{json.RawMessage(`{"type":"compaction","content":"Initial objective","signature":"example"}`)})
				if err != nil {
					t.Fatal(err)
				}
				head[0] = tui.AttachProviderBlocks(head[0], pb)
				if kind == "native-state" {
					head = append(head, StateMessage(RenderState(nil, nil, "stale voice rule")))
				}
			}
			if kind == "ack" {
				head = append(head, tui.ChatMessage{Role: "user", Content: "Check again"})
			}
			head = append(head, tui.ChatMessage{Role: "assistant", Content: evidence})
			data, err := json.Marshal(tui.SessionMessagesFromChat(head))
			if err != nil {
				t.Fatal(err)
			}
			var saved []config.SessionMessage
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			restored := tui.ChatMessagesFromSession(saved)
			if kind == "native-state" {
				wire := NativeHead(restored)
				if len(wire) != 2 || tui.CurrentBlocks(wire[0]) == nil || wire[1].Content != evidence || !strings.Contains(restored[1].Content, "stale voice rule") {
					t.Fatal("native input lost evidence, lost its signature or changed history")
				}
			}
			prompt, prev := summaryPrompt(restored, "")
			if !prev || !strings.Contains(prompt, "Initial objective") || strings.Count(prompt, evidence) != 1 || strings.Contains(prompt, "stale voice rule") || strings.Contains(prompt, "Understood. Continuing") {
				t.Errorf("resumed summary lost evidence or repeated generated state: %s", prompt)
			}
			last := tui.ChatMessage{Role: "user", Content: "Continue."}
			if !summarizable(append(restored, last), EstimateTokens(last), 1) {
				t.Error("skipped real evidence at threshold")
			}
			if kind == "native-state" && summarizable(append(restored[:2:2], last), EstimateTokens(last), 1) {
				t.Error("previous state triggered compaction by itself")
			}
		})
	}
}
