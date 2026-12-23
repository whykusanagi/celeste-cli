package tui

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

func (m GraphModel) Init() tea.Cmd { return nil }

func (m GraphModel) fileMap(w, n int) []string {
	if len(m.matches) == 0 {
		return nil
	}
	file := termsafe.Line(m.nodes[m.matches[m.cursor]].File)
	from, to := m.links.from, m.links.to
	in, out, hidden := m.links.in, m.links.out, m.links.hidden
	rows := []string{graphHotStyle.Render(" " + elideLeft(file, w-2)), "",
		graphPair(ModelStyle.Render(fmt.Sprintf(" %d incoming", in)), graphHotStyle.Render(fmt.Sprintf("%d outgoing ", out)), w)}
	page := max(1, n-6)
	size := max(len(from), len(to))
	start := min(m.offset, max(0, size-page))
	height := min(page, max(size, 1))
	// Each branch joins the selected file at the middle of the viewport.
	center := min(w/4, 24)
	col := max(1, (w-center-12)/2)
	for i := 0; i < height; i++ {
		left, right := strings.Repeat(" ", col+6), ""
		for side, links := range [][]codegraph.CallLink{from, to} {
			k := min(len(links), start+height) - start
			j := i - height/2 + k/2
			if j < 0 || j >= k {
				continue
			}
			edge := links[start+j]
			name := elideLeft(termsafe.Line(edge.File), col-5)
			l, r := "──┤   ", "  ├──→"
			switch {
			case k == 1:
				l, r = "─────→", "─────→"
			case k == 2 && j == 1:
				l, r = "──┴──→", "──┴──→"
			case j == k/2:
				l, r = "──┼──→", "──┼──→"
			case j == 0:
				l, r = "──╮   ", "  ╭──→"
			case j == k-1:
				l, r = "──╯   ", "  ╰──→"
			}
			style := graphNodeStyle
			idx := start + j + 1
			if side == 1 {
				idx += len(from)
			}
			if idx == m.links.focus {
				style = graphLinkStyle
			}
			if side == 0 {
				left = style.Render(padRight(name, col-5)) + graphFilterStyle.Render(fmt.Sprintf("%4d ", edge.Count)+chrome(l))
			} else {
				right = graphSymbolStyle.Render(chrome(r)) + graphHotStyle.Render(fmt.Sprintf("%4d ", edge.Count)) + style.Render(name)
			}
		}
		label := strings.Repeat(" ", center)
		if i == height/2 {
			if center >= 8 {
				label = graphCoreStyle.Render(chrome("◆")) + graphCursorStyle.Width(center-2).Align(lipgloss.Center).Render(elideLeft(filepath.Base(file), center-2)) + graphCoreStyle.Render(chrome("◆"))
			} else {
				label = graphCursorStyle.Render(padRight(filepath.Base(file), center))
			}
		}
		rows = append(rows, left+label+right)
	}
	label := ""
	if m.links.focus > 0 {
		label = constTitleStyle.Render(" " + elideLeft(termsafe.Line(m.focusedLink().File), w-2))
	}
	rows = append(rows, label, graphNodeStyle.Render(" "+graphCount(len(from), "caller file")+chrome(" · ")+graphCount(len(to), "target")+chrome(" · ")+graphCount(hidden, "test call")+" hidden"))
	if size > height {
		rows = append(rows, ModelStyle.Render(fmt.Sprintf(chrome(" Rows %d–%d of %d"), start+1, start+height, size)))
	}
	return rows
}

func (m GraphModel) calls(w, n int) []string {
	if m.symbol >= len(m.symbols) {
		return nil
	}
	s := m.symbols[m.symbol]
	f := m.nodes[m.matches[m.cursor]]
	l := m.links
	rows := []string{graphNodeStyle.Render(fmt.Sprintf(chrome(" Called by %d in source · %d in tests · %d outgoing   %s"), l.sourceCount, l.testCount, len(l.to), termsafe.Line(f.Resolution)))}
	selected := graphCursorStyle.Render(graphPair(chrome(" › ")+termsafe.Line(codegraph.DisplayName(s)), elideLeft(fmt.Sprintf("%s:%d ", termsafe.Line(s.File), s.Line), w/2), w))
	if m.tests {
		rows = append(rows, selected, graphHotStyle.Render(" Test callers"))
	}
	page := max(1, n-len(rows)-1)
	size := m.linkRows()
	start := min(m.offset, max(0, size-page))
	end := min(start+page, size)
	for i := start; i < end; i++ {
		if !m.tests && i == len(l.from) {
			rows = append(rows, selected)
			continue
		}
		prefix := "   ↓ "
		pos := i + 1
		var edge codegraph.CallLink
		if i < len(l.from) {
			edge = l.from[i]
		} else {
			edge = l.to[i-len(l.from)-1]
			pos--
			prefix = "   ├─→ "
			if i == size-1 {
				prefix = "   ╰─→ "
			}
		}
		style := ModelStyle
		if pos == l.focus {
			prefix = " › "
			style = graphLinkStyle
		}
		name := codegraph.DisplayName(codegraph.Symbol{Name: edge.Name, Kind: edge.Kind, QualName: edge.QualName})
		rows = append(rows, graphPair(graphSymbolStyle.Render(chrome(prefix))+style.Render(termsafe.Line(name)), graphNodeStyle.Render(elideLeft(fmt.Sprintf("%s:%d ", termsafe.Line(edge.File), edge.Line), w/2)), w))
	}
	if size > page {
		rows = append(rows, graphNodeStyle.Render(fmt.Sprintf(chrome(" %d–%d of %d"), start+1, end, size)))
	}
	return rows
}

// Only render the visible window. Never pass workspace control sequences to
// the terminal or let a source line end the code fence.
func (m GraphModel) source(w, n int) []string {
	if len(m.lines) == 0 || m.symbol >= len(m.symbols) {
		return nil
	}
	s := m.symbols[m.symbol]
	page := max(1, n-2)
	start := min(m.offset, max(0, len(m.lines)-page))
	end := min(start+page, len(m.lines))
	rows := []string{graphHotStyle.Render(" " + elideLeft(termsafe.Line(s.File), w-2)), ""}
	code := make([]string, end-start)
	truncated := make([]bool, len(code))
	fence := "```"
	for i, l := range m.lines[start:end] {
		line := strings.ReplaceAll(termsafe.Text(l), "\t", "    ")
		code[i] = ansi.Truncate(line, max(1, w-16), "")
		truncated[i] = line != code[i]
		for strings.Contains(code[i], fence) {
			fence += "`"
		}
	}
	lang := m.nodes[m.matches[m.cursor]].Language
	if strings.Trim(lang, "abcdefghijklmnopqrstuvwxyz0123456789_+-") != "" {
		lang = ""
	}
	if w > 35 {
		rendered := strings.Split(strings.Trim(renderMarkdown(fence+lang+"\n"+strings.Join(code, "\n")+"\n"+fence, w), "\n"), "\n")
		if len(rendered) > len(code) && strings.TrimSpace(ansi.Strip(rendered[0])) == "" {
			rendered = rendered[1:]
		}
		if len(rendered) == len(code) {
			code = rendered
		}
	}
	for i, l := range code {
		line := start + i + 1
		num := graphNodeStyle.Render(fmt.Sprintf(" %5d ", line))
		if line == s.Line {
			num = constTitleStyle.Render(fmt.Sprintf(chrome("›%5d "), line))
		}
		// Glamour pads each code row to its own width. Clip padding
		// before adding the gutter so only actual cuts get an ellipsis.
		l = ansi.Truncate(l, max(1, w-10), "")
		if truncated[i] {
			l += graphHotStyle.Render(chrome("…"))
		}
		rows = append(rows, num+graphSymbolStyle.Render(chrome("│ "))+l)
	}
	return rows
}
