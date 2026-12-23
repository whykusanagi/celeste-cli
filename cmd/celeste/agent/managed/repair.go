package managed

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/llm"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
)

// repairRequested is internal to the verification → proposal transition.
const repairRequested = -1

type RejectedCandidate struct {
	Candidate string  `json:"candidate_digest"`
	Checks    []Check `json:"checks"`
	Next      string  `json:"next_action"`
}

func (r *reporter) canRepair() bool {
	if len(r.frame.Rejected) >= r.repairs || r.frame.Turns >= r.frame.MaxTurns {
		return false
	}
	for _, c := range r.frame.Checks {
		if c.Required && c.Verdict != "passed" && c.Kind != "test_failed" && c.Kind != "command_failed" {
			return false
		}
	}
	return true
}

// Only the criterion IDs and structured outcomes return to the worker.
// Keep private diagnostics, verifier commands and old proposals out of the
// fresh request. Every criterion runs again on the assembled candidate.
func (r *reporter) repair(ctx context.Context, l *loop.Loop, history []loop.Message, cfg *config.Config, usage func(string, *llm.TokenUsage)) int {
	var feedback strings.Builder
	feedback.WriteString("The proposed candidate failed verification. No workspace change was applied. Correct the failed behavior in the same authorized file. Preserve passing behavior. Read the original file and propose one different replacement. All checks will run again.\n")
	for _, c := range r.frame.Checks {
		fmt.Fprintf(&feedback, "%s required=%t %s exit=%d\n", c.ID, c.Required, c.Kind, c.Exit)
	}
	r.frame.Rejected = append(r.frame.Rejected, RejectedCandidate{Candidate: r.frame.Candidate, Checks: r.frame.Checks, Next: "correct_failed_criteria"})
	r.lastObservation = ""
	r.frame.Phase = "correction"
	r.frame.Candidate = ""
	r.frame.Answer = ""
	r.frame.Checks = nil
	r.edit.ready = false
	r.edit.proposed = ""
	if err := r.emit("phase"); err != nil {
		return 1
	}
	if len(history) == 0 {
		return r.finish("blocked", "missing_contract", "inspect", 3)
	}
	next := []loop.Message{history[0], {Role: "user", Content: feedback.String(), Timestamp: time.Now()}}
	limits := l.Limits
	limits.MaxTurns = r.frame.MaxTurns - r.frame.Turns
	retry := &loop.Loop{Client: l.Client, Tools: l.Tools, Limits: limits, SessionID: l.SessionID}
	return r.reviewLoop(ctx, retry, next, cfg, usage)
}
