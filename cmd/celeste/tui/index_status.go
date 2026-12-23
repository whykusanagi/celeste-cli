package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

func indexStateLabel(s codegraph.IndexState) string {
	switch s {
	case codegraph.IndexBuilt:
		return "Built"
	case codegraph.IndexUpdating:
		return "Updating · partial results"
	case codegraph.IndexBuilding:
		return "Building"
	case codegraph.IndexInterrupted, codegraph.IndexUpdateUnfinished:
		return "Interrupted · /index update to resume"
	default:
		return "No index · /index update to build"
	}
}

// RenderIndexStatus keeps the chat summary independent of the number of
// packages. The interactive CLI has extra room for symbol counts.
func RenderIndexStatus(idx *codegraph.Indexer, width int, cli bool) string {
	width = max(4, min(width, 160))
	state, err := idx.State()
	if err != nil {
		return "Cannot read index: " + termsafe.Line(err.Error())
	}
	stats, err := idx.Stats()
	if err != nil {
		return "Cannot read counts: " + termsafe.Line(err.Error())
	}
	res, err := idx.Store().FileResolutions()
	if err != nil {
		return "Cannot read analysis coverage: " + termsafe.Line(err.Error())
	}
	typed := 0
	for _, r := range res {
		if r == codegraph.GoResolutionTyped {
			typed++
		}
	}
	label := graphHotStyle.Render(indexStateLabel(state))
	if state == codegraph.IndexBuilt {
		label = SkillCompletedStyle.Render(indexStateLabel(state))
	}
	name := termsafe.Line(idx.ProjectName())
	if workspace := termsafe.Line(idx.WorkspaceName()); workspace != name {
		name = workspace + " · " + name
	}
	lines := []string{graphBarStyle.Render(strings.Repeat("▀", width-2)),
		constTitleStyle.Render("░▒ CODE GRAPH · PROJECT INDEX ▓▒  ") + label + "  " + graphNodeStyle.Render(name),
		graphValueStyle.Render(fmt.Sprintf("%d files    %d symbols    %d edges", stats.TotalFiles, stats.TotalSymbols, stats.TotalEdges))}
	if len(res) > 0 {
		size := min(60, width-2)
		cells := (typed*size + len(res)/2) / len(res)
		// Keep small, nonzero groups visible at terminal resolution.
		if typed > 0 && typed < len(res) {
			cells = max(1, min(size-1, cells))
		}
		lines = append(lines, graphHotStyle.Render("Go resolution   ")+ModelStyle.Render(fmt.Sprintf("%d typed", typed))+graphNodeStyle.Render("  ·  ")+graphHotStyle.Render(fmt.Sprintf("%d approximate", len(res)-typed)), graphFilterStyle.Render(strings.Repeat("━", cells))+graphHotStyle.Render(strings.Repeat("━", size-cells)))
	}
	if cli {
		var kinds []string
		for k, n := range stats.SymbolsByKind {
			kinds = append(kinds, fmt.Sprintf("%-17s%5d", strings.ReplaceAll(termsafe.Line(string(k)), "_", " "), n))
		}
		sort.Strings(kinds)
		cols := max(1, width/25)
		for i := 0; i < len(kinds); i += cols {
			lines = append(lines, graphValueStyle.Render(strings.Join(kinds[i:min(len(kinds), i+cols)], "   ")))
		}
		lines = append(lines, ModelStyle.Render("celeste index")+graphNodeStyle.Render(" refresh    ")+constTitleStyle.Render("/graph")+graphNodeStyle.Render(" explore in chat"))
	} else {
		lines = append(lines, constTitleStyle.Render("/graph")+graphNodeStyle.Render(" explore    ")+constTitleStyle.Render("/index update")+graphNodeStyle.Render(" refresh    ")+constTitleStyle.Render("/index tree")+graphNodeStyle.Render(" packages"))
	}
	lines = append(lines, graphBarStyle.Render(strings.Repeat("▄", width-2)))
	for i := range lines {
		lines[i] = fitWidth(lines[i], width-1)
	}
	return strings.Join(lines, "\n")
}

type indexJob struct {
	start time.Time
	phase atomic.Value
}
type indexPulse struct{ job *indexJob }
type indexDone struct {
	job           *indexJob
	text, summary string
}

func (j *indexJob) status() string {
	return fmt.Sprintf("%s · %.1fs · Esc cancel", j.phase.Load(), time.Since(j.start).Seconds())
}
func (j *indexJob) tick() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return indexPulse{j} })
}
func (m AppModel) startIndex(op string) (AppModel, tea.Cmd) {
	m.offerIndex = false
	m.stopIndexScan()
	idx := m.codeGraphIndexer
	job := &indexJob{start: time.Now()}
	job.phase.Store("Waiting for index writer")
	ctx, cancel := context.WithCancel(context.Background())
	ctx = codegraph.WithProgress(ctx, func(phase string) { job.phase.Store(phase) })
	m.indexJob = job
	m.cancelFunc = cancel
	m.status = m.status.SetText(job.status())
	return m, tea.Batch(job.tick(), func() tea.Msg {
		defer cancel()
		var err error
		done := "updated"
		if op == "rebuild" {
			done = "rebuilt"
			err = idx.BuildWithContext(ctx)
		} else {
			err = idx.UpdateWithContext(ctx)
		}
		var text string
		switch result := indexRunResult(op, done, err, idx).(type) {
		case AgentProgressMsg:
			text = result.Text
		case StreamErrorMsg:
			text = result.Err.Error()
		}
		return indexDone{job, text, idx.ProjectSummary()}
	})
}

// Compare source hashes off the Bubble Tea thread. A stale snapshot remains
// browseable, but neither /index nor /graph implicitly updates the store.
func graphFreshness(ctx context.Context, idx *codegraph.Indexer) string {
	if idx.IndexDeferral() != "" {
		return "Index deferred · /index update"
	}
	f, err := idx.CheckFreshness(ctx)
	if err != nil {
		return "Index freshness unknown · /index update"
	}
	if f.Stale() {
		return "Stale · /index update · " + strings.TrimPrefix(f.String(), "stale ")
	}
	return ""
}

type indexScan struct{ cancel context.CancelFunc }
type indexScanDone struct {
	scan    *indexScan
	warning string
}

func (m *AppModel) stopIndexScan() {
	if m.indexScan != nil {
		m.indexScan.cancel()
		m.indexScan = nil
	}
}
func (m AppModel) scanIndex() (AppModel, tea.Cmd) {
	m.stopIndexScan()
	idx := m.codeGraphIndexer
	if state, err := idx.State(); err != nil || state != codegraph.IndexBuilt {
		return m, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	scan := &indexScan{cancel: cancel}
	m.indexScan = scan
	return m, func() tea.Msg { defer cancel(); return indexScanDone{scan, graphFreshness(ctx, idx)} }
}

// The offer never owns normal typing, Enter, attachments or pasted text.
// Only advertise the shortcut when the idle composer can accept it.
func (m AppModel) showIndexOffer() bool {
	return m.offerIndex && m.canShowPanel() && !m.shellBusy() && !m.mediaInFlight &&
		m.codeGraphIndexer != nil && m.codeGraphIndexer.IndexDeferral() != "" &&
		!m.splitPanelMode && !m.feedFocus && !m.input.capture && !m.input.HasSuggestions() &&
		m.input.Value() == "" && m.imageRead == nil && len(m.images) == 0
}

func (m AppModel) indexOfferView() string {
	reason := graphHotStyle.Render(string(m.codeGraphIndexer.IndexDeferral()))
	title := constTitleStyle.Render("Index this project?")
	keys := panelKeys("Ctrl+G index now|Esc later", m.width)
	later := ModelStyle.Render("/index update") + graphNodeStyle.Render(" to start later")
	var lines []string
	if m.width >= 62 {
		lines = []string{"  " + title + "   " + reason,
			graphNodeStyle.Render("  Indexing may take time and use significant disk space."),
			keys + "   " + later}
	} else {
		lines = []string{"  " + reason, "  " + title, keys, "  " + later}
	}
	for i, line := range lines {
		lines[i] = fitWidth(line, m.width)
	}
	return strings.Join(lines, "\n")
}
