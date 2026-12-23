package tui

import (
	"errors"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
)

// Group once per query or test toggle. The two lists also define the
// keyboard order, independent of the number of rows that fit on screen.
type graphLinks struct {
	all, from, to                                  []codegraph.CallLink
	sourceCount, testCount, in, out, hidden, focus int
}

func (m *GraphModel) setLinks(all []codegraph.CallLink) {
	l := graphLinks{all: all}
	for _, edge := range all {
		if !edge.Incoming {
			l.to = append(l.to, edge)
			l.out += edge.Count
			continue
		}
		if edge.Test {
			l.testCount++
		} else {
			l.sourceCount++
		}
		if (!m.tests && edge.Test) || (m.viewMode == "detail" && m.tests && !edge.Test) {
			l.hidden += edge.Count
			continue
		}
		l.in += edge.Count
		l.from = append(l.from, edge)
	}
	m.links = l
}

func (m GraphModel) pageSize() int {
	_, hints := m.heading()
	footer := strings.Count(m.footer(hints), "\n") + 1
	rows := m.height - footer - 3
	if m.freshness != "" && m.state == codegraph.IndexBuilt && rows > 1 {
		rows--
	}
	switch m.viewMode {
	case "map":
		return max(1, rows-6)
	case "detail":
		if m.tests {
			return max(1, rows-4)
		}
	}
	return max(1, rows-2)
}

func (m GraphModel) linkRows() int {
	if m.viewMode == "map" {
		return max(len(m.links.from), len(m.links.to))
	}
	if m.tests {
		return len(m.links.from)
	}
	return len(m.links.from) + 1 + len(m.links.to)
}

func (m *GraphModel) nextLink(back bool) {
	n := len(m.links.from) + len(m.links.to)
	if m.viewMode == "detail" && m.tests {
		n = len(m.links.from)
	}
	if n == 0 {
		return
	}
	pos := m.links.focus
	if back {
		pos--
		if pos <= 0 {
			pos = n
		}
	} else {
		pos = pos%n + 1
	}
	m.links.focus = pos
	row := pos - 1
	if row >= len(m.links.from) {
		if m.viewMode == "map" {
			row -= len(m.links.from)
		} else {
			row++
		}
	}
	page := m.pageSize()
	m.offset = max(0, min(row-page/2, m.linkRows()-page))
}

func (m GraphModel) focusedLink() codegraph.CallLink {
	i := m.links.focus - 1
	if i < len(m.links.from) {
		return m.links.from[i]
	}
	return m.links.to[i-len(m.links.from)]
}

func (m *GraphModel) followLink() tea.Cmd {
	if m.links.focus == 0 || m.pending != nil {
		return nil
	}
	edge := m.focusedLink()
	for i, f := range m.nodes {
		if f.File != edge.File {
			continue
		}
		// Keep a bounded trail of immutable results. Escape restores the exact
		// search, selection and page even when the jump crossed a file filter.
		prev := *m
		prev.trail = nil
		if len(m.trail) == 12 {
			m.trail = m.trail[1:]
		}
		m.trail = append(m.trail, prev)
		m.matches = []int{i}
		m.cursor, m.offset, m.symbol = 0, 0, 0
		m.tests = false
		m.links = graphLinks{}
		m.symbols = nil
		if m.viewMode == "detail" {
			m.symbols = []codegraph.Symbol{{File: edge.File, ID: edge.ID, Name: edge.Name, Line: edge.Line, Kind: edge.Kind, QualName: edge.QualName}}
		}
		return m.load(m.viewMode)
	}
	m.err = errors.New("index changed, press r to refresh")
	return nil
}

func (m *GraphModel) back() {
	m.stopRead()
	i := len(m.trail) - 1
	prev := m.trail[i]
	prev.trail = m.trail[:i]
	m.trail[i] = GraphModel{}
	prev.width, prev.height = m.width, m.height
	*m = prev
}
