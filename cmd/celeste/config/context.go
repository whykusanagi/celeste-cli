package config

import (
	"fmt"

	ctxmgr "github.com/whykusanagi/celeste-cli/v2/cmd/celeste/context"
)

// ContextTracker monitors token usage and context window status for a session.
// It is a thin wrapper around ctxmgr.TokenBudget, keeping the same external
// API so that tui/app.go and commands/ callers do not need wholesale changes.
type ContextTracker struct {
	Session          *Session
	Model            string
	MaxTokens        int
	CurrentTokens    int
	PromptTokens     int
	CompletionTokens int

	// Thresholds (kept for backward compatibility)
	WarnThreshold     float64 // 0.75
	CautionThreshold  float64 // 0.85
	CriticalThreshold float64 // 0.95

	// Tracking
	LastWarningLevel string
	CompactionCount  int
	TruncationCount  int

	// Underlying budget (exported so callers can use it directly if needed)
	Budget *ctxmgr.TokenBudget
}

// NewContextTracker creates a new context tracker for a session.
// It initialises an internal ctxmgr.TokenBudget.
func NewContextTracker(session *Session, model string, contextLimitOverride ...int) *ContextTracker {
	var maxTokens int
	if len(contextLimitOverride) > 0 && contextLimitOverride[0] > 0 {
		maxTokens = contextLimitOverride[0]
	} else {
		maxTokens = ctxmgr.GetModelLimit(model)
	}

	// Calculate token breakdown from message history
	promptTokens, completionTokens, totalTokens := EstimateSessionTokensByRole(session)

	// Use session's TokenCount if it's higher (from API tracking)
	currentTokens := session.TokenCount
	if currentTokens <= 0 { // a negative count from a damaged file is unknown too
		currentTokens = totalTokens
	}

	// Create the underlying budget.
	// We don't have separate system-prompt / tool-def counts here, so they
	// are folded into history for now.
	budget := ctxmgr.NewTokenBudget(maxTokens, 0, 0)
	budget.SetHistoryTokens(currentTokens)

	return &ContextTracker{
		Session:           session,
		Model:             model,
		MaxTokens:         maxTokens,
		CurrentTokens:     currentTokens,
		PromptTokens:      promptTokens,
		CompletionTokens:  completionTokens,
		WarnThreshold:     ctxmgr.Warn,
		CautionThreshold:  ctxmgr.Caution,
		CriticalThreshold: ctxmgr.Critical,
		LastWarningLevel:  "ok",
		CompactionCount:   0,
		TruncationCount:   0,
		Budget:            budget,
	}
}

// FollowModel keeps the compaction budget and visible usage on the same
// window when a model changes or a catalog refresh finishes.
func (ct *ContextTracker) FollowModel(model string, limit int) {
	if limit <= 0 || ct.Model == model && ct.MaxTokens == limit {
		return
	}
	ct.Model = model
	ct.MaxTokens = limit
	ct.Budget = ctxmgr.NewTokenBudget(limit, 0, 0)
	ct.Budget.SetHistoryTokens(ct.CurrentTokens)
}

// UpdateTokens updates token counts from API response.
func (ct *ContextTracker) UpdateTokens(prompt, completion, total int) {
	if total > 0 {
		ct.CurrentTokens = total
	}
	if prompt > 0 {
		ct.PromptTokens = prompt
	}
	if completion > 0 {
		ct.CompletionTokens = completion
	}

	// Update session token count
	if ct.Session != nil {
		ct.Session.TokenCount = ct.CurrentTokens
	}

	// Keep budget in sync
	if ct.Budget != nil {
		if prompt > 0 && completion > 0 {
			ct.Budget.AddTurn(prompt, completion)
		} else {
			ct.Budget.SetHistoryTokens(ct.CurrentTokens)
		}
	}
}

// GetUsagePercentage returns the percentage of context window used (0.0 to 1.0).
func (ct *ContextTracker) GetUsagePercentage() float64 {
	if ct.MaxTokens == 0 {
		return 0.0
	}
	return float64(ct.CurrentTokens) / float64(ct.MaxTokens)
}

// GetWarningLevel returns the current warning level based on usage percentage.
// Uses the tracker's own CurrentTokens/MaxTokens rather than delegating to the
// budget, because external code may set CurrentTokens directly.
func (ct *ContextTracker) GetWarningLevel() string {
	usage := ct.GetUsagePercentage()
	if usage >= ct.CriticalThreshold {
		return "critical"
	} else if usage >= ct.CautionThreshold {
		return "caution"
	} else if usage >= ct.WarnThreshold {
		return "warn"
	}
	return "ok"
}

// ShouldCompact returns true if auto-compaction should be triggered.
func (ct *ContextTracker) ShouldCompact() bool {
	return ct.GetUsagePercentage() >= ctxmgr.Reactive
}

// GetRemainingTokens returns the number of tokens remaining before limit.
func (ct *ContextTracker) GetRemainingTokens() int {
	remaining := ct.MaxTokens - ct.CurrentTokens
	if remaining < 0 {
		return 0
	}
	return remaining
}

// EstimateMessagesUntilLimit estimates how many messages can be sent before
// hitting the warning threshold.
func (ct *ContextTracker) EstimateMessagesUntilLimit(avgTokensPerMsg int) int {
	if avgTokensPerMsg <= 0 {
		avgTokensPerMsg = 500
	}

	warnThreshold := int(float64(ct.MaxTokens) * ct.WarnThreshold)
	tokensUntilWarn := warnThreshold - ct.CurrentTokens

	if tokensUntilWarn <= 0 {
		return 0
	}

	return tokensUntilWarn / avgTokensPerMsg
}

// GetContextSummary returns a formatted summary of context usage.
func (ct *ContextTracker) GetContextSummary() string {
	current := ctxmgr.FormatTokenCount(ct.CurrentTokens)
	max := ctxmgr.FormatTokenCount(ct.MaxTokens)
	percentage := ct.GetUsagePercentage() * 100

	return fmt.Sprintf("%s/%s (%.1f%%)", current, max, percentage)
}
