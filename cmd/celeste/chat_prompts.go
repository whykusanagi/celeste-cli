package main

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// permissionPrompt is the chat's tools.PromptFunc: it shows the permission
// modal through send (p.Send) and blocks until it is answered. It runs off
// the Update goroutine (the loop's Gate). The request names the run that
// asked and carries that run's Done (req.Context), so the chat answers a
// request whose run has ended instead of showing it (2.0 F2e).
//
// The modal shows one request: a second sent while it is open replaced the
// first, whose run then waited forever, or got the answer meant for the
// other. Concurrent runs (subagents, /orch lanes) take turns, and a run that
// ends while waiting is denied rather than left blocked.
func permissionPrompt(send func(tea.Msg)) tools.PromptFunc {
	turn := make(chan struct{}, 1)
	deny := tools.PermissionResponse{Decision: "deny"}
	return func(req tools.PermissionRequest) tools.PermissionResponse {
		var done <-chan struct{}
		if req.Context != nil {
			done = req.Context.Done()
		}
		select {
		case turn <- struct{}{}:
		case <-done:
			return deny
		}
		defer func() { <-turn }()
		ch := make(chan tui.PermissionResponse, 1)
		msg := tui.PermissionRequestMsg{ToolName: req.ToolName, InputSummary: req.InputSummary, RiskLevel: req.RiskLevel, Response: ch}
		msg.Digest, msg.Arguments, msg.Workspace, msg.Files, msg.Forced = req.Review.Digest, req.Review.Arguments, req.Review.Workspace, req.Review.Files, req.Forced
		if req.Context != nil {
			msg.Owner, msg.Done = tui.RunOwnerFrom(req.Context), done
		}
		send(msg)
		select {
		case r, ok := <-ch:
			if !ok {
				return deny
			}
			return tools.PermissionResponse{Decision: r.Decision, Pattern: r.Pattern}
		case <-done:
			return deny
		}
	}
}

// askPrompt is the chat's tools.AskFunc: the ask modal, the same way. It
// also gives up when ctx ends. Like permissionPrompt, concurrent asks take
// turns: the modal shows one, and a second replaced it.
func askPrompt(send func(tea.Msg)) tools.AskFunc {
	turn := make(chan struct{}, 1)
	return func(ctx context.Context, req tools.AskRequest) (tools.AskResponse, error) {
		select {
		case turn <- struct{}{}:
		case <-ctx.Done():
			return tools.AskResponse{Cancelled: true}, ctx.Err()
		}
		defer func() { <-turn }()
		ch := make(chan tui.AskResponseMsg, 1)
		opts := make([]tui.AskOption, 0, len(req.Options))
		for _, o := range req.Options {
			opts = append(opts, tui.AskOption{Label: o.Label, Description: o.Description})
		}
		deadline, _ := ctx.Deadline()
		send(tui.AskRequestMsg{Question: req.Question, Options: opts, MultiSelect: req.MultiSelect, Response: ch,
			Owner: tui.RunOwnerFrom(ctx), Done: ctx.Done(), Deadline: deadline})
		select {
		case r, ok := <-ch:
			if !ok {
				return tools.AskResponse{Cancelled: true}, nil
			}
			return tools.AskResponse{Selected: r.Selected, Cancelled: r.Cancelled}, nil
		case <-ctx.Done():
			return tools.AskResponse{Cancelled: true}, ctx.Err()
		}
	}
}
