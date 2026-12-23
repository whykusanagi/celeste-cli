package builtin

import (
	"context"
	"fmt"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

// Session graph tools are pinned to the workspace selected at launch.
// Root sessions already maintain this private cache on startup. A child
// receives the same scope note but never triggers a write from a query.
// Direct MCP calls use the underlying tools and their own refresh policy.
type sessionGraphTool struct {
	tools.Tool
	indexer *codegraph.Indexer
	refresh chan struct{}
}

func (t sessionGraphTool) Execute(ctx context.Context, input map[string]any, progress chan<- tools.ProgressEvent) (tools.ToolResult, error) {
	if err := t.ValidateInput(input); err != nil {
		return tools.ToolResult{Content: err.Error(), Error: true}, nil
	}
	scope := fmt.Sprintf("Graph workspace %q", t.indexer.WorkspaceName())
	if ws, ok := input["workspace"].(string); ok && ws != "" && ws != "." {
		return tools.ToolResult{Content: scope + " is fixed. Start Celeste in the intended project to query another graph.", Error: true}, nil
	}
	if t.indexer.Pending() {
		return tools.ToolResult{Content: scope + " · Index deferred. Inspect source or ask the user to run /index update.", Error: true}, nil
	}
	note := t.prepare(ctx)
	if err := ctx.Err(); err != nil {
		return tools.ToolResult{}, err
	}
	result, err := t.Tool.Execute(ctx, input, progress)
	result.Content = scope + " · " + note + "\n" + result.Content
	return result, err
}

func (t sessionGraphTool) prepare(ctx context.Context) string {
	if t.refresh != nil {
		select {
		case t.refresh <- struct{}{}:
			defer func() { <-t.refresh }()
		case <-ctx.Done():
			return ""
		}
	}
	if reason := t.indexer.IndexDeferral(); reason != "" {
		return string(reason) + ". Indexing deferred. Cached results may be incomplete. Verify against source or ask the user to run /index update."
	}
	f, err := t.indexer.CheckFreshness(ctx)
	if err != nil {
		return "freshness unknown. Verify against source or run /index update."
	}
	if !f.Stale() {
		return f.String()
	}
	if t.refresh != nil {
		if err := t.indexer.UpdateAutomatic(ctx); err == nil {
			if after, err := t.indexer.CheckFreshness(ctx); err == nil {
				if !after.Stale() {
					return "refreshed"
				}
				f = after
			}
		}
	}
	return f.String() + ". Verify against source or run /index update before relying on these results."
}
