package tui

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// Project the public status response only. No prompt, answer, or transcript
// enters the pane, chat history, or model context.
type runCheck struct {
	ID, Verdict, Evidence, Kind string
	InputDigest                 string `json:"input_digest"`
	Required, Truncated         bool
	TimedOut                    bool `json:"timed_out"`
	Exit                        int
	Tests                       *int
}

type runOperation struct{ State, Path, Preimage, Postimage string }
type inspectorNote struct {
	Text, Source, Evidence string
	Attempt                int
	Stale                  bool
}
type inspectorMemory struct {
	Confirmed, Rejected, Next, Unresolved []inspectorNote
	Stale                                 bool
}

type runSnapshot struct {
	Memory                         *inspectorMemory `json:"task_memory"`
	Operation                      *runOperation    `json:"operation"`
	Schema                         int              `json:"schema_version"`
	ID                             string           `json:"run_id"`
	Artifact                       string           `json:"artifact_digest"`
	Next                           string           `json:"next_action"`
	Outcome, Phase, Reason, Access string
	Attempt, Turns                 int
	Checks                         []runCheck
}

type runStatusResult struct {
	generation int
	data       runSnapshot
	ok         bool
}

type runInspector struct {
	diagnostic         func(string, string, string) (string, error)
	lookup             func(context.Context, string, string, io.Writer) int
	cancel             context.CancelFunc
	generation, cursor int
	id, note           string
	open, detail       bool
	data               runSnapshot
}

func (m AppModel) WithDiagnostic(f func(string, string, string) (string, error)) AppModel {
	m.inspector.diagnostic = f
	return m
}

// WithRunStatus injects the CLI's local, read-only status lookup.
func (m AppModel) WithRunStatus(f func(context.Context, string, string, io.Writer) int) AppModel {
	m.inspector.lookup = f
	return m
}

var managedID = regexp.MustCompile("^review-[a-f0-9]{32}$")

func (p *runInspector) close() {
	if p.cancel != nil {
		p.cancel()
	}
	*p = runInspector{id: p.id, lookup: p.lookup, diagnostic: p.diagnostic, generation: p.generation + 1}
}

func (m AppModel) inspectRun(args []string) (tea.Model, tea.Cmd) {
	p := &m.inspector
	p.close()
	m.lastOperation = nil
	p.open = true
	if len(args) == 1 && args[0] != "checks" && managedID.MatchString(args[0]) {
		p.id = args[0]
	} else if len(args) > 1 || len(args) == 1 && args[0] != "checks" {
		p.id = ""
		p.note = "Use /run <managed run ID> in this workspace."
		return m, nil
	}
	if p.id == "" {
		p.note = "Open a saved run with /run <managed run ID>."
		return m, nil
	}
	if p.lookup == nil {
		p.note = "Managed status unavailable."
		return m, nil
	}
	p.note = "Checking workspace freshness…"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	p.cancel = cancel
	lookup, ws, id, generation := p.lookup, m.workDir, p.id, p.generation
	return m, func() tea.Msg {
		defer cancel()
		var buf bytes.Buffer
		ev := runStatusResult{generation: generation}
		ev.ok = lookup(ctx, ws, id, &buf) == 0 && json.Unmarshal(buf.Bytes(), &ev.data) == nil && ev.data.Schema == 1 && ev.data.ID == id && ctx.Err() == nil
		return ev
	}
}

func (m AppModel) receivedRun(ev runStatusResult) AppModel {
	p := &m.inspector
	if !p.open || p.generation != ev.generation {
		return m
	}
	p.generation++
	if !ev.ok {
		p.note = "Run unavailable in this workspace."
		return m
	}
	p.note = ""
	p.data = ev.data
	m.lastOperation = ev.data.Operation
	sort.SliceStable(p.data.Checks, func(i, j int) bool {
		return p.data.Checks[i].Verdict != "passed" && p.data.Checks[j].Verdict == "passed"
	})
	return m
}

func (m AppModel) showInspector() bool {
	return m.inspector.open && m.viewMode == "chat" && !m.selectorActive && !m.mcpPanel.Active() && !m.permissionPrompt.Active() && !m.askPrompt.Active()
}

func (m *AppModel) inspectorKey(k tea.KeyMsg) (tea.Model, tea.Cmd, bool) {
	p := &m.inspector
	key := keyName(k)
	if key == "f2" && !p.open {
		next, cmd := m.inspectRun(nil)
		return next, cmd, true
	}
	if !m.showInspector() {
		return nil, nil, false
	}
	switch key {
	case "ctrl+c", "f3", "f4":
		p.close()
		return nil, nil, false
	case "esc":
		if p.detail {
			p.detail = false
		} else {
			p.close()
		}
	case "f2", "q":
		p.close()
	case "m":
		if p.data.Memory != nil && !k.Paste {
			m.reader = &resourceReader{name: "Task memory · " + termsafe.Line(p.id), lines: p.data.Memory.rows(m.width)}
		}
	case "d":
		if p.detail && p.cursor < len(p.data.Checks) && p.diagnostic != nil && !k.Paste {
			read, id, ws, c := p.diagnostic, p.id, m.projectDir(), p.data.Checks[p.cursor]
			owner := &resourceReader{}
			m.reader = owner
			return *m, func() tea.Msg {
				text, err := read(ws, id, c.Evidence)
				if err != nil {
					text = "No private diagnostic available"
				} else if text == "" {
					text = "No output from this check"
				}
				return resourceResult{owner: owner, page: &resourceReader{name: "Private check · " + termsafe.Line(c.ID), lines: strings.Split(text, "\n")}}
			}, true
		}
	case "r":
		next, cmd := m.inspectRun(nil)
		return next, cmd, true
	case "up":
		p.cursor = max(0, p.cursor-1)
	case "down":
		if p.cursor+1 < len(p.data.Checks) {
			p.cursor++
		}
	case "enter":
		if len(p.data.Checks) > 0 {
			p.detail = !p.detail
		}
	}
	return *m, nil, true
}

func (p runInspector) render(w, h int) string {
	if h < 1 || w < 1 {
		return ""
	}
	ink := func(c lipgloss.Color, s string) string {
		return lipgloss.NewStyle().Foreground(c).Render(termsafe.Line(s))
	}
	d := p.data
	rows := []string{ink(ColorAccentLight, "◆ Managed checks") + "   " + ink(ColorTextSecondary, p.id)}
	if p.note != "" {
		rows = append(rows, ink(ColorText, p.note))
	} else {
		state := d.Outcome
		if state == "" {
			state = d.Phase
		}
		color := ColorCyanLight
		switch state {
		case "accepted":
			color = ColorSuccess
		case "blocked", "failed", "stalled", "budget":
			color = ColorWarning
		}
		result := ink(color, state)
		if d.Reason != "" {
			result += "  " + ink(ColorText, d.Reason)
		}
		if d.Next != "" && d.Next != "none" {
			result += "  " + ink(ColorPurpleNeon, "→ "+d.Next)
		}
		rows = append(rows, result,
			ink(ColorTextSecondary, fmt.Sprintf("%s · attempt %d · %d turns · snapshot %.12s", d.Access, d.Attempt, d.Turns, d.Artifact)))
		if len(d.Checks) == 0 {
			rows = append(rows, ink(ColorText, "No independent check results recorded."))
		}
		if p.detail && p.cursor < len(d.Checks) {
			c := d.Checks[p.cursor]
			tests := "count unknown"
			if c.Tests != nil {
				tests = fmt.Sprintf("%d ran", *c.Tests)
			}
			rows = append(rows, ink(ColorCyanLight, c.ID+"  "+c.Verdict),
				ink(ColorText, fmt.Sprintf("Exit %d · tests %s", c.Exit, tests)),
				ink(ColorTextSecondary, "Evidence "+c.Evidence))
			if c.Kind != "" {
				rows = append(rows, ink(ColorTextSecondary, fmt.Sprintf("%s · input %.12s", c.Kind, c.InputDigest)))
			}
			if c.TimedOut {
				rows = append(rows, ink(ColorWarning, "Timed out"))
			}
			if c.Truncated {
				rows = append(rows, ink(ColorWarning, "Output truncated"))
			}
		} else {
			page := max(1, h-len(rows)-1)
			start := p.cursor / page * page
			for i := start; i < min(start+page, len(d.Checks)); i++ {
				c := d.Checks[i]
				kind := "advisory"
				if c.Required {
					kind = "required"
				}
				marker := "  "
				if i == p.cursor {
					marker = "› "
				}
				color := ColorWarning
				if c.Verdict == "passed" {
					color = ColorSuccess
				}
				row := ink(ColorAccentLight, marker) + ink(color, c.Verdict) + "  " + ink(ColorText, c.ID) + "  " + ink(ColorTextSecondary, fmt.Sprintf("%s · exit %d", kind, c.Exit))
				if i == p.cursor {
					row = lipgloss.NewStyle().Background(ColorSelectionFill).Render(row)
				}
				rows = append(rows, row)
			}
		}
	}
	if h > 1 {
		hint := "Esc back · Enter details · d log · r refresh"
		if w < 54 {
			hint = "Esc · Enter details · d log · r sync"
		}
		if d.Memory != nil {
			hint = "m memory · " + hint
		}
		rows = append(rows[:min(len(rows), h-1)], ink(ColorPurpleNeon, hint))
	}
	for i := range rows {
		rows[i] = fitWidth(rows[i], w)
	}
	return strings.Join(rows[:min(h, len(rows))], "\n")
}

func (d *inspectorMemory) rows(width int) []string {
	var lines []string
	if d.Stale {
		lines = append(lines, "Stale · verify these observations again")
	}
	for _, group := range []struct {
		name  string
		items []inspectorNote
	}{{"Confirmed", d.Confirmed}, {"Rejected", d.Rejected}, {"Next", d.Next}, {"Unresolved", d.Unresolved}} {
		if len(group.items) == 0 {
			continue
		}
		lines = append(lines, group.name)
		for _, item := range group.items {
			label := fmt.Sprintf("  %s · attempt %d", termsafe.Line(item.Source), item.Attempt)
			if item.Stale {
				label += " · stale"
			}
			if item.Evidence != "" {
				label += " · " + termsafe.Line(item.Evidence)
			}
			for _, text := range []string{label, "  " + termsafe.Line(item.Text)} {
				lines = append(lines, strings.Split(lipgloss.NewStyle().Width(max(1, width-10)).Render(text), "\n")...)
			}
		}
	}
	if len(lines) == 0 {
		return []string{"No observations recorded"}
	}
	return lines
}
