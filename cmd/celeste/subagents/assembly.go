package subagents

import (
	"context"
	"fmt"
	"strings"
)

// Assembly checks the required graph twice, around the disk lookup. A
// concurrent return cannot make a stale branch appear complete. Workers have
// no authority to run or accept the caller's verification commands.
func (m *Manager) Assembly(ctx context.Context, task string) ([]string, error) {
	m.mu.Lock()
	r := m.runs[task]
	if r == nil || r.Handoff == nil || r.TaskID != task {
		m.mu.Unlock()
		return nil, errHandoff
	}
	h, ws := r.Handoff, r.Workspace
	m.mu.Unlock()
	if !h.current(ctx, ws) {
		return nil, errHandoff
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.runs[task] != r {
		return nil, errHandoff
	}
	return m.assemblyLocked(r)
}

func (m *Manager) assemblyLocked(r *SubagentRun) ([]string, error) {
	h := r.Handoff
	if h == nil {
		return nil, errHandoff
	}
	seen := map[string]bool{}
	rows := []string{"Run " + h.Run, fmt.Sprintf("Attempt %d · %s", h.Attempt, h.Outcome), "Artifact " + h.Artifact}
	var visit func(string) error
	visit = func(id string) error {
		if done, ok := seen[id]; ok {
			if done {
				return nil
			}
			return errHandoff
		}
		dep := m.runs[id]
		if dep == nil || dep.TaskID != id || dep.Workspace != r.Workspace || dep.superseded || dep.Status != "completed" || !h.matches(dep.Handoff) || dep.Summary == "" {
			return errHandoff
		}
		seen[id] = false
		for _, parent := range dep.DependsOn {
			if err := visit(parent); err != nil {
				return err
			}
		}
		seen[id] = true
		label := "✓ " + id
		if len(dep.DependsOn) > 0 {
			label += " ← " + strings.Join(dep.DependsOn, ", ")
		}
		rows = append(rows, label)
		for _, opt := range dep.Optional {
			state := "unavailable"
			if v := m.runs[opt]; v != nil && v.Workspace == r.Workspace && !v.superseded && h.matches(v.Handoff) {
				state = v.Status
			}
			rows = append(rows, "  optional "+opt+" · "+state)
		}
		return nil
	}
	if err := visit(r.TaskID); err != nil {
		return nil, err
	}
	rows = append(rows, "All required reviews submitted. No commands executed.")
	if h.Contract != "" {
		rows = append(rows, "Contract "+h.Contract)
		rows = append(rows, h.Checks...)
		rows = append(rows, "For a fresh verdict supply the original contract and checks.", "agent --verify-assembly "+h.Run+" --artifact "+h.Artifact)
	} else {
		rows = append(rows, "Read-only review · still unverified.")
	}
	return rows, nil
}
