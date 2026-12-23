package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// stackFrame matches lipgloss.JoinVertical(Left, ...). Measure each line
// just once and reserve the padded frame before copying styled text.
func stackFrame(sections []string) string {
	switch len(sections) {
	case 0:
		return ""
	case 1:
		return sections[0]
	}
	type row struct {
		text  string
		cells int
	}
	rows := make([]row, 0, 48)
	widest, extra := 0, 0
	for _, section := range sections {
		for line := range strings.SplitSeq(section, "\n") {
			w := ansi.StringWidth(line)
			rows = append(rows, row{line, w})
			widest = max(widest, w)
			extra += len(line) - w
		}
	}
	var frame strings.Builder
	frame.Grow(extra + (widest+1)*len(rows) - 1)
	padding := strings.Repeat(" ", widest)
	for i, r := range rows {
		if i > 0 {
			frame.WriteByte('\n')
		}
		frame.WriteString(r.text)
		frame.WriteString(padding[r.cells:])
	}
	return frame.String()
}
