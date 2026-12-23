package tui

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/gitsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// The pane identity keeps a late snapshot from replacing a newer one.
type changePane struct {
	kind           string
	lines          []string
	offset, cursor int
	snapshot       *changeSnapshot
	links          map[int]int
}
type changeReady struct {
	pane     *changePane
	snapshot *changeSnapshot
	links    map[int]int
	lines    []string
}

func (m AppModel) inspectChange(kind string) (tea.Model, tea.Cmd) {
	if m.changes != nil && m.changes.kind == kind {
		m.changes = nil
		return m, nil
	}
	var prior *changeSnapshot
	if m.changes != nil {
		prior = m.changes.snapshot
	}
	op := m.lastOperation
	p := &changePane{kind: kind, lines: []string{"Reading " + kind + "…"}}
	m.changes = p
	dir, idx := m.workDir, m.codeGraphIndexer
	return m, func() tea.Msg {
		snapshot := prior
		if snapshot == nil {
			snapshot = diffSnapshot(dir, op)
		}
		ev := changeReady{pane: p, snapshot: snapshot, lines: snapshot.rows}
		if kind == "impact" {
			ev.links = make(map[int]int)
			ev.lines = impactRows(idx, snapshot, ev.links)
		}
		return ev
	}
}

func diffSnapshot(dir string, op *runOperation) *changeSnapshot {
	unavailable := &changeSnapshot{rows: []string{"Git diff unavailable · check the repository and HEAD"}}
	if dir == "" {
		return unavailable
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd, err := gitsafe.Command(ctx, dir, "diff", "--unified=0", "--inter-hunk-context=0", "--src-prefix=a/", "--dst-prefix=b/", "--no-renames", "--no-ext-diff", "--no-textconv", "--no-color", "--ignore-submodules=dirty", "HEAD", "--")
	if err != nil {
		return unavailable
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return unavailable
	}
	const limit = 128 << 10
	buf, err := io.ReadAll(io.LimitReader(pipe, limit+1))
	cut := len(buf) > limit
	if cut || err != nil {
		cancel()
	}
	waitErr := cmd.Wait()
	if err != nil || (!cut && waitErr != nil) {
		return unavailable
	}
	return parseChangeSnapshot(buf[:min(limit, len(buf))], cut, func(path string) string { return changeOwner(ctx, dir, op, path) })
}

func impactRows(idx *codegraph.Indexer, s *changeSnapshot, links map[int]int) []string {
	if idx == nil || idx.Pending() {
		return []string{"No index · /index update to build"}
	}
	state, err := idx.State()
	if err != nil {
		return []string{"Index unavailable"}
	}
	if state != codegraph.IndexBuilt {
		return []string{indexStateLabel(state)}
	}
	if s.id == "" {
		return s.rows
	}
	if strings.HasSuffix(s.id, "…") {
		return []string{"Diff truncated · impact unavailable for partial capture"}
	}
	before, err := idx.IndexedSourcesID()
	if err != nil {
		return []string{"Index revision unavailable"}
	}
	r, err := idx.AnalyzeRanges(s.ranges)
	if err != nil {
		return []string{"Impact unavailable · check HEAD and /index status"}
	}
	after, err := idx.IndexedSourcesID()
	if err != nil || after != before {
		return []string{"Indexed sources changed · r refresh"}
	}
	lines := impactLinks(r, s, links)
	lines[0] = "Indexed sources " + after + " · " + lines[0]
	return lines
}

func impactLinks(r *codegraph.ImpactResult, snapshot *changeSnapshot, links map[int]int) []string {
	rows := []string{"Index may be stale · /index update to refresh"}
	if len(r.DirectlyChanged) == 0 {
		return append(rows, "No indexed symbols overlap changed lines")
	}
	for _, group := range []struct {
		title string
		syms  []codegraph.ImpactSymbol
	}{
		{"Changed symbols", r.DirectlyChanged}, {"Callers · up to 3 hops", r.AffectedCallers},
	} {
		rows = append(rows, fmt.Sprintf("▸ %s   %d", group.title, len(group.syms)))
		for _, s := range group.syms[:min(250, len(group.syms))] {
			label := "  "
			if strings.Contains(s.File, "_test.") || strings.Contains(s.File, ".test.") || strings.Contains(s.File, ".spec.") {
				label = "  [test candidate] "
			}
			name := s.Name
			if s.Qualified != "" {
				name = s.Qualified
			}
			if snapshot != nil && s.Origin != nil {
				if hunk, ok := snapshot.targets[*s.Origin]; ok {
					links[len(rows)] = hunk
				}
			}
			rows = append(rows, label+termsafe.Line(name)+fmt.Sprintf("   %s:%d", termsafe.Line(s.File), s.Line))
			if len(s.Via) > 0 {
				if hunk, ok := links[len(rows)-1]; ok {
					links[len(rows)] = hunk
				}
				rows = append(rows, fmt.Sprintf("    ↳ depth %d → %s", len(s.Via), termsafe.Line(strings.Join(s.Via, " → "))))
			}
		}
		if len(group.syms) > 250 {
			rows = append(rows, "  … first 250 shown")
		}
	}
	rows = append(rows, fmt.Sprintf("▸ No indexed test call   %d", len(r.UncoveredByTests)))
	for _, name := range r.UncoveredByTests[:min(250, len(r.UncoveredByTests))] {
		rows = append(rows, "  "+termsafe.Line(name))
	}
	return rows
}

func (m AppModel) changeKey(key string) AppModel {
	p := m.changes
	page := max(1, m.height-2)
	if m.reviewWidth() > 0 {
		page--
	}
	switch key {
	case "esc":
		m.changes = nil
		return m
	case "up":
		p.cursor--
	case "down":
		p.cursor++
	case "pgup":
		p.cursor -= page
	case "pgdown":
		p.cursor += page
	case "home":
		p.jump(0)
	case "end":
		p.cursor = len(p.lines) - 1
	case "enter":
		if p.snapshot != nil {
			if p.kind == "diff" && p.cursor < len(p.snapshot.files) {
				p.jump(p.snapshot.files[p.cursor])
			} else if row, ok := p.links[p.cursor]; ok {
				p.kind = "diff"
				p.lines = p.snapshot.rows
				p.links = nil
				p.jump(row)
			}
		}
	case "[", "]":
		if p.snapshot != nil && p.kind == "diff" {
			target := -1
			for _, h := range p.snapshot.hunks {
				if key == "]" && h > p.cursor {
					target = h
					break
				}
				if key == "[" && h < p.cursor {
					target = h
				}
			}
			p.jump(target)
		}
	}
	p.cursor = max(0, min(p.cursor, len(p.lines)-1))
	p.offset = max(0, min(p.cursor, max(p.offset, p.cursor-page+1)))
	return m
}

func (m AppModel) changeView() string {
	p := m.changes
	page := max(1, m.height-2)
	start := max(0, min(max(p.offset, p.cursor-page+1), p.cursor, len(p.lines)-page))
	end := min(len(p.lines), start+page)
	title := " F3 DIFF"
	if p.kind == "impact" {
		title = " F4 IMPACT"
	}
	if p.snapshot != nil {
		title += " · HEAD · " + p.snapshot.id + " · separate from saved checks"
	}
	rows := []string{graphPair(graphHeaderStyle.Render(title+" "), graphNodeStyle.Render(fmt.Sprintf("%d/%d ", end, len(p.lines))), m.width)}
	for i, line := range p.lines[start:end] {
		style := graphValueStyle
		switch {
		case strings.HasPrefix(line, "diff --git"), strings.HasPrefix(line, "▸"):
			style = graphHotStyle
		case strings.HasPrefix(line, "@@"):
			style = graphFilterStyle
		case strings.HasPrefix(line, "+"):
			style = SkillCompletedStyle
		case strings.HasPrefix(line, "-"):
			style = SkillErrorStyle
		}
		if start+i == p.cursor {
			line = "› " + line
		} else {
			line = "  " + line
		}
		rows = append(rows, style.Render(fitWidth(strings.ReplaceAll(line, "\t", "    "), m.width)))
	}
	for len(rows) < m.height-1 {
		rows = append(rows, "")
	}
	hint := " Esc feed · F3 diff · F4 impact · Enter hunk · [ ] prev/next · r refresh"
	if m.width < 74 {
		hint = " Esc back  Enter hunk  [ ] move  r sync"
	}
	rows = append(rows, graphKeyStyle.Render(hint))
	return fitWidth(strings.Join(rows[:min(len(rows), max(0, m.height))], "\n"), m.width)
}
