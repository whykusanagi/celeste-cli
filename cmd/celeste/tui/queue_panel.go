package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

type steerEditor interface {
	PendingSteers() ([]string, uint64)
	RemoveSteer(int, uint64) bool
}
type queuedEntry struct {
	kind  string
	index int
	text  string
}
type queuePanel struct {
	entries       []queuedEntry
	revision, run uint64
	pos           int
	note          string
}

func (m AppModel) queueSnapshot() *queuePanel {
	p := &queuePanel{run: m.turnRun}
	add := func(kind string, items []string) {
		for i, s := range items {
			p.entries = append(p.entries, queuedEntry{kind, i, s})
		}
	}
	if editor, ok := m.turn.(steerEditor); ok {
		items, rev := editor.PendingSteers()
		p.revision = rev
		add("steer", items)
	}
	add("next", m.steerQueue)
	add("follow-up", m.followUpQueue)
	return p
}
func (m AppModel) queueKey(k tea.KeyMsg) AppModel {
	if k.Paste {
		return m
	}
	p := m.pending
	switch keyName(k) {
	case "esc", "f9", "ctrl+c":
		m.pending = nil
	case "up":
		p.pos = max(0, p.pos-1)
	case "down":
		p.pos = max(0, min(len(p.entries)-1, p.pos+1))
	case "r":
		m.pending = m.queueSnapshot()
	case "delete", "backspace":
		if p.pos >= len(p.entries) {
			return m
		}
		entry := p.entries[p.pos]
		current := m.queueSnapshot()
		if current.run != p.run || current.revision != p.revision || !slices.Equal(current.entries, p.entries) {
			current.note = "Queue changed · review again"
			m.pending = current
			return m
		}
		switch entry.kind {
		case "steer":
			editor, ok := m.turn.(steerEditor)
			if !ok || !editor.RemoveSteer(entry.index, p.revision) {
				m.pending = m.queueSnapshot()
				m.pending.note = "Already joining · refreshed"
				return m
			}
			m.loopSteers = max(0, m.loopSteers-1)
		case "next":
			m.steerQueue = slices.Delete(m.steerQueue, entry.index, entry.index+1)
		case "follow-up":
			m.followUpQueue = slices.Delete(m.followUpQueue, entry.index, entry.index+1)
		}
		m.pending = m.queueSnapshot()
		m.pending.pos = max(0, min(p.pos, len(m.pending.entries)-1))
		m.pending.note = "Removed " + entry.kind
		m.status = m.status.SetText(fmt.Sprintf("%d queued", len(m.pending.entries)))
	}
	return m
}
func (m AppModel) queueView() string {
	p := m.pending
	var rows []string
	for i, e := range p.entries {
		line := fmt.Sprintf("%d  %-9s  %s", i+1, e.kind, termsafe.Line(strings.ReplaceAll(config.RedactSecretCommand(e.text), "\n", " ↵ ")))
		if i == p.pos {
			line = graphHotStyle.Render("› " + line)
		} else {
			line = "  " + line
		}
		rows = append(rows, line)
	}
	if len(rows) == 0 {
		rows = []string{"  No pending entries"}
	}
	title := " Queue snapshot · active work continues"
	if p.note != "" {
		title = " Queue · " + p.note
	}
	if m.endpointQueuePaused {
		return m.panelRows(" Queue paused · switch endpoint to resume", rows, p.pos, "↑↓ select|Del remove|Esc back")
	}
	return m.panelRows(title, rows, p.pos, "↑↓ select|Del remove|r refresh|Esc resume")
}
