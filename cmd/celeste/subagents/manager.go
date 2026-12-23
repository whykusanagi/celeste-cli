// Package subagents provides foreground and background subagent spawning for
// task delegation. A subagent is a fully independent agent loop with its own
// LLM client, tool registry, and message history. It inherits the parent's
// config, persona, grimoire, and permissions but runs in isolation.
// Subagents may run in the foreground (blocking) or transition to background
// after a configurable threshold (#30), delivering their result via a channel.
package subagents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/textutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

// recursionMarker is injected into subagent messages to detect and block
// recursive spawning. If a subagent's goal contains this marker, the spawn
// is rejected.
const recursionMarker = "[celeste-subagent]"

// elementNames are the named identities for the first 6 subagents,
// using Japanese elemental kanji from the corruption-theme aesthetic.
// After 6, falls back to numbered names (七号, 八号, ...).
var elementNames = []struct {
	Kanji   string // display character
	Romaji  string // romanized name
	Element string // english meaning
}{
	{"地", "chi", "earth"},
	{"火", "hi", "fire"},
	{"水", "mizu", "water"},
	{"光", "hikari", "light"},
	{"闇", "yami", "dark"},
	{"風", "kaze", "wind"},
}

// SubagentRun tracks the state and result of a spawned subagent.
type SubagentRun struct {
	Handoff      *Handoff `json:"handoff,omitempty"`
	Optional     []string `json:"optional_depends_on,omitempty"`
	superseded   bool
	ID           string    `json:"id"`
	TaskID       string    `json:"task_id,omitempty"` // user-assigned ID for DAG dependencies
	Name         string    `json:"name"`              // display name (e.g., "火 hi")
	Element      string    `json:"element"`           // english element (e.g., "fire")
	Goal         string    `json:"goal"`
	Workspace    string    `json:"workspace"`
	Status       string    `json:"status"`               // "waiting", "running", "background", "completed", "failed"
	DependsOn    []string  `json:"depends_on,omitempty"` // task_ids that must complete first
	Result       string    `json:"result"`
	Error        string    `json:"error,omitempty"`
	StartedAt    time.Time `json:"started_at"`
	EndedAt      time.Time `json:"ended_at,omitempty"`
	Turns        int       `json:"turns"`
	CheckpointID string    `json:"checkpoint_id,omitempty"` // run id to resume from on failure
	// Type is the subagent type spawn_agent asked for (2.0 W4e); "" for a
	// run spawned without one (Manager.Spawn), which keeps the untyped
	// behaviour.
	Type Type `json:"type,omitempty"`
	// Summary is a typed run's result summary (Result holds its JSON), for
	// /agents. Empty for an untyped run.
	Summary string `json:"summary,omitempty"`

	// killed is set by Kill: the run's end is the user's cancellation,
	// whatever RunGoal returns after it (finishRun, mergeable).
	killed bool
	// merging is set, under m.mu, when the deferred merge decides to merge
	// the run's worktree: from then on Kill refuses the run, so a run
	// reported killed is never merged.
	merging bool

	// sliders is the persona override for this run's voice modulation, or
	// nil for slider.json. It replaces the slider block in the subagent's
	// system prompt (#170).
	sliders *config.SliderConfig
	// untrustedInput is set (under Manager.mu) when another agent's text,
	// a dependency result or a mailbox message, joined this run's goal: the
	// run then asks before mutating tools instead of auto-approving them.
	untrustedInput bool
}

// DAGEntry is a queued subagent waiting for dependencies to clear.
type DAGEntry struct {
	Run             *SubagentRun
	Goal            string // the full goal including persona overrides
	Workspace       string
	TurnCb          TurnCallback
	MaxTurns        int
	IsolateWorktree bool
	ResultCh        chan *SubagentRun // result sent here when complete

	// ctx/cancel give a queued run its own lifetime from the moment it is
	// queued, so /agents kill can stop it while waiting or running, and a
	// caller that stops waiting can cancel it instead of orphaning it (#171).
	ctx    context.Context
	cancel context.CancelFunc
}

// StaggerDelay is the configurable pause between concurrent subagent
// launches to avoid hitting provider rate limits. Zero means no delay.
// Default 500ms — safe for xAI's grok-build-0.1 at 6 concurrent agents.
var StaggerDelay = 500 * time.Millisecond

// execFunc is the function signature for running a subagent. The default
// implementation is m.executeSubagent; tests may inject a fake via Manager.execFn.
type execFunc func(ctx context.Context, run *SubagentRun, goal, workspace string, turnCb TurnCallback, maxTurns int, isolate bool) (*SubagentRun, error)

// Manager handles subagent lifecycle and execution.
type Manager struct {
	cfg       *config.Config
	workspace string
	mu        sync.Mutex
	mergeMu   sync.Mutex // serializes git merge operations across concurrent subagents
	runs      map[string]*SubagentRun
	cancels   map[string]context.CancelFunc // per-run cancel funcs so Kill(id) can stop a specific run (task 6ffb5a7c)
	counter   int
	isChild   bool        // true if this manager is inside a subagent (blocks recursion)
	dagQueue  []*DAGEntry // tasks waiting for dependencies
	mailbox   *Mailbox    // inter-agent message store (#31)

	// execFn is the execution backend. Defaults to m.executeSubagent.
	// Tests may replace this with a stub that doesn't require a live LLM.
	execFn execFunc

	// OnBackgroundComplete is an optional callback invoked when a backgrounded
	// subagent finishes. The TUI may set this to surface a completion notice.
	// It is called from a goroutine; implementations must be goroutine-safe.
	// nil = no notification (default; non-TUI callers are unaffected).
	OnBackgroundComplete func(*SubagentRun)

	// external is the environment every subagent nests under when the
	// owner supplies one (the chat's Env, UseParent, 2.0 F2e); the manager
	// never closes it. Without one, parent is built by the first spawn and
	// rebuilt when the configuration changes (loop.Parent).
	envMu    sync.Mutex
	external loop.Nester
	// prompt asks the user to approve a tool for a run whose goal carries
	// another agent's output (untrustedInput); nil denies those asks.
	prompt    tools.PromptFunc
	parent    *loop.Parent
	envClosed bool
	// warnMu guards warnFn and warnClosed. warn holds it while warnFn runs,
	// so warnings arrive one at a time and none starts after Close; warnFn
	// must not call back into the Manager.
	warnMu     sync.Mutex
	warnFn     func(string)
	warnClosed bool

	// activeRuns counts executions currently inside execFn (every path runs
	// through runExec), so Close can wait for them to release their nested
	// Env instead of returning while one is still holding it open.
	activeRuns sync.WaitGroup
}

// closeRunWait bounds how long Manager.Close waits for cancelled in-flight
// runs to finish and release their nested Env. A var so tests can shorten it.
var closeRunWait = 3 * time.Second

// NewManager creates a subagent manager. Pass isChild=true when the manager
// itself is running inside a subagent to block recursive spawning.
func NewManager(cfg *config.Config, workspace string, isChild bool) *Manager {
	m := &Manager{
		cfg:       cfg,
		workspace: workspace,
		runs:      make(map[string]*SubagentRun),
		cancels:   make(map[string]context.CancelFunc),
		isChild:   isChild,
		mailbox:   NewMailbox(),
	}
	m.execFn = m.executeSubagent
	return m
}

// UseParent makes every subagent nest under p and report its own setup
// and hook warnings to warn. The chat passes its Env (2.0 F2e): subagents
// share its MCP clients, hooks (and its session_id) and code graph instead
// of starting their own. The manager never closes p; its owner does. Call
// it before the first spawn.
func (m *Manager) UseParent(p loop.Nester, warn func(string)) {
	m.envMu.Lock()
	m.external = p
	m.envMu.Unlock()
	m.warnMu.Lock()
	m.warnFn = warn
	m.warnMu.Unlock()
}

// gateUntrusted turns off auto-approval for a run whose goal carries
// another agent's output: a read-only explorer that read hostile repo text
// could otherwise steer the run's bash and writes with no approval (Aikido
// 806869914). Its asks go to the user's prompt; with none they are denied.
func (m *Manager) gateUntrusted(untrusted bool, opts *agent.Options) {
	if !untrusted {
		return
	}
	opts.AutoApproveTools = false
	opts.SessionRulesOnly = true
	m.envMu.Lock()
	opts.PromptFunc = m.prompt
	m.envMu.Unlock()
}

// SetPrompt sets the user's permission prompt, which a run fed another
// agent's output uses instead of auto-approval.
func (m *Manager) SetPrompt(fn tools.PromptFunc) {
	m.envMu.Lock()
	m.prompt = fn
	m.envMu.Unlock()
}

// warn reports a setup or hook warning from the subagents, one at a time.
// Nothing is reported once Close has started.
func (m *Manager) warn(s string) {
	m.warnMu.Lock()
	defer m.warnMu.Unlock()
	if m.warnClosed {
		return
	}
	if m.warnFn == nil {
		fmt.Fprintln(os.Stderr, "Warning: "+s)
		return
	}
	m.warnFn(s)
}

// parentEnv returns the environment every subagent nests under: the one
// UseParent supplied, or else a loop.Parent created on first use, which
// builds its Env on the first Nested call and rebuilds it when the
// configuration changes. Either way MCP servers start and hooks load once,
// not once per subagent.
func (m *Manager) parentEnv() (loop.Nester, error) {
	m.envMu.Lock()
	defer m.envMu.Unlock()
	if m.envClosed {
		return nil, errors.New("subagent manager is closed")
	}
	if m.external != nil {
		return m.external, nil
	}
	if m.parent == nil {
		// Hooks' session_id and the checkpoint session (2.0 F4): the start
		// time too, since a later process can reuse the pid.
		sid := fmt.Sprintf("subagents-%d-%s", os.Getpid(), config.UniqueNanoID())
		m.parent = loop.NewParent(m.cfg, m.workspace, loop.SetupOptions{SessionID: sid, Warn: m.warn})
	}
	return m.parent, nil
}

// Close releases the subagents' shared environment (one UseParent supplied
// stays open: its owner closes it). Warnings stop first, so none reaches the
// sink after Close, even from the environment's own shutdown. Every
// in-flight run — running, background, or waiting in the DAG queue — is
// cancelled next: a background run is detached (context.Background(), so
// only /agents kill or Close stops it) and otherwise keeps a reference on
// the shared Env forever, so the owner's own Close (MCP.Stop, code graph
// Close) never runs (F2e M1). Close waits up to closeRunWait for cancelled
// runs to finish and release that reference before returning, so a caller
// that closes its own Env right after Close sees the shared resources
// actually freed. A spawn after Close fails cleanly.
func (m *Manager) Close() {
	m.warnMu.Lock()
	m.warnClosed = true
	m.warnMu.Unlock()

	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.cancels))
	for _, c := range m.cancels {
		cancels = append(cancels, c)
	}
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
	m.waitForRuns(closeRunWait)

	m.envMu.Lock()
	m.envClosed = true
	p := m.parent
	m.parent = nil
	m.envMu.Unlock()
	if p != nil {
		p.Close()
	}
}

// waitForRuns waits up to d for every execution currently tracked by
// activeRuns to finish, returning as soon as they all have. It never blocks
// past d, even if a run ignores cancellation.
func (m *Manager) waitForRuns(d time.Duration) {
	done := make(chan struct{})
	go func() {
		m.activeRuns.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(d):
	}
}

// TurnCallback is called on each subagent turn so the parent can
// display nested progress. turn is 1-indexed, toolName is the tool
// being called on this turn (empty if the turn is a text response).
type TurnCallback func(turn int, maxTurns int, toolName string)

// SpawnOptions holds optional parameters for Spawn.
type SpawnOptions struct {
	ManagedRun, ReturnTo string
	Optional             []string
	TaskID               string               // user-assigned task ID for DAG references
	DependsOn            []string             // task IDs that must complete before this starts
	TurnCb               TurnCallback         // nested progress callback
	MaxTurns             int                  // 0 = default (20)
	IsolateWorktree      bool                 // run this subagent in its own git worktree (#32)
	BackgroundAfter      time.Duration        // >0: auto-transition to background if the subagent runs longer than this (#30). 0 = always foreground (unchanged).
	Sliders              *config.SliderConfig // persona override for the subagent's voice modulation; nil = slider.json
	Type                 Type                 // subagent type (2.0 W4e); "" = untyped
}

// Spawn creates and runs a subagent with the given goal. It blocks until the
// subagent completes or the context is cancelled.
func (m *Manager) Spawn(ctx context.Context, goal string, workspace string, turnCb ...TurnCallback) (*SubagentRun, error) {
	opts := SpawnOptions{}
	if len(turnCb) > 0 {
		opts.TurnCb = turnCb[0]
	}
	return m.SpawnWithOptions(ctx, goal, workspace, opts)
}

// buildRun allocates and registers a new SubagentRun under m.mu. The caller
// must hold m.mu on entry; it is released (and possibly re-acquired) inside
// the auto-detect block but is always released before buildRun returns.
// Returns the registered run and the resolved workspace; the caller owns the
// run from this point on and must NOT hold m.mu.
func (m *Manager) buildRun(goal, workspace string, opts SpawnOptions) (*SubagentRun, string) {
	m.counter++
	idx := m.counter - 1
	id := fmt.Sprintf("sub-%d-%d", time.Now().Unix(), m.counter)

	var name, element string
	if idx < len(elementNames) {
		e := elementNames[idx]
		name = fmt.Sprintf("%s %s", e.Kanji, e.Romaji)
		element = e.Element
	} else {
		name = fmt.Sprintf("第%d号", m.counter)
		element = fmt.Sprintf("agent-%d", m.counter)
	}

	run := &SubagentRun{
		ID:        id,
		TaskID:    opts.TaskID,
		Name:      name,
		Element:   element,
		Goal:      goal,
		Workspace: workspace,
		Status:    "running",
		DependsOn: opts.DependsOn,
		StartedAt: time.Now(),
		sliders:   opts.Sliders,
		Type:      opts.Type,
	}

	if opts.TaskID != "" {
		m.runs[opts.TaskID] = run
	}
	m.runs[id] = run
	return run, workspace
}

// SpawnAsync starts a subagent in a goroutine and returns a buffered channel
// that receives the final *SubagentRun when it completes, plus the live run
// handle (status "running"). The channel has capacity 1 so the exec goroutine
// never blocks or leaks if the caller abandons the channel. The caller may
// wait on the channel or ignore it (e.g., after transitioning to background).
//
// SpawnAsync does NOT handle DAG dependencies; use SpawnWithOptions for that.
func (m *Manager) SpawnAsync(ctx context.Context, goal, workspace string, opts SpawnOptions) (<-chan *SubagentRun, *SubagentRun) {
	m.mu.Lock()
	if existing := m.runs[opts.TaskID]; opts.ManagedRun != "" || opts.ReturnTo != "" || len(opts.Optional) > 0 || existing != nil && existing.Handoff != nil {
		m.mu.Unlock()
		ch := make(chan *SubagentRun, 1)
		failed := &SubagentRun{Status: "failed", Error: "managed handoffs require SpawnWithOptions"}
		ch <- failed
		return ch, failed
	}
	run, ws := m.buildRun(goal, workspace, opts)
	m.mu.Unlock()

	resultCh := make(chan *SubagentRun, 1)
	go func() {
		final, _ := m.runExec(ctx, run, goal, ws, opts.TurnCb, opts.MaxTurns, opts.IsolateWorktree)
		resultCh <- final
	}()
	return resultCh, run
}

// SpawnWithOptions creates and runs a subagent with full options including
// DAG dependencies. If depends_on contains task IDs that haven't completed
// yet, the subagent blocks in "waiting" state until all dependencies clear,
// then auto-starts.
//
// When opts.BackgroundAfter > 0, the call blocks up to that duration waiting
// for the subagent to finish. If the subagent is still running at the
// threshold, it transitions to "background" status and SpawnWithOptions
// returns the live (background) run immediately so the parent can resume.
// The result is later delivered via a goroutine that updates the run state
// and invokes m.OnBackgroundComplete (if set).
//
// Default behavior (BackgroundAfter == 0) is unchanged: fully blocking.
func (m *Manager) SpawnWithOptions(ctx context.Context, goal string, workspace string, opts SpawnOptions) (*SubagentRun, error) {
	if m.isChild {
		return nil, fmt.Errorf("recursive subagent spawning is not allowed")
	}

	if strings.Contains(goal, recursionMarker) {
		return nil, fmt.Errorf("recursive subagent spawning detected")
	}

	if workspace == "" {
		workspace = m.workspace
	}

	if opts.ManagedRun == "" && (opts.ReturnTo != "" || len(opts.Optional) > 0) {
		return nil, errHandoff
	}
	var scope *Handoff
	if opts.ManagedRun != "" {
		if opts.Type != TypeExplore && opts.Type != TypeReview || opts.IsolateWorktree || !taskName.MatchString(opts.TaskID) {
			return nil, errHandoff
		}
		var err error
		scope, err = readHandoff(ctx, workspace, opts.ManagedRun)
		if err != nil {
			return nil, err
		}
		scope.ReturnTo = opts.ReturnTo
	}
	m.mu.Lock()
	m.counter++
	idx := m.counter - 1
	id := fmt.Sprintf("sub-%d-%d", time.Now().Unix(), m.counter)

	var name, element string
	if idx < len(elementNames) {
		e := elementNames[idx]
		name = fmt.Sprintf("%s %s", e.Kanji, e.Romaji)
		element = e.Element
	} else {
		name = fmt.Sprintf("第%d号", m.counter)
		element = fmt.Sprintf("agent-%d", m.counter)
	}

	run := &SubagentRun{
		ID:        id,
		TaskID:    opts.TaskID,
		Name:      name,
		Element:   element,
		Goal:      goal,
		Workspace: workspace,
		Status:    "running",
		DependsOn: opts.DependsOn,
		StartedAt: time.Now(),
		sliders:   opts.Sliders,
		Type:      opts.Type,
	}

	if opts.TaskID != "" {
		run.Handoff, run.Optional = scope, opts.Optional
		if err := m.bindOwner(run); err != nil {
			m.mu.Unlock()
			return nil, err
		}
		// Register by task ID so dependencies can reference it
		m.runs[opts.TaskID] = run
	}
	m.runs[id] = run

	// Auto-detect dependencies from goal text.
	// Release lock briefly so peer agents in the same batch can register,
	// then re-acquire and scan for references to their task_ids.
	if scope == nil && len(opts.DependsOn) == 0 && opts.TaskID != "" {
		m.mu.Unlock()
		time.Sleep(200 * time.Millisecond) // let batch peers register
		m.mu.Lock()

		seen := make(map[string]bool)
		for key, peer := range m.runs {
			if peer.Handoff != nil || peer.TaskID == "" || peer.TaskID != key || peer.TaskID == opts.TaskID {
				continue
			}
			if seen[peer.TaskID] {
				continue
			}
			if containsWholeWord(goal, peer.TaskID) || (peer.Element != "" && containsWholeWord(goal, peer.Element)) {
				opts.DependsOn = append(opts.DependsOn, peer.TaskID)
				run.DependsOn = append(run.DependsOn, peer.TaskID)
				seen[peer.TaskID] = true
			}
		}
		// DAG auto-detect complete (dependencies logged via TUI progress events)
	}

	// Check if dependencies are met
	if len(opts.DependsOn) > 0 {
		if dep := m.failedDependency(opts.DependsOn); dep != "" {
			run.Status = "failed"
			run.Error = fmt.Sprintf("dependency %q failed", dep)
			run.EndedAt = time.Now()
			m.mu.Unlock()
			return run, fmt.Errorf("%s", run.Error)
		}
		unmet := m.unmetDependencies(opts.DependsOn)
		if len(unmet) > 0 {
			run.Status = "waiting"
			resultCh := make(chan *SubagentRun, 1)
			entryCtx, entryCancel := context.WithCancel(context.Background())
			m.dagQueue = append(m.dagQueue, &DAGEntry{
				Run:             run,
				Goal:            goal,
				Workspace:       workspace,
				TurnCb:          opts.TurnCb,
				MaxTurns:        opts.MaxTurns,
				IsolateWorktree: opts.IsolateWorktree,
				ResultCh:        resultCh,
				ctx:             entryCtx,
				cancel:          entryCancel,
			})
			m.cancels[run.ID] = entryCancel
			if run.TaskID != "" {
				m.cancels[run.TaskID] = entryCancel
			}
			m.mu.Unlock()

			// Block until dependencies clear and the entry is executed
			// DAG waiting (visible via TUI tool progress)
			select {
			case completed := <-resultCh:
				if completed.Status == "failed" {
					if completed.Handoff != nil {
						return completed, errHandoff
					}
					// A failed prerequisite must fail spawn_agent whether
					// it finished before registration or while we waited.
					return completed, fmt.Errorf("%s", completed.Error)
				}
				// DAG unblocked
				return completed, nil
			case <-ctx.Done():
				// The caller stopped waiting. Mark the run failed and cancel its
				// entry so it is dropped from the queue, rather than starting
				// later with nobody to return to (#171).
				m.mu.Lock()
				if run.Status == "waiting" {
					run.Status = "failed"
					run.Error = "cancelled while waiting for dependencies"
					run.EndedAt = time.Now()
				}
				m.mu.Unlock()
				entryCancel()
				m.drainDAGQueue()
				return run, ctx.Err()
			}
		}
		// Every dependency had already completed: its results join the
		// goal here, as runReadyEntry does for a run that waited.
		goal = m.dependencyContext(run) + goal
	}
	m.mu.Unlock()

	// Per-run cancellation + correct lifetime.
	//
	// Foreground spawns are tied to the caller's ctx (the spawn_agent tool call
	// blocks until done, so cancelling the parent should stop the child).
	//
	// BACKGROUND spawns must be DETACHED from the caller's ctx: the run outlives
	// the spawn_agent tool call, and the parent cancels that tool ctx the instant
	// the call returns. Since the runtime now honors ctx (349f1f14), a child tied
	// to the tool ctx is killed the moment it backgrounds — observed as a
	// backgrounded subagent "failing" at ~3 turns and being un-killable
	// ("already finished") forever after. Base it on context.Background() so only
	// /agents kill (the registered cancel) — or the run's own MaxTurns/tool
	// timeouts — ends it (task 6ffb5a7c / bug 1dc.. follow-up).
	runBase := ctx
	if opts.BackgroundAfter > 0 {
		runBase = context.Background()
	}
	runCtx, cancel := context.WithCancel(runBase)
	m.registerCancel(run, cancel)

	// Fast path: no background threshold — run synchronously (default behavior).
	// Cleanup via defer so a panic in execFn can't leak the cancel-map entry.
	if opts.BackgroundAfter <= 0 {
		defer func() {
			m.clearCancel(run)
			cancel()
		}()
		return m.runExec(runCtx, run, goal, workspace, opts.TurnCb, opts.MaxTurns, opts.IsolateWorktree)
	}

	// Background-threshold path: start the execution in a goroutine and race
	// against the threshold timer.
	resultCh := make(chan *SubagentRun, 1)
	go func() {
		final, _ := m.runExec(runCtx, run, goal, workspace, opts.TurnCb, opts.MaxTurns, opts.IsolateWorktree)
		resultCh <- final
	}()

	select {
	case final := <-resultCh:
		// Finished before threshold — return synchronously as if foreground.
		// Propagate the real error so a failed pre-threshold run is not hidden.
		m.clearCancel(run)
		cancel()
		if final != nil && final.Status == "failed" {
			return final, fmt.Errorf("%s", final.Error)
		}
		return final, nil

	case <-time.After(opts.BackgroundAfter):
		// Threshold exceeded — transition to background.
		// Snapshot the callback under the lock before launching the watcher
		// goroutine so the read is not a data race with concurrent TUI writes.
		m.mu.Lock()
		run.Status = "background"
		cb := m.OnBackgroundComplete
		m.mu.Unlock()

		// Watcher goroutine: wait for completion, update state, fire callback.
		go func() {
			final := <-resultCh
			// final already has its Status/EndedAt set by execFn; mirror to
			// the registered run so ListRuns sees the terminal state.
			m.mu.Lock()
			run.Status = final.Status
			run.Result = final.Result
			run.Summary = final.Summary
			run.Error = final.Error
			run.EndedAt = final.EndedAt
			run.Turns = final.Turns
			run.CheckpointID = final.CheckpointID
			m.mu.Unlock()
			m.clearCancel(run)
			cancel()

			if cb != nil {
				cb(run)
			}
		}()

		// Return the live (background) run so the parent resumes immediately.
		return run, nil
	}
}

// buildAgentOptions constructs the agent runner options shared by spawn and
// resume so the two paths can't drift. maxTurns <= 0 falls back to the
// default of 20. agentID names the subagent for SubagentStop hooks (the ID
// spawn_agent returned); parent is the manager's shared environment (nil
// only in tests that never run).
func (m *Manager) buildAgentOptions(workspace string, maxTurns int, turnCb TurnCallback, sliders *config.SliderConfig, agentID string, parent loop.Nester, typ Type) agent.Options {
	if maxTurns <= 0 {
		maxTurns = 20
	}
	// The type picks the model, the tools and whether the persona is
	// composed (2.0 W4e). Untyped and general runs use the agent model
	// (reasoning/tool-capable if set; falls back to the chat model) — task
	// e8775b91 — with every tool and the persona.
	profile := profileFor(typ, m.cfg)
	opts := agent.Options{
		Workspace:    workspace,
		MaxTurns:     maxTurns,
		Model:        profile.Model,
		ToolFilter:   profile.Allow,
		PersonaLevel: profile.PersonaLevel,
		Verbose:      false,
		// Subagents are headless — spawning them is the user's approval, so they
		// run in Trust mode (allow all tools). Without this, every write/exec tool
		// resolves to "Ask" with no prompt and is denied, so the subagent can't
		// write/commit/bash (broke worktree work + made background agents inert).
		AutoApproveTools: true,
		Sliders:          sliders,
		// A subagent is part of its parent's run: no SessionStart/Stop hooks,
		// SubagentStop instead, and the manager's shared environment.
		Nested:    true,
		AgentID:   agentID,
		ParentEnv: parent,
		Warn:      m.warn,
	}
	if turnCb != nil {
		cb := turnCb
		opts.OnTurnStats = func(stats agent.TurnStats) {
			if stats.Dropped {
				return // a reply a stream rule dropped; the turn re-runs
			}
			toolName := ""
			if len(stats.ToolCalls) > 0 {
				toolName = strings.Join(stats.ToolCalls, ", ")
			}
			cb(stats.Turn, stats.MaxTurns, toolName)
		}
	}
	return opts
}

// executeSubagent runs the actual agent loop for a SubagentRun. Called from
// both the direct SpawnWithOptions path and from drainDAGQueue goroutines.
// When isolate is true, a dedicated git worktree is created under workspace,
// the subagent runs there, and on success the branch is merged back. The
// worktree is always removed when done (defer). run.Workspace is left pointing
// at the durable repo (workspace) — not the ephemeral worktree path — so that
// a future Resume call finds a stable directory even after the worktree is
// cleaned up.
func (m *Manager) executeSubagent(ctx context.Context, run *SubagentRun, goal string, workspace string, turnCb TurnCallback, maxTurns int, isolate bool) (*SubagentRun, error) {
	// Inject any queued mailbox messages for this agent's address. The block
	// is prepended to the goal so the agent sees it at context start, mirroring
	// the DAG-dependency prefix style. Drain is a no-op when there are no messages.
	if run.Element != "" {
		if msgs := m.mailbox.Drain(run.Element); len(msgs) > 0 {
			var mb strings.Builder
			for _, msg := range msgs {
				mb.WriteString(fmt.Sprintf("from %s: %s\n", msg.From, msg.Body))
			}
			goal = untrustedBlock("mailbox messages from other agents", mb.String()) + goal
			m.mu.Lock()
			run.untrustedInput = true
			m.mu.Unlock()
		}
	}

	// The workspace spawn_agent checked is checked again now, as the run
	// starts (a DAG entry may have waited): a directory swapped for a
	// symlink out of the parent in between ends the run.
	checked, stillPinned, err := recheckWorkspace(m.workspace, workspace)
	failPinned := func(err error) (*SubagentRun, error) {
		m.mu.Lock()
		run.Status = "failed"
		run.Error = err.Error()
		run.EndedAt = time.Now()
		typedFailure(run, holderFor(run.Type), "", run.Error)
		m.mu.Unlock()
		return run, err
	}
	if err != nil {
		return failPinned(err)
	}
	workspace = checked
	if testHookWorkspaceRechecked != nil {
		testHookWorkspaceRechecked(workspace)
	}

	// Build the subagent goal with recursion marker so child agents
	// cannot spawn further subagents.
	markedGoal := fmt.Sprintf("%s %s", recursionMarker, goal)
	if run.Type != "" {
		markedGoal += typeBrief(run.Type)
	}

	// Resolve the execution workspace. When isolation is requested, create a
	// dedicated git worktree. The element name (e.g. "fire") is used as the
	// directory name; fall back to the run ID if element is empty or contains
	// characters that would be unsafe in a path.
	execWorkspace := workspace
	var wt *Worktree
	if isolate {
		// git works in the workspace from here: it must still be the
		// directory checked.
		if err := stillPinned(); err != nil {
			return failPinned(err)
		}
		wtName := run.Element
		if wtName == "" {
			wtName = run.ID
		}
		w, err := AddWorktree(workspace, wtName)
		if err != nil {
			m.mu.Lock()
			run.Status = "failed"
			run.Error = fmt.Sprintf("worktree setup: %v", err)
			run.EndedAt = time.Now()
			typedFailure(run, holderFor(run.Type), "", run.Error)
			m.mu.Unlock()
			return run, err
		}
		wt = w
		execWorkspace = w.Path
		defer func() {
			if m.mergeable(run) {
				m.mergeMu.Lock()
				mErr := MergeWorktree(workspace, wt)
				m.mergeMu.Unlock()
				if mErr != nil {
					// Keep run result intact; note merge failure in the error field.
					m.mu.Lock()
					run.Error = strings.TrimSpace(run.Error + " (worktree merge failed: " + mErr.Error() + ")")
					m.mu.Unlock()
				}
			}
			_ = RemoveWorktree(workspace, wt)
		}()
	}

	// Stagger concurrent launches based on currently running agents
	// to avoid rate limiting. Uses active count, not total-ever count,
	// so later batches don't get penalized by earlier completions.
	m.mu.Lock()
	activeCount := 0
	for _, r := range m.runs {
		if r.Status == "running" || r.Status == "background" {
			activeCount++
		}
	}
	m.mu.Unlock()
	if StaggerDelay > 0 && activeCount > 1 {
		delay := StaggerDelay * time.Duration(activeCount-1)
		if delay > 3*time.Second {
			delay = 3 * time.Second // cap at 3s max stagger
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			m.mu.Lock()
			run.Status = "failed"
			run.Error = "cancelled during stagger delay"
			run.EndedAt = time.Now()
			typedFailure(run, holderFor(run.Type), "", run.Error)
			m.mu.Unlock()
			return run, ctx.Err()
		}
	}

	var outBuf, errBuf bytes.Buffer
	// Use execWorkspace (worktree path when isolated, otherwise workspace) for
	// the actual agent run. run.Workspace retains the durable repo path.
	parent, err := m.parentEnv()
	if err != nil {
		m.mu.Lock()
		run.Status = "failed"
		run.Error = err.Error()
		run.EndedAt = time.Now()
		typedFailure(run, holderFor(run.Type), "", err.Error())
		m.mu.Unlock()
		return run, fmt.Errorf("create subagent: %w", err)
	}
	// Building the subagent loads the workspace's config, hooks and
	// context: the path must still name the directory checked, before the
	// build and again after it.
	if err := stillPinned(); err != nil {
		return failPinned(err)
	}
	agentOpts := m.buildAgentOptions(execWorkspace, maxTurns, turnCb, run.sliders, run.ID, parent, run.Type)
	m.mu.Lock()
	untrusted := run.untrustedInput
	m.mu.Unlock()
	m.gateUntrusted(untrusted, &agentOpts)
	holder := withSubmitResult(&agentOpts, run.Type)

	runner, err := agent.NewRunner(m.cfg, agentOpts, &outBuf, &errBuf)
	if err != nil {
		m.mu.Lock()
		run.Status = "failed"
		run.Error = err.Error()
		run.EndedAt = time.Now()
		typedFailure(run, holder, "", err.Error())
		m.mu.Unlock()
		return run, fmt.Errorf("create subagent: %w", err)
	}
	defer runner.Close()
	// The subagent is built for the checked path; it runs only if the
	// path still names the directory checked.
	if err := stillPinned(); err != nil {
		return failPinned(err)
	}

	state, err := runner.RunGoal(ctx, markedGoal)
	return run, m.finishRun(run, state, err, holder, outBuf.String())
}

// finishRun records how RunGoal ended on run, under m.mu, and returns the
// error executeSubagent reports (nil for a completed run). out is the
// agent's buffered output, the result when it gave no final reply.
func (m *Manager) finishRun(run *SubagentRun, state *agent.RunState, err error, holder *resultHolder, out string) error {
	if err == nil && !run.Handoff.current(context.Background(), run.Workspace) {
		err = errHandoff
	}
	m.mu.Lock()
	if run.superseded {
		err = errHandoff
	}
	run.EndedAt = time.Now()

	// Always capture the checkpoint id so the caller can resume on failure.
	if state != nil {
		run.CheckpointID = state.RunID
	}

	// A kill that landed while RunGoal was returning wins: the run stays
	// failed, so its isolated worktree is not merged (mergeable).
	if run.killed {
		run.Status = "failed"
		run.Error = "killed by user"
		if state != nil {
			run.Turns = state.Turn
		}
		typedFailure(run, holder, lastResponse(state), run.Error)
		m.mu.Unlock()
		return fmt.Errorf("subagent execution: killed by user")
	}

	if err != nil {
		run.Status = "failed"
		run.Error = err.Error()
		if state != nil {
			run.Turns = state.Turn
		}
		// Capture partial progress — whatever the subagent accomplished
		// before failing. This prevents total work loss on timeout/network errors.
		if state != nil && state.LastAssistantResponse != "" {
			run.Result = fmt.Sprintf("[Partial result — failed after %d turns: %s]\n\n%s",
				state.Turn, err.Error(), state.LastAssistantResponse)
		}
		typedFailure(run, holder, lastResponse(state), err.Error())
		m.mu.Unlock()
		return fmt.Errorf("subagent execution: %w", err)
	}

	// RunGoal returns a nil error when it stops at max turns or for lack of
	// progress. Those runs are unfinished: reporting them "completed" made
	// dependents start on partial work and auto-merged the partial worktree
	// (#171).
	if failure := incompleteRunError(state); failure != "" {
		run.Status = "failed"
		run.Error = failure
		run.Turns = state.Turn
		if state.LastAssistantResponse != "" {
			run.Result = fmt.Sprintf("[Partial result — %s]\n\n%s", failure, state.LastAssistantResponse)
		}
		typedFailure(run, holder, state.LastAssistantResponse, failure)
		m.mu.Unlock()
		return fmt.Errorf("subagent execution: %s", failure)
	}

	run.Status = "completed"
	run.Turns = state.Turn

	// Collect the result
	run.Result = state.LastAssistantResponse
	if run.Result == "" && out != "" {
		run.Result = out
	}
	if run.Result == "" {
		run.Result = fmt.Sprintf("Subagent completed after %d turns (status: %s)", state.Turn, state.Status)
	}
	if holder != nil {
		run.Result, run.Summary = typedResult(holder, run.Result, "")
	}
	run.Result = capSubagentResult(run.Result)
	if run.Handoff != nil {
		var submitted Result
		if holder == nil || holder.get() == nil || json.Unmarshal([]byte(run.Result), &submitted) != nil || submitted.Warning != "" || submitted.Summary == "" {
			run.Status = "failed"
			run.Error = "managed task requires submit_result"
			m.mu.Unlock()
			return errors.New("managed task requires submit_result")
		}
	}
	m.mu.Unlock()
	return nil
}

// mergeable reports whether an isolated run's worktree is merged back:
// only a completed, unkilled run's. A true answer is the merge decision:
// it marks the run merging in the same critical section, so a Kill after
// it is refused instead of reporting a run killed whose changes merge.
// run.Status may be written concurrently by Kill, so it is read under m.mu.
func (m *Manager) mergeable(run *SubagentRun) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if run.Status != "completed" || run.killed {
		return false
	}
	run.merging = true
	return true
}

// lastResponse is the run's last reply, or "" without a state.
func lastResponse(state *agent.RunState) string {
	if state == nil {
		return ""
	}
	return state.LastAssistantResponse
}

// incompleteRunError returns why a run that RunGoal ended without an error
// still didn't finish, or "" when it completed.
func incompleteRunError(state *agent.RunState) string {
	if state == nil || state.Status == agent.StatusCompleted {
		return ""
	}
	return fmt.Sprintf("stopped before completing (%s after %d turns)", state.Status, state.Turn)
}

// runExec runs execFn and then drains the DAG queue, since this run finishing
// (or failing) may unblock or fail waiting entries. Every execution path goes
// through here, so the DAG advances whichever backend execFn is, and
// activeRuns tracks exactly the runs holding a reference on the shared Env
// (Close waits on it).
func (m *Manager) runExec(ctx context.Context, run *SubagentRun, goal, workspace string, turnCb TurnCallback, maxTurns int, isolate bool) (*SubagentRun, error) {
	m.activeRuns.Add(1)
	defer m.activeRuns.Done()
	if run.Handoff != nil || len(run.DependsOn) > 0 {
		checked, err := m.scopedGoal(run, goal, maxTurns)
		if err != nil || !run.Handoff.current(ctx, workspace) {
			m.mu.Lock()
			run.Status, run.Error, run.EndedAt = "failed", errHandoff.Error(), time.Now()
			m.mu.Unlock()
			m.drainDAGQueue()
			return run, errHandoff
		}
		goal = checked
	}
	result, err := m.execFn(ctx, run, goal, workspace, turnCb, maxTurns, isolate)
	m.drainDAGQueue()
	return result, err
}

// failedDependency returns the first dependency that has failed, or "".
// Must be called with m.mu held.
func (m *Manager) failedDependency(deps []string) string {
	for _, depID := range deps {
		if run, ok := m.runs[depID]; ok && (run.Status == "failed" || run.superseded) {
			return depID
		}
	}
	return ""
}

// unmetDependencies returns the task IDs from deps that haven't completed.
// Must be called with m.mu held.
func (m *Manager) unmetDependencies(deps []string) []string {
	var unmet []string
	for _, depID := range deps {
		run, ok := m.runs[depID]
		if !ok || run.Status != "completed" {
			unmet = append(unmet, depID)
		}
	}
	return unmet
}

// drainDAGQueue settles the waiting entries: entries whose run was killed or
// abandoned are released, entries with a failed dependency are failed, and
// entries whose dependencies have all completed are started. Failing an entry
// can fail its own dependents, so it repeats until nothing changes (#171).
// Before, a failed dependency left its dependents waiting until the caller's
// context expired.
func (m *Manager) drainDAGQueue() {
	for {
		m.mu.Lock()
		var stillWaiting, ready, finished []*DAGEntry
		for _, entry := range m.dagQueue {
			switch {
			case entry.Run.Status == "failed":
				// Killed or abandoned while waiting.
				finished = append(finished, entry)
			case m.failedDependency(entry.Run.DependsOn) != "":
				dep := m.failedDependency(entry.Run.DependsOn)
				entry.Run.Status = "failed"
				entry.Run.Error = fmt.Sprintf("dependency %q failed", dep)
				entry.Run.EndedAt = time.Now()
				finished = append(finished, entry)
			case len(m.unmetDependencies(entry.Run.DependsOn)) == 0:
				entry.Run.Status = "running"
				entry.Run.StartedAt = time.Now()
				ready = append(ready, entry)
			default:
				stillWaiting = append(stillWaiting, entry)
			}
		}
		m.dagQueue = stillWaiting
		m.mu.Unlock()

		for _, e := range finished {
			m.clearCancel(e.Run)
			e.cancel()
			e.ResultCh <- e.Run // buffered; the waiter may already have gone
		}
		for _, e := range ready {
			go m.runReadyEntry(e)
		}
		if len(finished) == 0 {
			return
		}
	}
}

// dependencyContext frames the results of run's completed dependencies as
// untrusted data for its goal, and marks run untrusted when there are any.
// The caller holds m.mu.
func (m *Manager) dependencyContext(run *SubagentRun) string {
	var b strings.Builder
	for _, depID := range run.DependsOn {
		if depRun, ok := m.runs[depID]; ok && depRun.Status == "completed" {
			b.WriteString(untrustedBlock(
				fmt.Sprintf("the result of dependency %s (%s)", depRun.Name, depID), depRun.Result))
			run.untrustedInput = true
		}
	}
	return b.String()
}

// runReadyEntry executes a DAG entry whose dependencies have completed,
// prefixing the goal with their results.
func (m *Manager) runReadyEntry(e *DAGEntry) {
	m.mu.Lock()
	enrichedGoal := m.dependencyContext(e.Run) + e.Goal
	m.mu.Unlock()

	result, _ := m.runExec(e.ctx, e.Run, enrichedGoal, e.Workspace, e.TurnCb, e.MaxTurns, e.IsolateWorktree)
	m.clearCancel(e.Run)
	e.cancel()
	e.ResultCh <- result
}

// GetRun returns a subagent run by ID.
func (m *Manager) GetRun(id string) (*SubagentRun, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	run, ok := m.runs[id]
	return run, ok
}

// registerCancel records the cancel func for a run under both its id and task id
// so Kill can find it by either handle.
func (m *Manager) registerCancel(run *SubagentRun, cancel context.CancelFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancels[run.ID] = cancel
	if run.TaskID != "" {
		m.cancels[run.TaskID] = cancel
	}
}

// clearCancel removes the cancel handles for a finished run.
func (m *Manager) clearCancel(run *SubagentRun) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.cancels, run.ID)
	if run.TaskID != "" {
		delete(m.cancels, run.TaskID)
	}
}

// Kill cancels a specific in-flight subagent (task 6ffb5a7c). The selector may be
// the run id, the task id, OR the element/display name the user sees in /agents
// (e.g. "mizu" or "water") — users refer to agents by the name on screen, not the
// internal id (#d15ac448). Returns true if a cancellable run was found. The run's
// context is cancelled (which the runtime honors — task 349f1f14) and its status
// is marked failed so ListRuns reflects the kill immediately. A run whose
// cancel is gone (it finished and was merged or discarded) is left
// untouched and returns false.
func (m *Manager) Kill(selector string) bool {
	m.mu.Lock()
	cancel := m.cancels[selector]
	run := m.runs[selector]
	if cancel == nil {
		// Fall back to the on-screen name: match element ("water") or the
		// Kanji+Romaji display name ("水 mizu" contains "mizu"), case-insensitive.
		want := strings.ToLower(selector)
		for _, r := range m.runs {
			if strings.EqualFold(r.Element, selector) || strings.Contains(strings.ToLower(r.Name), want) {
				if c := m.cancels[r.ID]; c != nil {
					cancel, run = c, r
					break
				}
			}
		}
	}
	if cancel == nil || (run != nil && run.merging) {
		// No cancellable run, or one whose worktree merge was already
		// decided: it completed, and killing it now would report a kill
		// whose changes still merge.
		m.mu.Unlock()
		return false
	}
	// The cancel is registered until the run's merge has run, so a kill is
	// honoured even after finishRun recorded "completed": Kill reports the
	// kill, so the run must end failed and its worktree unmerged (mergeable).
	if run != nil {
		if run.Status != "failed" {
			run.Status = "failed"
			run.Error = "killed by user"
			run.EndedAt = time.Now()
		}
		run.killed = true
	}
	m.mu.Unlock()

	cancel()
	// A killed waiting run is released from the DAG queue now, and its
	// dependents fail, instead of waiting on their callers' contexts (#171).
	m.drainDAGQueue()
	return true
}

// Resume continues a previously-failed subagent from its last checkpoint.
// checkpointID is the RunID returned by RunGoal and stored in SubagentRun.CheckpointID.
// It constructs a runner with the same options as executeSubagent so the
// resumed run shares the same workspace, turn limits, and callback wiring.
func (m *Manager) Resume(ctx context.Context, checkpointID string, turnCb TurnCallback) (*SubagentRun, error) {
	var outBuf, errBuf bytes.Buffer

	// Resume in the same workspace the subagent originally ran in (e.g. an
	// isolated worktree), falling back to the manager default if the original
	// run isn't in memory (e.g. after a process restart).
	workspace := m.workspace
	var sliders *config.SliderConfig
	var typ Type
	// SubagentStop's agent_id stays the ID spawn_agent returned. After a
	// restart the original run is unknown and the checkpoint ID is all
	// there is.
	agentID := checkpointID
	// The checkpoint holds the run's goal, so a run fed another agent's
	// output stays gated when resumed; one unknown after a restart is
	// assumed to be.
	untrusted := true
	m.mu.Lock()
	for _, r := range m.runs {
		if r.CheckpointID == checkpointID && r.Workspace != "" {
			workspace = r.Workspace
			sliders = r.sliders
			typ = r.Type
			agentID = r.ID
			untrusted = r.untrustedInput
			break
		}
	}
	m.mu.Unlock()
	// The run's workspace is checked against the parent's again, as on
	// spawn: it may have been replaced since.
	workspace, stillPinned, err := recheckWorkspace(m.workspace, workspace)
	if err != nil {
		return nil, fmt.Errorf("resume: %w", err)
	}
	if testHookWorkspaceRechecked != nil {
		testHookWorkspaceRechecked(workspace)
	}

	parent, err := m.parentEnv()
	if err != nil {
		return nil, fmt.Errorf("create runner for resume: %w", err)
	}
	if err := stillPinned(); err != nil {
		return nil, fmt.Errorf("resume: %w", err)
	}
	agentOpts := m.buildAgentOptions(workspace, 0, turnCb, sliders, agentID, parent, typ)
	m.gateUntrusted(untrusted, &agentOpts)
	holder := withSubmitResult(&agentOpts, typ)

	runner, err := agent.NewRunner(m.cfg, agentOpts, &outBuf, &errBuf)
	if err != nil {
		return nil, fmt.Errorf("create runner for resume: %w", err)
	}
	defer runner.Close()
	if err := stillPinned(); err != nil {
		return nil, fmt.Errorf("resume: %w", err)
	}

	run := &SubagentRun{
		ID:           checkpointID,
		CheckpointID: checkpointID,
		StartedAt:    time.Now(),
		Status:       "running",
		Type:         typ,
		// Kept, so resuming this run again stays gated too.
		untrustedInput: untrusted,
	}

	// Register the resumed run so ListRuns/GetRun reflect it.
	m.mu.Lock()
	m.runs[run.ID] = run
	m.mu.Unlock()

	state, err := runner.Resume(ctx, checkpointID)
	// The run is registered: ListRuns and the stagger scan read it under
	// the lock, so every write from here on (typedFailure's too) holds it.
	m.mu.Lock()
	defer m.mu.Unlock()
	run.EndedAt = time.Now()
	if state != nil {
		// CheckpointID stays as set in the struct literal (checkpointID); do
		// not overwrite it with state.RunID — the id is already known here.
		run.Result = state.LastAssistantResponse
		run.Turns = state.Turn
	}
	// Apply the same outBuf fallback as executeSubagent so a resumed run
	// whose LastAssistantResponse is empty still surfaces captured output.
	if run.Result == "" && outBuf.Len() > 0 {
		run.Result = outBuf.String()
	}
	if err != nil {
		run.Status = "failed"
		run.Error = err.Error()
		typedFailure(run, holder, run.Result, err.Error())
		return run, fmt.Errorf("resume subagent: %w", err)
	}
	run.Status = "completed"
	if holder != nil {
		run.Result, run.Summary = typedResult(holder, run.Result, "")
	}
	return run, nil
}

// ListRuns returns all subagent runs, most recent first.
func (m *Manager) ListRuns() []*SubagentRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.listLocked()
}

// RunSnapshots copies display data under the same lock as status changes.
func (m *Manager) RunSnapshots() []SubagentRun {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []SubagentRun
	for _, r := range m.listLocked() {
		v := *r
		v.DependsOn = append([]string(nil), r.DependsOn...)
		v.Optional = append([]string(nil), r.Optional...)
		if r.superseded {
			v.Status = "superseded"
		}
		out = append(out, v)
	}
	return out
}

func (m *Manager) listLocked() []*SubagentRun {
	// A run with a task_id is registered under BOTH its id and its task_id, so
	// dedupe by run id to avoid showing it twice in /agents (#d15ac448 follow-up).
	seen := make(map[string]bool, len(m.runs))
	runs := make([]*SubagentRun, 0, len(m.runs))
	for _, r := range m.runs {
		if seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		runs = append(runs, r)
	}
	// Sort by start time descending
	for i := 0; i < len(runs); i++ {
		for j := i + 1; j < len(runs); j++ {
			if runs[j].StartedAt.After(runs[i].StartedAt) {
				runs[i], runs[j] = runs[j], runs[i]
			}
		}
	}
	return runs
}

// maxResultBytes caps a subagent's result so it cannot blow up the parent's
// context.
const maxResultBytes = 100_000

// capSubagentResult cuts an oversized result on a character boundary and
// says so.
func capSubagentResult(result string) string {
	if len(result) <= maxResultBytes {
		return result
	}
	return textutil.CutBytes(result, maxResultBytes) + "\n\n[Result truncated at 100k chars]"
}

// testHookWorkspaceRechecked, when set, runs right after a run's workspace
// is checked again, before the subagent is built.
var testHookWorkspaceRechecked func(workspace string)

func (m *Manager) HasPending() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.runs {
		switch r.Status {
		case "running", "waiting", "background":
			return true
		}
	}
	return false
}
