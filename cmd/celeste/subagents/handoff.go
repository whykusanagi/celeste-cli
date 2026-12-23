package subagents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent/managed"
)

// Handoff binds read-only work to the caller's saved artifact. Raw check
// output, credentials, the prior answer and commands never cross this boundary.
type Handoff struct {
	Run      string   `json:"run_id"`
	Artifact string   `json:"artifact_digest"`
	Contract string   `json:"contract_digest,omitempty"`
	Attempt  int      `json:"attempt"`
	Changed  []string `json:"changed_paths,omitempty"`
	Checks   []string `json:"checks,omitempty"`
	Outcome  string   `json:"outcome"`
	Owner    string   `json:"owner"`
	ReturnTo string   `json:"return_to,omitempty"`
}

var taskName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$")
var errHandoff = errors.New("managed handoff unavailable or stale")

func readHandoff(ctx context.Context, ws, id string) (*Handoff, error) {
	var buf bytes.Buffer
	var frame managed.Event
	if managed.Status(ctx, ws, id, &buf) != 0 || json.Unmarshal(buf.Bytes(), &frame) != nil || frame.ID == nil || *frame.ID != id || frame.Event != "result" || frame.Artifact == "" || ctx.Err() != nil {
		return nil, errHandoff
	}
	if frame.Outcome != "accepted" && frame.Outcome != "completed_unverified" {
		return nil, errHandoff
	}
	h := &Handoff{Run: id, Artifact: frame.Artifact, Contract: frame.Contract, Attempt: frame.Attempt, Outcome: frame.Outcome, Changed: frame.Changed}
	for _, c := range frame.Checks {
		if c.Required && c.Verdict != "passed" {
			return nil, errHandoff
		}
		h.Checks = append(h.Checks, fmt.Sprintf("%s required=%t verdict=%s evidence=%s", c.ID, c.Required, c.Verdict, c.Evidence))
	}
	return h, nil
}

func (h *Handoff) matches(b *Handoff) bool {
	return h != nil && b != nil && h.Run == b.Run && h.Artifact == b.Artifact && h.Contract == b.Contract && h.Attempt == b.Attempt && h.Outcome == b.Outcome && slices.Equal(h.Checks, b.Checks) && slices.Equal(h.Changed, b.Changed)
}

func (h *Handoff) current(ctx context.Context, ws string) bool {
	if h == nil {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	latest, err := readHandoff(ctx, ws, h.Run)
	return err == nil && h.matches(latest)
}

func scopeOptions(in map[string]any, opts *SpawnOptions) error {
	// An exact empty string is the provider's placeholder for an omitted
	// optional ID. Never trim or discard a malformed binding.
	for key, dst := range map[string]*string{"managed_run": &opts.ManagedRun, "return_to": &opts.ReturnTo} {
		if v, ok := in[key]; ok && v != "" {
			str, ok := v.(string)
			if !ok || !taskName.MatchString(str) {
				return fmt.Errorf("invalid %s", key)
			}
			*dst = str
		}
	}
	if v, ok := in["optional_depends_on"]; ok {
		arr, ok := v.([]any)
		if !ok || len(arr) > 16 {
			return errors.New("invalid optional dependencies")
		}
		for _, id := range arr {
			s, ok := id.(string)
			if !ok || !taskName.MatchString(s) {
				return errors.New("invalid optional dependency")
			}
			opts.Optional = append(opts.Optional, s)
		}
	}
	if opts.ManagedRun == "" {
		if opts.ReturnTo != "" || len(opts.Optional) > 0 {
			return errHandoff
		}
		return nil
	}
	task, _ := in["task_id"].(string)
	if !taskName.MatchString(task) || opts.Type != TypeReview && opts.Type != TypeExplore {
		return errors.New("managed handoff requires a task_id and review or explore type")
	}
	if v, ok := in["depends_on"]; ok {
		arr, ok := v.([]any)
		if !ok || len(arr) > 16 {
			return errors.New("invalid dependencies")
		}
		for _, id := range arr {
			s, ok := id.(string)
			if !ok || !taskName.MatchString(s) || s == task {
				return errors.New("invalid dependency")
			}
		}
	}
	return nil
}

// Called under m.mu before registering a new task. A returned unit must
// retain its original logical owner and role, and gets a fresh task ID.
func (m *Manager) bindOwner(run *SubagentRun) error {
	h := run.Handoff
	if old := m.runs[run.TaskID]; old != nil && (old.Handoff != nil || h != nil) {
		return errors.New("choose a new task_id for a managed handoff")
	}
	if h == nil {
		return nil
	}
	// Require existing inputs for scoped work. This also prevents cycles
	// between unknown tasks from holding a worker indefinitely.
	for _, id := range run.DependsOn {
		dep := m.runs[id]
		if dep == nil || dep.TaskID != id || dep.superseded || dep.Status == "failed" || dep.Workspace != run.Workspace || !h.matches(dep.Handoff) || h.ReturnTo != "" && m.requires(id, h.ReturnTo, map[string]bool{}) {
			return errHandoff
		}
	}
	h.Owner = run.TaskID
	if h.ReturnTo == "" {
		return nil
	}
	old := m.runs[h.ReturnTo]
	if old == nil || old.Type != run.Type || !h.matches(old.Handoff) || old.Workspace != run.Workspace || old.Status != "failed" && old.Status != "completed" || old.superseded {
		return errHandoff
	}
	h.Owner = old.Handoff.Owner
	run.Name, run.Element = old.Name, old.Element
	old.superseded = true
	// Invalidate only descendants that consumed that required result.
	for changed := true; changed; {
		changed = false
		for _, r := range m.runs {
			if r.Handoff == nil || r.superseded {
				continue
			}
			for _, id := range r.DependsOn {
				if parent := m.runs[id]; parent != nil && parent.superseded {
					r.superseded = true
					changed = true
					break
				}
			}
		}
	}
	return nil
}

func (m *Manager) requires(id, ancestor string, seen map[string]bool) bool {
	if id == ancestor {
		return true
	}
	if seen[id] || m.runs[id] == nil {
		return false
	}
	seen[id] = true
	for _, parent := range m.runs[id].DependsOn {
		if m.requires(parent, ancestor, seen) {
			return true
		}
	}
	return false
}

func (m *Manager) scopedGoal(run *SubagentRun, goal string, maxTurns int) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	h := run.Handoff
	if run.superseded {
		return "", errHandoff
	}
	for _, id := range run.DependsOn {
		dep := m.runs[id]
		if dep == nil || dep.superseded || dep.Status != "completed" || (h != nil || dep.Handoff != nil) && !h.matches(dep.Handoff) {
			return "", errHandoff
		}
	}
	if h == nil {
		return goal, nil
	}
	var body strings.Builder
	data, err := json.Marshal(h)
	if err != nil {
		return "", errHandoff
	}
	fmt.Fprintf(&body, "Task %s · turn limit %d (0 uses default)\n%s\n", run.TaskID, maxTurns, data)
	for _, id := range run.Optional {
		dep := m.runs[id]
		if dep != nil && dep.Status == "completed" && !dep.superseded && dep.Workspace == run.Workspace && h.matches(dep.Handoff) {
			fmt.Fprintf(&body, "Optional %s: %s\n", id, dep.Result)
		} else {
			fmt.Fprintf(&body, "Optional %s unavailable or stale\n", id)
		}
	}
	run.untrustedInput = true
	return untrustedBlock("the saved task scope and optional observations", body.String()) + goal, nil
}
