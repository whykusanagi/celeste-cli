package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent/managed"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

// Return both IDs as soon as the review is durable. The MCP server owns
// the live handle. The CLI can inspect the durable ID after a restart.
func (s *Server) runManagedReview(ctx context.Context, cfg *config.Config, goal, ws string) ([]ContentBlock, error) {
	id := newRunID(time.Now())
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	started := make(chan string, 1)
	go func() {
		defer cancel()
		var agentID string
		var last managed.Event
		defer func() {
			if recover() != nil {
				if agentID != "" {
					s.completeRun(id, &BackgroundRun{Status: "failed", AgentRunID: agentID, Error: "managed review stopped unexpectedly"})
				}
			}
			close(started)
		}()
		req := managed.Request{
			Goal: goal, Workspace: ws, MaxTurns: 50,
			Load:  func() (*config.Config, error) { return cfg, nil },
			Usage: s.cost.record,
			Publish: func(e managed.Event) {
				last = e
				if e.Event == "started" {
					agentID = *e.ID
					s.registerRun(id, cancel)
					s.runMu.Lock()
					s.runs[id].AgentRunID = agentID
					s.runMu.Unlock()
					started <- agentID
				}
			},
		}
		exit := managed.Review(runCtx, req, io.Discard)
		if agentID == "" {
			return
		}
		result := &BackgroundRun{AgentRunID: agentID, Status: "completed", Turns: last.Turns, ToolCalls: last.Calls}
		if exit != 0 {
			result.Status = "failed"
			result.Error = "review stopped before completion"
			s.health.record(errors.New(result.Error))
		} else {
			s.health.record(nil)
		}
		if last.Event == "result" {
			b, _ := json.Marshal(last)
			result.Result = string(b)
		}
		s.completeRun(id, result)
	}()
	select {
	case <-ctx.Done():
		cancel()
		return nil, ctx.Err()
	case agentID, ok := <-started:
		if !ok {
			cancel()
			return nil, softError("could not start a managed review")
		}
		b, _ := json.Marshal(map[string]any{"run_id": id, "agent_run_id": agentID, "status": "running", "poll": "celeste_status with run_id=" + id})
		return []ContentBlock{{Type: "text", Text: string(b)}}, nil
	}
}
