package compact

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// SummarizeFunc sends a system and a user prompt to a model (the small-model
// role) and returns its text reply.
type SummarizeFunc func(ctx context.Context, system, user string) (string, error)

const (
	// keepTokens is how much of the newest history a summary keeps verbatim.
	keepTokens = 20_000
	// maxTranscriptBytes bounds what the summarizer reads.
	maxTranscriptBytes = 240_000
	// maxToolBodyBytes bounds each tool result in the transcript.
	maxToolBodyBytes = 2_000

	summaryAck   = "Understood. Continuing from the summary."
	summaryOpen  = "<compacted-context>"
	summaryClose = "</compacted-context>"
)

// KeepFor is how much of the newest history a summary keeps verbatim on a
// window: keepTokens, or a quarter of the window when that is smaller. An
// unknown window (0) keeps keepTokens.
func KeepFor(window int) int {
	if q := window / 4; window > 0 && q < keepTokens {
		return q
	}
	return keepTokens
}

// SummarySystemPrompt is the structured template the summarizer fills in.
// The goal is restated from the original request because it is the one
// thing a chain of summaries most easily drifts from.
const SummarySystemPrompt = `You compact a coding session so work can continue in a fresh context window.
Write a summary with exactly these sections, in this order, as Markdown headings:

## Goal
The user's ORIGINAL request, restated precisely (not the latest sub-task).
## Constraints & preferences
Requirements, preferences and rules the user stated.
## Progress
### Done
### In progress
### Blocked
## Key decisions
Decisions made and why.
## Critical context
Facts needed to continue: error messages, commands, names, values, findings.
## Files
Files read and files modified, with one line on each.
## Next step
The single next action.

Be specific and factual; keep paths, identifiers and error text exact. If a previous summary is given, merge it: keep what is still true, update what changed. Do not address the user.`

// SummaryOptions controls a summary.
type SummaryOptions struct {
	// KeepTokens of the newest history stay verbatim; 0 means
	// KeepWithin(Window, Overhead).
	KeepTokens int
	// Window is the model's context window; it sizes the kept tail when
	// KeepTokens is 0 (#234).
	Window int
	// Focus is an optional instruction from /compact [focus].
	Focus string
	// All summarizes the whole history, keeping no tail (/handoff).
	All bool
	// Overhead is the fixed prefix (system prompt, tool schemas) the
	// requests carry; on a crowded window it shrinks the kept tail
	// (KeepWithin). 0 keeps KeepFor(Window).
	Overhead int
	// State is RenderState's output, appended inside the summary's
	// <compacted-context> (#200). "" adds nothing.
	State string
}

// SummaryResult describes a summary.
type SummaryResult struct {
	// Cut is how many leading messages the summary replaced.
	Cut           int
	Summary       string
	TokensBefore  int
	TokensAfter   int
	HadPrevious   bool
	MessagesAfter int
}

// Line is a one-line description for logs and the UI.
func (r SummaryResult) Line() string {
	return fmt.Sprintf("summarized %d messages (~%d → ~%d tokens)", r.Cut, r.TokensBefore, r.TokensAfter)
}

// ErrNothingToSummarize means the history is all inside the kept tail, or
// the part before it is too small for a summary to shrink.
var ErrNothingToSummarize = errors.New("nothing to summarize: the older history is too small to shrink")

// CutIndex returns where the kept tail starts: the newest keep tokens,
// extended back so the tail never starts with a tool result (a tool result
// must follow the assistant turn that called it).
func CutIndex(msgs []tui.ChatMessage, keep int) int {
	if len(msgs) == 0 {
		return 0
	}
	if keep <= 0 {
		keep = keepTokens
	}
	cut := protectedBoundary(msgs, keep)
	if cut >= len(msgs) {
		// Even the newest message is over keep: still keep the latest turn.
		cut = len(msgs) - 1
	}
	for cut > 0 && msgs[cut].Role == "tool" {
		cut--
	}
	// Never strand an acknowledgement or stale state in the kept tail.
	if cut < summaryPrefix(msgs) {
		return 0
	}
	return cut
}

// Summarize replaces the history before the kept tail with a structured
// summary written by summarize. A previous summary at the head is fed back
// in, so summaries accumulate instead of losing earlier work.
func Summarize(ctx context.Context, msgs []tui.ChatMessage, opts SummaryOptions, summarize SummarizeFunc) ([]tui.ChatMessage, SummaryResult, error) {
	if summarize == nil {
		return msgs, SummaryResult{}, errors.New("no summarizer configured")
	}
	cut := len(msgs)
	if !opts.All {
		keep := opts.KeepTokens
		if keep <= 0 {
			keep = KeepWithin(opts.Window, opts.Overhead)
		}
		cut = CutIndex(msgs, keep)
	}
	if cut <= 0 {
		return msgs, SummaryResult{}, ErrNothingToSummarize
	}
	head, tail := msgs[:cut], msgs[cut:]

	prompt, hadPrevious := summaryPrompt(head, opts.Focus)
	text, err := summarize(ctx, SummarySystemPrompt, prompt)
	if err != nil {
		return msgs, SummaryResult{}, fmt.Errorf("summarize: %w", err)
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return msgs, SummaryResult{}, errors.New("summarize: the model returned an empty summary")
	}

	out := SummaryMessages(text, opts.State, len(tail) > 0 && tail[0].Role == "user")
	out = append(out, tail...)
	res := SummaryResult{
		Cut:           cut,
		Summary:       text,
		TokensBefore:  Estimate(msgs),
		TokensAfter:   Estimate(out),
		HadPrevious:   hadPrevious,
		MessagesAfter: len(out),
	}
	if !opts.All && res.TokensAfter >= res.TokensBefore {
		// Only a small head was old enough to cut; replacing it would grow the context.
		return msgs, SummaryResult{}, ErrNothingToSummarize
	}
	return out, res, nil
}

// SummaryText is the content of the message that stands in for summarized
// history: the summary and the authoritative state inside
// <compacted-context>, then the instruction to continue.
func SummaryText(summary, state string) string {
	body := strings.TrimSpace(summary)
	if state = strings.TrimSpace(state); state != "" {
		body += "\n\n" + state
	}
	return summaryOpen + "\n" + body + "\n" + summaryClose +
		"\nThe earlier part of this conversation was compacted into the summary above. Continue the work from it."
}

// StateMessage carries only the state, for a server compaction whose
// summary is inside a signed block (ruling 9).
func StateMessage(state string) tui.ChatMessage {
	return tui.ChatMessage{Role: "user", Content: summaryOpen + "\n" + strings.TrimSpace(state) + "\n" + summaryClose, Timestamp: time.Now()}
}

// SummaryMessages builds the messages that stand in for the summarized
// history: a user message carrying the summary and state (not a system
// message, which some providers drop mid-conversation) and, when the kept
// tail starts with a user turn, an assistant acknowledgement so roles still
// alternate.
func SummaryMessages(summary, state string, tailStartsWithUser bool) []tui.ChatMessage {
	now := time.Now()
	out := []tui.ChatMessage{{Role: "user", Content: SummaryText(summary, state), Timestamp: now}}
	if tailStartsWithUser {
		out = append(out, tui.ChatMessage{Role: "assistant", Content: summaryAck, Timestamp: now})
	}
	return out
}

// HandoffText is the opening message of a session started with /handoff:
// the summary of the previous one, for the user to edit and send.
func HandoffText(summary string) string {
	return "Continuing work from a previous session. Handoff notes:\n\n" + strings.TrimSpace(summary) +
		"\n\nPick up from the next steps above."
}

// IsSummary reports whether a message carries a compaction summary.
func IsSummary(m tui.ChatMessage) bool {
	return (m.Role == "user" || (m.Role == "assistant" && tui.CurrentBlocks(m) != nil)) && strings.HasPrefix(m.Content, summaryOpen)
}

// summaryPrefix counts only messages generated by the previous compaction.
// A real assistant reply can immediately follow either form of summary.
func summaryPrefix(msgs []tui.ChatMessage) int {
	if len(msgs) == 0 || !IsSummary(msgs[0]) {
		return 0
	}
	if len(msgs) < 2 || len(msgs[1].ToolCalls) != 0 {
		return 1
	}
	next := msgs[1]
	if msgs[0].Role == "user" {
		if next.Role == "assistant" && next.Content == summaryAck && tui.CurrentBlocks(next) == nil {
			return 2
		}
	} else if next.Role == "user" && strings.HasPrefix(next.Content, summaryOpen+"\n"+stateHeading+"\n") && strings.HasSuffix(next.Content, "\n"+summaryClose) {
		return 2
	}
	return 1
}

// NativeHead preserves a signed summary but omits its obsolete state snapshot.
// The caller still cuts the original history and renders the current state.
func NativeHead(head []tui.ChatMessage) []tui.ChatMessage {
	if summaryPrefix(head) == 2 && head[0].Role == "assistant" {
		return append(head[:1:1], head[2:]...)
	}
	return head
}

// summaryPrompt renders the head of the conversation for the summarizer.
func summaryPrompt(head []tui.ChatMessage, focus string) (string, bool) {
	var b strings.Builder
	previous := ""
	start := summaryPrefix(head)
	if start > 0 {
		body := strings.TrimPrefix(head[0].Content, summaryOpen)
		if i := strings.Index(body, summaryClose); i >= 0 {
			body = body[:i]
		}
		// The state block is re-rendered from the records, never
		// summarized. Cut the block SummaryText (or StateMessage) appended,
		// not a heading the summarizer echoed in its prose.
		body = "\n" + body
		if k := strings.LastIndex(body, "\n\n"+stateHeading+"\n"); k >= 0 {
			body = body[:k]
		}
		previous = strings.TrimSpace(body)
	}
	if previous != "" {
		b.WriteString("Previous summary (merge it; the original goal is in it):\n")
		b.WriteString(previous)
		b.WriteString("\n\n")
	}
	if focus = strings.TrimSpace(focus); focus != "" {
		fmt.Fprintf(&b, "The user asked the summary to focus on: %s\n\n", focus)
	}

	var t strings.Builder
	for _, m := range head[start:] {
		switch {
		case m.Role == "tool":
			body := m.Content
			if len(body) > maxToolBodyBytes {
				body = body[:maxToolBodyBytes] + fmt.Sprintf(" …[%d more bytes]", len(m.Content)-maxToolBodyBytes)
			}
			fmt.Fprintf(&t, "[tool result: %s]\n%s\n\n", m.Name, body)
		case len(m.ToolCalls) > 0:
			if strings.TrimSpace(m.Content) != "" {
				fmt.Fprintf(&t, "[assistant]\n%s\n", m.Content)
			}
			for _, tc := range m.ToolCalls {
				args := tc.Arguments
				if len(args) > 500 {
					args = args[:500] + "…"
				}
				fmt.Fprintf(&t, "[assistant calls %s] %s\n", tc.Name, args)
			}
			t.WriteString("\n")
		default:
			fmt.Fprintf(&t, "[%s]\n%s\n\n", m.Role, m.Content)
		}
	}
	transcript := t.String()
	if len(transcript) > maxTranscriptBytes {
		// Keep the start (the original request) and the most recent part.
		half := maxTranscriptBytes / 2
		transcript = transcript[:half] + "\n…[middle of the transcript omitted]…\n" + transcript[len(transcript)-half:]
	}
	b.WriteString("Conversation to summarize:\n\n")
	b.WriteString(transcript)
	return b.String(), previous != ""
}
