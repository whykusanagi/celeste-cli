package ctxmgr

// All consumers estimate the same byte stream, counting framing once per
// message and rounding after tool names and arguments have been included.
const (
	MessageOverhead = 4
	Warn            = 0.75
	Reactive        = 0.80 // legacy utilization advisory, not a prune decision
	Caution         = 0.85
	Critical        = 0.95
	ReserveTokens   = 16000
	PersonaDivisor  = 4
	LiteDivisor     = 2
)

func EstimateBytes(n int) int     { return n / 4 }
func MessageTokens(bytes int) int { return MessageOverhead + EstimateBytes(bytes) }

func WarningLevel(usage float64) string {
	switch {
	case usage >= Critical:
		return "critical"
	case usage >= Caution:
		return "caution"
	case usage >= Warn:
		return "warn"
	default:
		return "ok"
	}
}

func ReplyReserve(window int) int            { return min(window/8, ReserveTokens) }
func HistoryBudget(window, overhead int) int { return max(window-overhead-ReplyReserve(window), 0) }

// ThresholdFor is the last safe size before pruning or summarization.
// On small windows a large fixed prefix must still leave useful history.
func ThresholdFor(window, overhead int) int {
	t := max(window-max(window/10, ReserveTokens), window/2)
	if window <= 0 || overhead <= 0 {
		return t
	}
	return max(t, min(overhead+HistoryBudget(window, overhead)*3/4, t+overhead))
}
