package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/compact"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	ctxmgr "github.com/whykusanagi/celeste-cli/v2/cmd/celeste/context"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/hooks"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/jev"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/llm"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/prompts"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/steer"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// mailbox is an unbounded FIFO from a chat turn's goroutines to the Bubble
// Tea program. put never blocks, so the loop, its hooks and its tools never
// wait on the UI, and nothing blocks after the program quits and stops
// reading. One reader at a time: the command chain in reader.
type mailbox struct {
	mu     sync.Mutex
	queue  []tea.Msg
	closed bool
	ready  chan struct{} // capacity 1: a put or close since the last wait
}

func newMailbox() *mailbox { return &mailbox{ready: make(chan struct{}, 1)} }

func (b *mailbox) put(msg tea.Msg) {
	b.mu.Lock()
	if !b.closed {
		b.queue = append(b.queue, msg)
	}
	b.mu.Unlock()
	b.signal()
}

// close ends the mailbox: later puts are dropped; get drains what is left.
func (b *mailbox) close() {
	b.mu.Lock()
	b.closed = true
	b.mu.Unlock()
	b.signal()
}

func (b *mailbox) signal() {
	select {
	case b.ready <- struct{}{}:
	default:
	}
}

// get returns the next message, or ok=false once the mailbox is closed and
// empty.
func (b *mailbox) get() (tea.Msg, bool) {
	for {
		b.mu.Lock()
		if len(b.queue) > 0 {
			msg := b.queue[0]
			b.queue[0] = nil
			b.queue = b.queue[1:]
			b.mu.Unlock()
			return msg, true
		}
		closed := b.closed
		b.mu.Unlock()
		if closed {
			return nil, false
		}
		<-b.ready
	}
}

// reader is the command that delivers the next message of run, wrapped with
// the command that reads the one after it (nil after TurnDoneMsg).
func (b *mailbox) reader(run uint64) tea.Cmd {
	return func() tea.Msg {
		msg, ok := b.get()
		if !ok {
			return nil
		}
		var next tea.Cmd
		if _, done := msg.(tui.TurnDoneMsg); !done {
			next = b.reader(run)
		}
		return tui.TurnEventMsg{Run: run, Msg: msg, Next: next}
	}
}

// chatTurn is one user turn on the loop (a tui.TurnHandle).
type chatTurn struct {
	loop      *loop.Loop
	ctx       context.Context
	cancel    context.CancelFunc
	box       *mailbox
	compactor *chatCompactor // nil without a context window
	model     string         // for costs and the log; set on the Update goroutine
	endpoint  string         // for the log
	msgs      int            // pump goroutine only: the last snapshot's length, for the log
	compacted bool           // pump goroutine only: a prune since the last snapshot
	start     sync.Once
}

func (t *chatTurn) Steer(text string) { t.loop.Steer(text) }
func (t *chatTurn) Cancel()           { t.cancel() }

// Leftover takes the steers the loop has not joined. doneMsg already took
// the ones queued when the run ended; this catches an Enter that landed
// after that, before the app handled TurnDoneMsg (Loop.TakeSteers is safe
// from any goroutine).
func (t *chatTurn) Leftover() []string { return t.loop.TakeSteers() }

// RunTurn implements tui.TurnRunner. It only builds the turn; the returned
// command starts the run on its own goroutine and delivers the first event.
// The run's context is a child of the chat's life context, so quitting
// cancels it.
func (a *TUIClientAdapter) RunTurn(req tui.TurnRequest) (tui.TurnHandle, tea.Cmd) {
	// A model switch since the last turn may have changed the window: the
	// persona follows it before this turn's first request (W5 guard).
	a.followWindow()
	ctx, cancel := context.WithCancel(a.lifeContext())
	// Its permission and ask requests name this turn (2.0 F2e).
	ctx = tui.WithRunOwner(ctx, tui.RunOwner{Kind: tui.OwnerTurn, Run: req.Run})
	cfg := a.client.GetConfig()
	t := &chatTurn{ctx: ctx, cancel: cancel, box: newMailbox(), model: cfg.Model, endpoint: cfg.BaseURL, msgs: len(req.History)}
	t.loop = a.newTurnLoop(req, t)
	if n := a.takePersonaNotice(); n != "" {
		t.box.put(tui.PersonaNoticeMsg{Text: prompts.NoticePrefix + n})
	}
	// The tool set fitted to a small window says so once (#310).
	a.client.GetSkills() // the fit this turn starts on
	if n := a.client.TakeToolNotice(); n != "" && req.Tools {
		t.box.put(tui.PersonaNoticeMsg{Text: prompts.NoticePrefix + n})
	}
	read := t.box.reader(req.Run)
	return t, func() tea.Msg {
		t.start.Do(func() {
			if !a.beginRun() {
				t.box.put(tui.TurnDoneMsg{Stop: string(loop.StopInterrupted)})
				t.box.close()
				return
			}
			// The loop starts from the history the chat sends, without
			// empty text-only replies: every snapshot drops them
			// (withoutEmptyReplies), so the input must too, or a legacy
			// one would shift SyncLLM's positions.
			go a.runTurn(t, withoutEmptyReplies(req.History))
		})
		return read()
	}
}

// newTurnLoop configures one turn's loop: the chat's limits (the turn cap
// is max_tool_iterations), the modal as Gate, UserPromptSubmit, the
// adapter's pruning (with Jev shadow scoring) when the window is known, and
// tool metadata for vision models.
func (a *TUIClientAdapter) newTurnLoop(req tui.TurnRequest, t *chatTurn) *loop.Loop {
	lim := loop.DefaultLimits()
	if a.baseConfig != nil && a.baseConfig.MaxToolIterations > 0 {
		lim.MaxTurns = a.baseConfig.MaxToolIterations
	}
	if req.ChatBudget > 0 && req.ChatBudget <= tui.MaxChatBudget {
		lim.MaxTurns = req.ChatBudget
	}
	lim.KeepToolMetadata = true
	l := &loop.Loop{
		Client:       chatLLM{client: a.client, tools: req.Tools},
		Tools:        a.registry,
		Limits:       lim,
		Gate:         a.gate,
		SessionID:    fmt.Sprintf("tui-%d", os.Getpid()), // spill directory, as before
		SpillCounter: &a.spillSeq,
		CheckPrompt:  a.checkPrompt,
		Refuse:       planRefusal(a.plan, a.registry),
	}
	goal := lastUserText(req.History)
	var st loop.Steering
	if s := a.steering(); s != nil {
		// The watchdog judges progress against this turn's prompt.
		s.SetGoal(goal)
		st = s
	}
	// An approved plan's progress reminder rides on the same hook (#325).
	l.Steering = withPlanProgress(st, a.plan)
	if a.baseConfig != nil {
		// Built here, on the Update goroutine; Jev is asked on the run's.
		ws, _ := os.Getwd()
		l.Advisor = steer.NewToolGate(a.baseConfig.JevGateMode(), ws, func() string { return goal }, tui.LogInfo)
	}
	if req.Window > 0 {
		// Jev is resolved here, on the Update goroutine, once per turn.
		// The meter counts the system prompt and tool schemas (#234);
		// the schemas are re-counted before each request, since approving
		// a plan mid-turn offers the full set from then on (#360).
		system := ctxmgr.EstimateTokens(a.client.SystemPrompt())
		client := l.Client
		overhead := func() int { return system + compact.DefinitionTokens(client.GetSkills()) }
		jevMode := config.ModeOff
		if a.baseConfig != nil {
			jevMode = a.baseConfig.JevPruneMode()
		}
		t.compactor = &chatCompactor{a: a, window: req.Window, meter: compact.NewMeter(overhead()), overhead: overhead, jev: a.jevShadow(), jevMode: jevMode}
		// Pin overflow recovery settings on the Update goroutine.
		// Its lazy small-model client is independent of a background
		// /compact and subsequent profile switches.
		if a.baseConfig != nil {
			cfg := *a.baseConfig
			cfg.ContextLimit = req.Window
			t.compactor.summary = &TUIClientAdapter{baseConfig: &cfg, client: a.client, state: a.state, hooks: a.hooks}
		}
		l.Compact = t.compactor
	}
	return l
}

// lastUserText is the newest visible user message: the turn's prompt.
func lastUserText(history []tui.ChatMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if hidden, _ := m.Metadata["hidden"].(bool); m.Role == "user" && !hidden {
			return m.Content
		}
	}
	return ""
}

// runTurn is the turn's goroutine. A Stop hook's deny continues the turn
// once, while turns remain; the continuation joins the history hidden, as
// the Stop hook's instruction, not the user's words.
func (a *TUIClientAdapter) runTurn(t *chatTurn, history []tui.ChatMessage) {
	defer a.endRun()
	defer t.box.close()
	defer t.cancel()
	maxTurns := t.loop.Limits.MaxTurns
	turnsLeft := maxTurns
	continued := false
	for {
		t.loop.Limits.MaxTurns = turnsLeft // >= 1: stopHook stops at 0
		msgs, res, err := a.runOnce(t, history)
		turnsLeft -= res.Turns
		if t.compacted || res.HistoryEdited {
			// The run edited its history (a prune, rejected provider blocks
			// stripped) and ended before its next snapshot (an error, an
			// interrupt, a guard): the chat takes the edited history.
			t.compacted = false
			t.box.put(tui.HistoryMsg{History: withoutEmptyReplies(msgs)})
		}
		if err == nil && res.StopReason == loop.StopDone {
			if next := a.stopHook(t, res.FinalText, continued, turnsLeft); next != "" {
				continued = true
				msg := tui.ChatMessage{Role: "user", Content: next, Timestamp: time.Now(),
					Metadata: map[string]any{"hidden": true, tui.MetaPromptHookDone: true}}
				t.box.put(tui.StopContinueMsg{Message: msg, Reason: next})
				history = append(withoutEmptyReplies(msgs), msg)
				continue
			}
		}
		res.Turns = maxTurns - turnsLeft // the whole user turn, Stop continuations included
		t.box.put(a.doneMsg(t, res, err))
		return
	}
}

// stopHook asks Stop hooks whether a finished turn may end, and returns the
// instruction to continue with, or "" to finish. A deny is honoured once per
// user turn and only while turns remain (the agent and MCP chat rule);
// later ones are reported in the chat and ignored. An interrupted turn ends
// as interrupted: Stop does not fire, and Esc while it runs cuts it short
// without a warning and ignores its answer.
func (a *TUIClientAdapter) stopHook(t *chatTurn, final string, continued bool, turnsLeft int) string {
	if !a.hooks.Has(hooks.EventStop) || t.ctx.Err() != nil {
		return ""
	}
	t.box.put(tui.StopHookStartMsg{})
	ctx := hooks.WithWarn(t.ctx, func(msg string) {
		if t.ctx.Err() == nil {
			tui.LogInfo(msg)
			t.box.put(tui.HookWarningMsg{Text: msg})
		}
	})
	out := a.hooks.Stop(ctx, final)
	if t.ctx.Err() != nil {
		return ""
	}
	instr, warning := hooks.StopContinuation(out, continued, turnsLeft,
		hooks.StopScope{Event: "Stop", Actor: "the chat", Unit: "turn"})
	if warning != "" {
		t.box.put(tui.HookWarningMsg{Text: warning})
	}
	return instr
}

// runOnce runs the loop once while a pump turns its events into the chat's
// messages. The pump reads until EventDone, so Run never waits on it for
// long, and <-pumped orders every message before what the caller puts next.
func (a *TUIClientAdapter) runOnce(t *chatTurn, history []tui.ChatMessage) ([]tui.ChatMessage, loop.Result, error) {
	events := t.loop.Events()
	pumped := make(chan struct{})
	go func() {
		defer close(pumped)
		first := true
		for ev := range events {
			for _, msg := range a.translate(t, ev, &first) {
				t.box.put(msg)
			}
			if ev.Kind == loop.EventDone {
				return
			}
		}
	}()
	msgs, res, err := t.loop.Run(t.ctx, history)
	<-pumped
	return msgs, res, err
}

// translate turns one loop event into the chat's messages, on the pump
// goroutine: it touches only the turn, the thread-safe cost tracker and the
// log file (requests and responses, as the chat logged them before the loop).
func (a *TUIClientAdapter) translate(t *chatTurn, ev loop.Event, first *bool) []tea.Msg {
	switch ev.Kind {
	case loop.EventTurnStart:
		*first = true
		tui.LogInfo(fmt.Sprintf("→ Sending request to: %s (model: %s)", t.endpoint, t.model))
		// Read per request: approving a plan mid-turn changes the
		// offered set for the rest of the turn (#360).
		tui.LogLLMRequest(t.msgs, len(t.loop.Client.GetSkills()))
		return []tea.Msg{tui.TurnStartMsg{Turn: ev.Turn}}
	case loop.EventThinking:
		return []tea.Msg{tui.ThinkingMsg{Delta: ev.Text}}
	case loop.EventTextDelta:
		chunk := tui.StreamChunkMsg{Chunk: tui.StreamChunk{Content: ev.Text, IsFirst: *first}}
		*first = false
		return []tea.Msg{chunk}
	case loop.EventAssistant:
		tui.LogLLMResponse(len(ev.Text), len(ev.ToolNames) > 0)
		for _, name := range ev.ToolNames {
			tui.LogInfo("LLM requested tool call: " + name)
		}
		usage := a.recordUsage(t.model, ev.Usage)
		if len(ev.ToolNames) == 0 {
			return []tea.Msg{tui.StreamDoneMsg{FullContent: ev.Text, FinishReason: "stop", Usage: usage}}
		}
		return []tea.Msg{tui.ToolTurnMsg{Text: ev.Text, Usage: usage}}
	case loop.EventPromptsChecked, loop.EventCallsRecorded, loop.EventTurnEnd:
		t.msgs = len(ev.History)
		t.compacted = false
		return []tea.Msg{tui.HistoryMsg{History: withoutEmptyReplies(ev.History)}}
	case loop.EventToolStart:
		return []tea.Msg{tui.ToolStartMsg{ID: ev.Call.ID, Name: ev.Call.Name, Args: ev.Call.Input, Started: ev.At}}
	case loop.EventToolResult:
		return []tea.Msg{tui.ToolResultMsg{ID: ev.Call.ID, Name: ev.Call.Name, Content: ev.Text, IsError: ev.IsError, Metadata: ev.Metadata}}
	case loop.EventCompacted:
		t.compacted = true
		msg := t.compactor.nextNotice()
		if msg.Summary != nil {
			t.msgs += len(msg.Summary.Messages) - msg.Summary.Cut
		}
		return []tea.Msg{msg}
	case loop.EventSteered:
		return []tea.Msg{tui.SteeredMsg{Message: ev.Msg}}
	case loop.EventPromptBlocked, loop.EventSteerBlocked:
		return []tea.Msg{tui.PromptBlockedMsg{Reason: ev.Text, Content: ev.Msg.Content, Timestamp: ev.Msg.Timestamp, Steer: ev.Kind == loop.EventSteerBlocked}}
	case loop.EventNotice:
		return []tea.Msg{tui.HookWarningMsg{Text: ev.Text}}
	case loop.EventRuleInterrupt:
		// The provider billed the dropped reply: it counts in the cost,
		// but not as a turn.
		a.recordDroppedUsage(t.model, ev.Usage)
		return []tea.Msg{tui.RuleInterruptMsg{Source: ev.Text}}
	case loop.EventRule:
		return []tea.Msg{tui.RuleReminderMsg{Source: ev.Text, Message: ev.Msg}}
	}
	return nil
}

// withoutEmptyReplies drops text-only assistant messages with no text. The
// loop records an empty reply; the chat never added one to its history (it
// shows a system line instead), and some providers reject an empty
// assistant message on the next send. Every snapshot is filtered the same
// way, so the chat's positions still line up for SyncLLM.
func withoutEmptyReplies(history []tui.ChatMessage) []tui.ChatMessage {
	out := make([]tui.ChatMessage, 0, len(history))
	for _, m := range history {
		if tui.IsEmptyReply(m) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (a *TUIClientAdapter) recordUsage(model string, u *llm.TokenUsage) *tui.TokenUsage {
	if u == nil {
		return nil
	}
	tui.LogInfo("  " + usageLine(u))
	if a.costTracker != nil {
		a.costTracker.RecordUsage(model, u.CostUsage())
		if summary := a.costTracker.GetSummary(); summary.TotalCostUSD > 0 {
			tui.LogInfo(fmt.Sprintf("Session cost: $%.4f (%d turns)", summary.TotalCostUSD, summary.Turns))
		}
	}
	return &tui.TokenUsage{PromptTokens: u.PromptTokens, CompletionTokens: u.CompletionTokens, TotalTokens: u.TotalTokens}
}

// recordDroppedUsage adds a dropped reply's usage (real or estimated) to
// the session cost without counting a turn.
func (a *TUIClientAdapter) recordDroppedUsage(model string, u *llm.TokenUsage) {
	if u == nil || a.costTracker == nil {
		return
	}
	note := ""
	if u.Estimated {
		note = " (estimated)"
	}
	tui.LogInfo(fmt.Sprintf("  Dropped reply usage%s: %d prompt + %d completion tokens", note, u.PromptTokens, u.CompletionTokens))
	a.costTracker.RecordCost(model, u.CostUsage())
}

// usageLine is the log line for one request's usage, with the cache reads
// and writes when there are any (#312).
func usageLine(u *llm.TokenUsage) string {
	cache := ""
	if u.CacheReadTokens > 0 || u.CacheWriteTokens > 0 {
		cache = fmt.Sprintf(" (cache read %d, cache write %d)", u.CacheReadTokens, u.CacheWriteTokens)
	}
	return fmt.Sprintf("Usage: %d prompt%s + %d completion = %d tokens", u.PromptTokens, cache, u.CompletionTokens, u.TotalTokens)
}

// SessionCost implements tui.SessionCoster: the chat's priced usage so far,
// for /costs.
func (a *TUIClientAdapter) SessionCost() tui.SessionCost {
	if a.costTracker == nil {
		return tui.SessionCost{}
	}
	s := a.costTracker.GetSummary()
	return tui.SessionCost{
		Input: s.TotalInput, Output: s.TotalOutput,
		CacheRead: s.TotalCacheRead, CacheWrite: s.TotalCacheWrite,
		USD: s.TotalCostUSD, Requests: s.Requests, Unpriced: s.Unpriced,
	}
}

// doneMsg ends the turn: why it stopped, the text for a cap or guard, the
// steers no run joined, and whether pruning left the history too big.
func (a *TUIClientAdapter) doneMsg(t *chatTurn, res loop.Result, err error) tui.TurnDoneMsg {
	done := tui.TurnDoneMsg{Stop: string(res.StopReason), Leftover: t.loop.TakeSteers()}
	if t.compactor != nil {
		done.Summarize = err == nil && t.compactor.over.Load()
	}
	lim := t.loop.Limits
	switch res.StopReason {
	case loop.StopError:
		done.Err = err
		tui.LogInfo(fmt.Sprintf("LLM error: %v", err))
		tui.LogInfo("  Endpoint: " + t.endpoint)
		tui.LogInfo("  Model: " + t.model)
	case loop.StopCap:
		done.Notice = fmt.Sprintf("Warning: Tool loop stopped after %d turn(s). Chat limit reached. /continue [N] resumes unfinished work. /budget shows chat limits. Agent --max-turns is separate.", res.Turns)
	case loop.StopIdentical:
		done.Notice = fmt.Sprintf("Warning: Stopped: the model made the identical tool call %d times in a row (stuck loop). Send another message (or rephrase the goal) to continue.", lim.IdenticalCalls)
	case loop.StopProgress:
		done.Notice = fmt.Sprintf("Warning: Stopped: the tools returned the same results %d turns in a row. Send another message (or rephrase the goal) to continue.", lim.NoProgressTurns)
	case loop.StopInvalidArgs:
		done.Notice = "Warning: Stopped: the model kept sending invalid tool arguments. Send another message to continue."
	}
	return done
}

// chatLLM is the chat's loop.LLM: the shared client, offering no tools when
// the chat has them off (NSFW mode, a provider without function calling),
// and only the plan-mode tools while plan mode is on (the client's tool
// filter reads it per request, so an approval mid-turn offers the full set
// on the next one).
type chatLLM struct {
	client *llm.Client
	tools  bool
}

func (c chatLLM) SendMessageStreamEvents(ctx context.Context, msgs []tui.ChatMessage, defs []tui.SkillDefinition, cb llm.StreamEventCallback) error {
	return c.client.SendMessageStreamEvents(ctx, msgs, defs, cb)
}

func (c chatLLM) GetSkills() []tui.SkillDefinition {
	if !c.tools {
		return []tui.SkillDefinition{} // none offered, so none run (loop.LLM)
	}
	return c.client.GetSkills()
}

// chatCompactor is the chat's loop.Compactor: before every request it
// prunes old tool results through compactWith (jev_prune scoring
// included), and records when pruning was not enough, so the chat writes a
// summary when the turn ends. A provider overflow cannot wait until then.
type chatCompactor struct {
	a       *TUIClientAdapter
	jev     *jev.Client // the scorer, resolved when the turn started; nil: off
	jevMode string      // jev_prune when the turn started: "on" scores in the loop
	window  int
	meter   *compact.Meter // Run's goroutine only (#234)
	// overhead is the fixed tokens of the next request (system prompt and
	// the tool definitions it offers); nil keeps the meter's (#360).
	overhead func() int
	summary  *TUIClientAdapter
	// One notice per EventCompacted, in order. A forced summary can
	// follow a prune before the pump has observed the first event.
	mu      sync.Mutex
	notices []tui.CompactedMsg
	over    atomic.Bool
}

func (c *chatCompactor) Compact(ctx context.Context, history []tui.ChatMessage, last *llm.TokenUsage, force bool) ([]tui.ChatMessage, []string, bool) {
	prompt := 0
	if last != nil {
		prompt = last.PromptTokens
	}
	if c.overhead != nil {
		c.meter.Overhead = c.overhead()
	}
	c.meter.Observe(history, prompt)
	out := c.a.compactWith(ctx, history, c.window, c.meter.Used(history), c.meter.Unseen(history), force, c.jev, c.jevMode)
	c.over.Store(out.StillOver)
	if len(out.Edits) != 0 {
		return c.changed(tui.EditToolResults(history, out.Edits), tui.CompactedMsg{Line: out.Summary, Saved: out.SavedTokens})
	}
	if force && c.summary != nil && ctx.Err() == nil {
		// The loop allows one retry. If no tools can be pruned, shrink
		// older text now, keeping the newest request and tool pairs.
		c.over.Store(false) // never repeat a failed summary on turn exit
		overhead := int(c.a.overhead.Load())
		if compact.HasHistoryToSummarize(history, c.window, overhead) {
			c.summary.overhead.Store(int64(overhead))
			ctx, cancel := context.WithTimeout(ctx, c.summary.SummaryTimeout())
			defer cancel()
			res, err := c.summary.SummarizeContext(ctx, history, "")
			if err == nil && ctx.Err() == nil && res.TokensAfter < compact.Estimate(history) {
				edited := append(tui.HiddenSummary(res.Messages), history[res.Cut:]...)
				c.meter = compact.NewMeter(c.meter.Overhead)
				return c.changed(edited, tui.CompactedMsg{Line: res.Line, Summary: &res})
			}
		}
	}
	c.meter.Sending(history)
	return history, nil, false
}

func (c *chatCompactor) changed(history []tui.ChatMessage, msg tui.CompactedMsg) ([]tui.ChatMessage, []string, bool) {
	c.meter.Sending(history)
	c.mu.Lock()
	c.notices = append(c.notices, msg)
	c.mu.Unlock()
	return history, []string{msg.Line}, true
}

func (c *chatCompactor) nextNotice() tui.CompactedMsg {
	c.mu.Lock()
	defer c.mu.Unlock()
	msg := c.notices[0]
	c.notices = c.notices[1:]
	return msg
}

// chatGate is the chat's loop.Gate: the prompt installed on the registry
// (runChatTUI's permission modal; tests install their own), read at ask
// time. PromptGate serializes asks and answers deny when the turn ends.
func chatGate(reg *tools.Registry) loop.Gate {
	return loop.PromptGate(func(req tools.PermissionRequest) tools.PermissionResponse {
		if fn := reg.Prompt(); fn != nil {
			return fn(req)
		}
		return tools.PermissionResponse{Decision: "deny"}
	})
}

// beginRun counts a starting turn; false once shutdown has begun.
func (a *TUIClientAdapter) beginRun() bool {
	a.runsMu.Lock()
	defer a.runsMu.Unlock()
	if a.closing {
		return false
	}
	a.running++
	return true
}

func (a *TUIClientAdapter) endRun() {
	a.runsMu.Lock()
	defer a.runsMu.Unlock()
	a.running--
	if a.running == 0 && a.idle != nil {
		close(a.idle)
		a.idle = nil
	}
}

// waitRuns stops new turns and waits up to d for running ones to end.
func (a *TUIClientAdapter) waitRuns(d time.Duration) bool {
	a.runsMu.Lock()
	a.closing = true
	if a.running == 0 {
		a.runsMu.Unlock()
		return true
	}
	if a.idle == nil {
		a.idle = make(chan struct{})
	}
	idle := a.idle
	a.runsMu.Unlock()
	select {
	case <-idle:
		return true
	case <-time.After(d):
		return false
	}
}

// shutdown cancels every running turn (the life context) and waits up to d
// for them to end, so the Env closes after its last user.
func (a *TUIClientAdapter) shutdown(d time.Duration) bool {
	if a.lifeCancel != nil {
		a.lifeCancel()
	}
	return a.waitRuns(d)
}

func (t *chatTurn) PendingSteers() ([]string, uint64)       { return t.loop.PendingSteers() }
func (t *chatTurn) RemoveSteer(i int, revision uint64) bool { return t.loop.RemoveSteer(i, revision) }
