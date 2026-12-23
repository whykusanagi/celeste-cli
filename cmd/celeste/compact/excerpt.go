package compact

import (
	"fmt"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/textutil"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// FallbackExcerpt is the neutral view when a model cannot replay an opaque
// summary. Do not make a second model call or expose raw provider payloads.
// Keep the oldest goal and a few recent statements, never tool bodies.
func FallbackExcerpt(head []tui.ChatMessage) string {
	const notice = "Partial transcript only. Earlier context was compacted on another request. Verify missing details before acting."
	var out strings.Builder
	out.WriteString(notice)
	start := summaryPrefix(head)
	if start > 0 {
		prev, _ := strings.CutPrefix(head[0].Content, summaryOpen+"\n")
		prev, _, _ = strings.Cut(prev, summaryClose)
		prev, _, _ = strings.Cut(prev, "\n\n"+stateHeading+"\n")
		out.WriteString("\n" + textutil.CutBytes(strings.TrimSpace(strings.TrimPrefix(prev, notice)), 2048))
	}
	var recent []int
	for i := len(head) - 1; i >= start && len(recent) < 3; i-- {
		m := head[i]
		if m.Role != "user" && m.Role != "assistant" || strings.TrimSpace(m.Content) == "" || m.Metadata["hidden"] == true {
			continue
		}
		recent = append(recent, i)
	}
	if start == 0 {
		for i, m := range head {
			if m.Role == "user" && m.Metadata["hidden"] != true && strings.TrimSpace(m.Content) != "" {
				if len(recent) > 0 && i < recent[len(recent)-1] {
					fmt.Fprintf(&out, "\n[user] %s", textutil.CutBytes(m.Content, 2048))
				}
				break
			}
		}
	}
	for i := len(recent) - 1; i >= 0; i-- {
		m := head[recent[i]]
		fmt.Fprintf(&out, "\n[%s] %s", m.Role, textutil.CutBytes(m.Content, 1024))
	}
	return out.String()
}
