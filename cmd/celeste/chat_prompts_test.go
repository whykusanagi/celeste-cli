package main

import (
	"context"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// The permission bridge tells the chat which run asked and hands it that
// run's Done (2.0 F2e).
func TestPermissionPromptCarriesTheAskingRun(t *testing.T) {
	sent := make(chan tea.Msg, 1)
	fn := permissionPrompt(func(m tea.Msg) { sent <- m })
	owner := tui.RunOwner{Kind: tui.OwnerTurn, Run: 4}
	ctx, cancel := context.WithCancel(tui.WithRunOwner(context.Background(), owner))
	defer cancel()
	got := make(chan tools.PermissionResponse, 1)
	go func() { got <- fn(tools.PermissionRequest{ToolName: "write_file", Context: ctx}) }()
	msg := (<-sent).(tui.PermissionRequestMsg)
	if msg.Owner != owner || msg.Done != ctx.Done() {
		t.Fatalf("request owner %+v done %v, want %+v and the run's Done", msg.Owner, msg.Done, owner)
	}
	msg.Response <- tui.PermissionResponse{Decision: "allow_once"}
	if r := <-got; r.Decision != "allow_once" {
		t.Fatalf("decision = %q", r.Decision)
	}
}

func TestAskPromptCarriesTheAskingRun(t *testing.T) {
	sent := make(chan tea.Msg, 1)
	fn := askPrompt(func(m tea.Msg) { sent <- m })
	owner := tui.RunOwner{Kind: tui.OwnerAgent, Run: 2}
	ctx, cancel := context.WithCancel(tui.WithRunOwner(context.Background(), owner))
	go func() { _, _ = fn(ctx, tools.AskRequest{Question: "q", Options: []tools.AskOption{{Label: "a"}}}) }()
	msg := (<-sent).(tui.AskRequestMsg)
	if msg.Owner != owner || msg.Done == nil {
		t.Fatalf("ask owner %+v done %v, want %+v and the run's Done", msg.Owner, msg.Done, owner)
	}
	cancel()
	select {
	case <-msg.Done:
	case <-time.After(time.Second):
		t.Fatal("Done is not the run's")
	}
}

// Each chat turn's context names it, so its loop's asks do too.
func TestRunTurnTagsItsContext(t *testing.T) {
	_, deps, _ := chatApp(t, fakeprovider.NewOpenAI(t))
	h, _ := deps.adapter.RunTurn(tui.TurnRequest{Run: 7})
	defer h.Cancel()
	if got := tui.RunOwnerFrom(h.(*chatTurn).ctx); got != (tui.RunOwner{Kind: tui.OwnerTurn, Run: 7}) {
		t.Fatalf("turn context owner = %+v", got)
	}
}

// #356: the modal is told when the question expires, so it can show it.
func TestAskPromptCarriesTheDeadline(t *testing.T) {
	sent := make(chan tea.Msg, 1)
	fn := askPrompt(func(m tea.Msg) { sent <- m })
	deadline := time.Now().Add(30 * time.Minute)
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	go func() { _, _ = fn(ctx, tools.AskRequest{Question: "q", Options: []tools.AskOption{{Label: "a"}}}) }()
	msg := (<-sent).(tui.AskRequestMsg)
	if !msg.Deadline.Equal(deadline) {
		t.Fatalf("deadline = %v, want %v", msg.Deadline, deadline)
	}
	msg.Response <- tui.AskResponseMsg{Cancelled: true}
}

// #356: in the chat, the ask tool's question waits past the 45 s default
// tool timeout: its context runs for submit_plan's 30 minutes.
func TestChatAskOutlivesTheDefaultToolTimeout(t *testing.T) {
	srv := fakeprovider.NewOpenAI(t,
		fakeprovider.Turn{ToolCalls: []fakeprovider.ToolCall{{ID: "a", Name: "ask",
			Args: `{"question":"which?","options":[{"label":"x"},{"label":"y"}]}`}}},
		fakeprovider.Turn{Text: "ok"})
	_, deps, _ := chatApp(t, srv)
	var left time.Duration
	deps.registry.SetAskFunc(func(ctx context.Context, _ tools.AskRequest) (tools.AskResponse, error) {
		if d, ok := ctx.Deadline(); ok {
			left = time.Until(d)
		}
		return tools.AskResponse{Selected: []string{"y"}}, nil
	})
	runTurnMsgs(t, deps.adapter, tui.TurnRequest{History: userTurn("ask me"), Tools: true, Run: 1})
	if left < 29*time.Minute {
		t.Fatalf("ask had %v to be answered, want about 30m", left)
	}
}

// Two runs asking at once take turns at the modal; a run that ends while
// it waits is denied, not left blocked.
func TestPermissionPromptOneAtATime(t *testing.T) {
	sent := make(chan tui.PermissionRequestMsg, 4)
	prompt := permissionPrompt(func(m tea.Msg) { sent <- m.(tui.PermissionRequestMsg) })

	first := make(chan tools.PermissionResponse, 1)
	go func() { first <- prompt(tools.PermissionRequest{ToolName: "one"}) }()
	a := <-sent

	ctx, cancel := context.WithCancel(context.Background())
	second := make(chan tools.PermissionResponse, 1)
	go func() { second <- prompt(tools.PermissionRequest{ToolName: "two", Context: ctx}) }()
	select {
	case m := <-sent:
		t.Fatalf("%s was shown while %s was still open", m.ToolName, a.ToolName)
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	if r := <-second; r.Decision != "deny" {
		t.Fatalf("ended run got %q, want deny", r.Decision)
	}

	a.Response <- tui.PermissionResponse{Decision: "allow_once"}
	if r := <-first; r.Decision != "allow_once" {
		t.Fatalf("first got %q", r.Decision)
	}
	third := make(chan tools.PermissionResponse, 1)
	go func() { third <- prompt(tools.PermissionRequest{ToolName: "three"}) }()
	if m := <-sent; m.ToolName != "three" {
		t.Fatalf("next shown %q", m.ToolName)
	}
}

// Asks take turns at the modal the same way.
func TestAskPromptOneAtATime(t *testing.T) {
	sent := make(chan tui.AskRequestMsg, 4)
	ask := askPrompt(func(m tea.Msg) { sent <- m.(tui.AskRequestMsg) })
	go ask(context.Background(), tools.AskRequest{Question: "one"})
	a := <-sent
	go ask(context.Background(), tools.AskRequest{Question: "two"})
	select {
	case m := <-sent:
		t.Fatalf("%q was shown while %q was still open", m.Question, a.Question)
	case <-time.After(50 * time.Millisecond):
	}
	a.Response <- tui.AskResponseMsg{Cancelled: true}
	if m := <-sent; m.Question != "two" {
		t.Fatalf("next shown %q", m.Question)
	}
}
