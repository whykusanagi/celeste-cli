package ctxmgr_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/compact"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	ctxmgr "github.com/whykusanagi/celeste-cli/v2/cmd/celeste/context"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/prompts"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

func TestContextConsumersAgree(t *testing.T) {
	const text = "分析 the graph 🐡"
	const args = `{"path":"main.go"}`
	msg := tui.ChatMessage{Role: "assistant", Content: text, ToolCalls: []tui.ToolCallInfo{{Name: "read_file", Arguments: args}}}
	saved := config.SessionMessage{Role: "assistant", Content: text, ToolCalls: []config.SessionToolCall{{Name: "read_file", Arguments: args}}}
	require.Equal(t, config.EstimateMessageTokens(saved), compact.EstimateTokens(msg))
	require.Equal(t, tui.EstimateMessageTokens(msg), compact.EstimateTokens(msg))
	p := prompts.PersonaProfile{SystemPrompt: text}
	require.Equal(t, config.EstimateTokens(text), p.Tokens())
	for _, n := range []int{74, 75, 84, 85, 94, 95} {
		tracker := config.NewContextTracker(&config.Session{TokenCount: n}, "test", 100)
		ci := tui.ContextIndicator{}.SetUsage(n, 100)
		require.Equal(t, tracker.GetWarningLevel(), ci.GetWarningLevel())
		require.Equal(t, tracker.Budget.GetWarningLevel(), ci.GetWarningLevel())
	}
	const overhead = 16000
	require.Equal(t, 25000, ctxmgr.ThresholdFor(32000, overhead))
	require.Equal(t, ctxmgr.ThresholdFor(32000, overhead), compact.ThresholdFor(32000, overhead))
	require.Equal(t, overhead+config.EstimateMessageTokens(saved), compact.NewMeter(overhead).Used([]tui.ChatMessage{msg}))
}
