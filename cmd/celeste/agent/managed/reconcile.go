package managed

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

// observePending is a read-only projection. A matching file alone says
// nothing about the rest of the workspace or who wrote the bytes.
func observePending(frame *Event, snap *snapshot) bool {
	op := frame.Operation
	frame.Outcome, frame.Reason, frame.Next, frame.Answer = "blocked", "write_unknown", "reconcile", ""
	frame.Resumable = false
	matched := false
	if snap != nil {
		if data, ok := snap.files[op.Path]; ok {
			op.Observed = hash(data)
			switch op.Observed {
			case op.Postimage:
				op.State = "postimage_observed"
				matched = snap.digest == frame.Candidate
			case op.Preimage:
				op.State = "preimage_observed"
				matched = snap.digest == frame.Artifact
			default:
				op.State = "diverged"
			}
		}
	}
	if !matched {
		for i := range frame.Checks {
			frame.Checks[i].Verdict = "stale"
		}
		frame.Next = "inspect"
	}
	return matched
}

// Reconcile records a matching snapshot after a writer has exited. It never
// replays a write, runs a saved command or upgrades an observation to approval.
func Reconcile(ctx context.Context, ws, id string, out io.Writer) int {
	return withLockedEdit(ws, id, out, func(s *store, frame Event) int {
		return reconcileLocked(ctx, s, frame, out)
	})
}

func withLockedEdit(ws, id string, out io.Writer, action func(*store, Event) int) int {
	if !validID.MatchString(id) {
		return Reject(out, "invalid_run_id")
	}
	s, err := openStore(ws, false)
	if err != nil {
		return blocked(out, "status_unavailable")
	}
	defer s.Close()
	initial, err := s.load(id)
	if err != nil {
		return blocked(out, "status_unavailable")
	}
	if initial.Access != "edit" || initial.Operation == nil {
		return blocked(out, "no_pending_edit")
	}
	// Use the same lock order as Review. Re-read after both locks.
	release, err := s.acquire("review-" + s.scope[:32])
	if err != nil {
		return blocked(out, "workspace_busy")
	}
	defer release()
	unlock, err := s.acquire(id)
	if err != nil {
		return blocked(out, "run_busy")
	}
	defer unlock()
	frame, err := s.load(id)
	if err != nil {
		return blocked(out, "status_unavailable")
	}
	return action(s, frame)
}

func reconcileLocked(ctx context.Context, s *store, frame Event, out io.Writer) int {
	id := *frame.ID
	op := frame.Operation
	if frame.Access != "edit" || frame.Phase != "apply" || op == nil || op.ID != id+"-1" || op.State != "pending" || op.Preimage == op.Postimage || s.resume != nil {
		return blocked(out, "no_pending_edit")
	}
	snap, err := capture(ctx, s.home, s.ws)
	if err != nil || ctx.Err() != nil {
		return blocked(out, "snapshot_unavailable")
	}
	matched := observePending(&frame, snap)
	frame.Event = "result"
	// Leave divergent or inaccessible targets pending. Report bounded hashes
	// only. Workspace bytes never leave the original permission boundary.
	if matched {
		frame.Seq++
		frame.Phase = "reconcile"
		frame.Reason = op.State
		if op.State == "postimage_observed" {
			frame.Artifact = frame.Candidate
			frame.Next = "reverify"
		} else {
			frame.Next = "fresh_authorization"
		}
		frame.projectTaskMemory()
		if err := s.save(frame); err != nil {
			return blocked(out, "persistence_failed")
		}
	}
	if !matched {
		frame.projectTaskMemory()
	}
	if json.NewEncoder(out).Encode(frame) != nil {
		return 1
	}
	return 3 // An observation alone cannot satisfy a caller's contract.
}

// Reverify runs only checks supplied afresh by a caller. The caller must
// reproduce the original contract digest, including every command binding.
func Reverify(ctx context.Context, id string, req Request, out io.Writer) int {
	return verifySaved(ctx, id, "", req, out)
}

// VerifyAssembly re-runs the complete caller-bound suite on a previously
// accepted artifact. No provider, agent-supplied commands or write path.
func VerifyAssembly(ctx context.Context, id, artifact string, req Request, out io.Writer) int {
	if len(artifact) != 64 {
		return Reject(out, "invalid_artifact")
	}
	return verifySaved(ctx, id, artifact, req, out)
}

func verifySaved(ctx context.Context, id, artifact string, req Request, out io.Writer) int {
	return withLockedEdit(req.Workspace, id, out, func(s *store, frame Event) int {
		op := frame.Operation
		if frame.Access != "edit" || op == nil || op.ID != id+"-1" || op.Preimage == op.Postimage || frame.Artifact != frame.Candidate || s.resume != nil {
			return blocked(out, "no_observed_edit")
		}
		observed := op.State == "postimage_observed" && op.Observed == op.Postimage
		if artifact != "" {
			if frame.Artifact != artifact || (!observed && op.State != "confirmed") || (frame.Phase != "assembly_verification" && (frame.Event != "result" || frame.Outcome != "accepted")) {
				return blocked(out, "assembly_mismatch")
			}
		} else if !observed || frame.Outcome == "accepted" || (frame.Phase != "reconcile" && frame.Phase != "reverification") {
			return blocked(out, "no_observed_edit")
		}
		snap, err := capture(ctx, s.home, s.ws)
		if ctx.Err() != nil {
			return preflight(out, "cancelled", "cancelled", "inspect", 130)
		}
		if err != nil || snap.digest != frame.Candidate {
			return blocked(out, "stale")
		}
		e, err := bind(req, s.ws, snap)
		if err != nil || e.digest != frame.Contract || e.Paths[0] != op.Path || hash(snap.files[op.Path]) != op.Postimage {
			return Reject(out, "contract_mismatch")
		}
		if !e.allowed() {
			return blocked(out, "policy")
		}
		if !preflightSandbox(ctx) {
			return blocked(out, "sandbox_unavailable")
		}
		frame.Attempt++
		frame.Checks = nil
		if artifact == "" {
			frame.Changed = nil
		} else {
			frame.Phase = "assembly_verification"
		}
		frame.Answer, frame.Outcome, frame.Reason, frame.Next = "", "", "", ""
		frame.Resumable = false
		if frame.Phase == "reconcile" {
			frame.Limitations = append(frame.Limitations, "Observed file content verified independently of authorship.")
		}
		r := &reporter{s: s, frame: frame, out: out, start: time.Now(), publish: req.Publish}
		return r.checkCandidate(ctx, e, snap.files[op.Path], nil)
	})
}
