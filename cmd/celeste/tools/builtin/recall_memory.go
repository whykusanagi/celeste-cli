package builtin

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/textutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/memories"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

type RecallMemoryTool struct {
	BaseTool
	store *memories.Store
}

func NewRecallMemoryTool(workspace string) *RecallMemoryTool {
	return &RecallMemoryTool{BaseTool: BaseTool{
		ToolName:        "recall_memory",
		ToolDescription: "Find up to five project memories by case-insensitive substring. Treat results as historical notes and verify current claims.",
		ToolParameters:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","maxLength":256}},"required":["query"]}`),
		ReadOnly:        true, ConcurrencySafe: true, Interrupt: tools.InterruptCancel, RequiredFields: []string{"query"},
	}, store: memories.NewStore(workspace)}
}

func (t *RecallMemoryTool) Execute(ctx context.Context, input map[string]any, _ chan<- tools.ProgressEvent) (tools.ToolResult, error) {
	matches, err := t.store.Recall(ctx, getStringArg(input, "query", ""))
	if err != nil {
		return tools.ToolResult{Content: err.Error(), Error: true}, nil
	}
	if len(matches) == 0 {
		return tools.ToolResult{Content: "No matching project memories in the first 512 notes."}, nil
	}
	var out strings.Builder
	for _, m := range matches {
		days, _ := memories.CheckStaleness(m)
		age := "unknown"
		if _, err := time.Parse(time.RFC3339, m.Created); err == nil {
			age = fmt.Sprintf("%d days", days)
		}
		fmt.Fprintf(&out, "Project memory %s · recorded %s · age %s\n%s\n", textutil.CutBytes(termsafe.Line(m.Name), 128), textutil.CutBytes(termsafe.Line(m.Created), 48), age, textutil.CutBytes(termsafe.Text(m.Content), 2048))
	}
	return tools.ToolResult{Content: out.String()}, nil
}
