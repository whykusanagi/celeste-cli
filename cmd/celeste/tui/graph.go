package tui

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

type graphNode = codegraph.FileSummary

// The graph has one in-flight read. A cursor move supersedes the read,
// including across close/reopen, even when the old result was already queued.
type graphRead struct{ cancel context.CancelFunc }
type graphLoaded struct {
	request   *graphRead
	kind      string
	files     []graphNode
	symbols   []codegraph.Symbol
	links     []codegraph.CallLink
	lines     []string
	state     codegraph.IndexState
	freshness string
	err       error
}

type GraphModel struct {
	idx                                   *codegraph.Indexer
	pending                               *graphRead
	nodes                                 []graphNode
	matches                               []int
	foldedPaths                           []string
	cursor, symbol, offset, width, height int
	searchQuery, filterKind, viewMode     string
	searching, expanded, tests            bool
	symbols                               []codegraph.Symbol
	links                                 graphLinks
	trail                                 []GraphModel
	lines                                 []string
	state                                 codegraph.IndexState
	freshness                             string
	err                                   error
}

func NewGraphModel(idx *codegraph.Indexer) GraphModel {
	return GraphModel{idx: idx, viewMode: "overview"}
}

func (m *GraphModel) stopRead() {
	if m.pending != nil {
		m.pending.cancel()
		m.pending = nil
	}
}

func (m *GraphModel) load(kind string) tea.Cmd {
	m.stopRead()
	m.err = nil
	if m.idx == nil {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.pending = &graphRead{cancel: cancel}
	req, idx := m.pending, m.idx
	var file graphNode
	if len(m.matches) > 0 {
		file = m.nodes[m.matches[m.cursor]]
	}
	var selected codegraph.Symbol
	if m.symbol < len(m.symbols) {
		selected = m.symbols[m.symbol]
	}
	return func() tea.Msg {
		defer cancel()
		r := graphLoaded{kind: kind, request: req}
		s := idx.Store()
		switch kind {
		case "files":
			r.files, r.err = s.FileSummaries(ctx)
			sort.Slice(r.files, func(i, j int) bool {
				a, b := r.files[i], r.files[j]
				if a.In+a.Out != b.In+b.Out {
					return a.In+a.Out > b.In+b.Out
				}
				return a.File < b.File
			})
		case "symbols":
			r.symbols, r.err = s.GetSymbolsByFileContext(ctx, file.File)
		case "map":
			r.links, r.err = s.Calls(ctx, file.File, 0)
		case "detail":
			r.links, r.err = s.Calls(ctx, file.File, selected.ID)
		case "source":
			r.lines, r.err = idx.SourceLines(file.File, file.Hash)
		}
		if r.err == nil {
			r.state, r.err = idx.State()
			if r.err == nil && kind == "files" && r.state == codegraph.IndexBuilt {
				r.freshness = graphFreshness(ctx, idx)
			}
		}
		return r
	}
}

func (m *GraphModel) filter() tea.Cmd {
	if m.nodes == nil && m.pending != nil {
		return nil
	}
	q := strings.ToLower(m.searchQuery)
	previous := -1
	if m.searching && m.err == nil && m.cursor < len(m.matches) {
		previous = m.matches[m.cursor]
	}
	// The navigation trail may still refer to the previous match list.
	m.matches = make([]int, 0, len(m.nodes))
	if q != "" && len(m.foldedPaths) != len(m.nodes) {
		m.foldedPaths = make([]string, len(m.nodes))
		for i, n := range m.nodes {
			m.foldedPaths[i] = strings.ToLower(n.File)
		}
	}
	for i, n := range m.nodes {
		if (m.filterKind == "" || n.Kinds[m.filterKind] > 0) && (q == "" || strings.Contains(m.foldedPaths[i], q)) {
			m.matches = append(m.matches, i)
		}
	}
	m.expanded = false
	m.cursor = 0
	// Refining a query often leaves the same file selected. Keep its
	// symbols or the pending read instead of hitting SQLite per keystroke.
	if len(m.matches) > 0 && m.matches[0] == previous {
		return nil
	}
	return m.selectFile(0)
}

func (m *GraphModel) selectFile(pos int) tea.Cmd {
	m.stopRead()
	m.symbols = nil
	m.links = graphLinks{}
	m.tests = false
	m.symbol = 0
	m.offset = 0
	if len(m.matches) == 0 {
		return nil
	}
	m.cursor = max(0, min(pos, len(m.matches)-1))
	if m.viewMode == "map" {
		return m.load("map")
	}
	return m.load("symbols")
}

func (m *GraphModel) apply(r graphLoaded) tea.Cmd {
	if r.request != m.pending || m.pending == nil {
		return nil
	}
	m.pending = nil
	m.err = r.err
	m.state = r.state
	if r.err != nil {
		return nil
	}
	switch r.kind {
	case "files":
		m.foldedPaths = nil
		m.freshness = r.freshness
		m.nodes = r.files
		return m.filter()
	case "symbols":
		for _, s := range r.symbols {
			if m.filterKind == "" || string(s.Kind) == m.filterKind {
				m.symbols = append(m.symbols, s)
			}
		}
		if m.filterKind == "" {
			for i, s := range m.symbols {
				if s.Kind == codegraph.SymbolFunction || s.Kind == codegraph.SymbolMethod {
					m.symbol = i
					break
				}
			}
		}
	case "detail", "map":
		m.setLinks(r.links)
	case "source":
		m.lines = r.lines
		m.offset = max(0, min(m.offset, len(m.lines)-m.pageSize()))
	}
	return nil
}

func (m GraphModel) closeKey(k tea.KeyMsg) bool {
	if m.searching || k.Paste {
		return false
	}
	return k.String() == "q" || k.String() == "Q" || (k.Type == tea.KeyEsc && m.viewMode == "overview" && !m.expanded && m.searchQuery == "" && m.filterKind == "")
}

func (m GraphModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch k := msg.(type) {
	case graphLoaded:
		cmd = m.apply(k)
	case tea.WindowSizeMsg:
		m.width, m.height = k.Width, k.Height
		switch m.viewMode {
		case "source":
			m.offset = max(0, min(m.offset, len(m.lines)-m.pageSize()))
		case "map", "detail":
			m.offset = max(0, min(m.offset, m.linkRows()-m.pageSize()))
		}
	case tea.KeyMsg:
		if m.searching {
			switch k.Type {
			case tea.KeyEnter, tea.KeyEsc:
				m.searching = false
				return m, nil
			case tea.KeyBackspace:
				_, n := utf8.DecodeLastRuneInString(m.searchQuery)
				m.searchQuery = m.searchQuery[:len(m.searchQuery)-n]
			default:
				for _, r := range insertedRunes(k) {
					if len(m.searchQuery) >= 512 {
						break
					}
					if r >= ' ' && r != '\x7f' {
						m.searchQuery += string(r)
					}
				}
			}
			if m.nodes != nil {
				cmd = m.filter()
			}
			return m, cmd
		}
		key := k.String()
		switch key {
		case "esc":
			if len(m.trail) > 0 && m.viewMode != "source" {
				m.back()
				return m, nil
			}
			switch m.viewMode {
			case "source":
				m.stopRead()
				m.lines = nil
				m.err = nil
				m.viewMode = "detail"
				m.offset = 0
			case "map":
				m.viewMode = "overview"
				cmd = m.selectFile(m.cursor)
			case "detail":
				m.stopRead()
				m.viewMode = "overview"
				m.links = graphLinks{}
				m.err = nil
				m.offset = 0
				m.tests = false
			default:
				if m.expanded {
					m.expanded = false
				} else if m.searchQuery != "" || m.filterKind != "" {
					m.searchQuery = ""
					m.filterKind = ""
					cmd = m.filter()
				}
			}
		case "r":
			m.trail = nil
			m.viewMode = "overview"
			m.nodes = nil
			m.foldedPaths = nil
			m.cursor, m.offset, m.symbol = 0, 0, 0
			m.matches = nil
			m.symbols = nil
			m.lines = nil
			m.links = graphLinks{}
			m.expanded = false
			cmd = m.load("files")
		case "up", "k", "down", "j", "pgup", "pgdown":
			delta := 1
			page := key == "pgup" || key == "pgdown"
			if page {
				delta = m.pageSize()
			}
			if key == "up" || key == "k" || key == "pgup" {
				delta = -delta
			}
			switch {
			case m.viewMode == "source":
				m.offset = max(0, min(m.offset+delta, len(m.lines)-m.pageSize()))
			case m.viewMode == "detail" || m.viewMode == "map" && page:
				m.links.focus = 0
				m.offset = max(0, min(m.offset+delta, m.linkRows()-m.pageSize()))
			case m.expanded && m.viewMode == "overview":
				m.symbol = max(0, min(m.symbol+delta, len(m.symbols)-1))
			case len(m.matches) > 0:
				cmd = m.selectFile(m.cursor + delta)
			}
		case "t":
			if m.viewMode == "map" || m.viewMode == "detail" {
				m.tests = !m.tests
				m.setLinks(m.links.all)
				m.offset = 0
			}
		case "s":
			if m.viewMode == "detail" && m.pending == nil && m.symbol < len(m.symbols) {
				m.viewMode = "source"
				m.offset = max(0, m.symbols[m.symbol].Line-1)
				cmd = m.load("source")
			}
		case "m":
			if m.viewMode == "overview" && len(m.matches) > 0 {
				m.viewMode = "map"
				m.expanded = false
				cmd = m.selectFile(m.cursor)
			}
		case "enter", " ", "d", "D":
			if m.viewMode == "map" || m.viewMode == "detail" {
				cmd = m.followLink()
				return m, cmd
			}
			if m.viewMode == "overview" && m.symbol < len(m.symbols) {
				if !m.expanded && key != "d" && key != "D" {
					m.expanded = true
				} else {
					m.viewMode = "detail"
					m.offset = 0
					cmd = m.load("detail")
				}
			}
		case "/":
			if m.viewMode == "overview" {
				m.searching = true
				m.expanded = false
			}
		case "tab", "shift+tab":
			if m.viewMode == "map" || m.viewMode == "detail" {
				m.nextLink(key == "shift+tab")
				return m, nil
			}
			if m.viewMode == "overview" && m.nodes != nil {
				kinds := []string{"", "function", "method", "struct", "interface", "class", "type", "const", "var", "import", "interface_method"}
				for i, k := range kinds {
					if k == m.filterKind {
						delta := 1
						if key == "shift+tab" {
							delta = -1
						}
						m.filterKind = kinds[(i+delta+len(kinds))%len(kinds)]
						break
					}
				}
				cmd = m.filter()
			}
		}
	}
	return m, cmd
}

func (m GraphModel) heading() (string, []string) {
	title, hints := "CODE GRAPH", []string{"[↑/↓] Navigate", "[Enter] Expand", "[D] Detail", "[/] Search", "[Tab] Filter", "[M] Map", "[R] Refresh", "[Q/Esc] Back"}
	switch m.viewMode {
	case "detail":
		title = "CALL GRAPH"
		hints = []string{"[↑/↓] Scroll", "[T] Test callers", "[S] Source", "[Tab] Link", "[Enter] Open", "[Esc] Back", "[Q] Chat"}
	case "map":
		title = "FILE MAP"
		hints = []string{"[↑/↓] File", "[T] Tests", "[PgUp/PgDn] Page", "[Tab] Link", "[Enter] Open", "[Esc] Back", "[Q] Chat"}
	case "source":
		title = "SOURCE"
		hints = []string{"[↑/↓] Scroll", "[PgUp/PgDn] Page", "[Esc] Calls", "[Q] Chat"}
	default:
		if m.searching {
			hints = []string{"[Enter/Esc] End search"}
		} else if m.expanded {
			hints = []string{"[↑/↓] Symbol", "[Enter] Calls", "[Esc] Files", "[Q] Chat"}
		}
	}
	return title, hints
}

func (m GraphModel) View() string {
	w, h := max(1, m.width), max(1, m.height)
	title, hints := m.heading()
	right := graphCount(len(m.nodes), "file")
	if m.state != codegraph.IndexBuilt && m.idx != nil {
		right = indexStateLabel(m.state)
	}
	if m.pending != nil {
		right = chrome("Loading…")
	}
	if m.idx != nil && w >= 64 {
		// Reserve status and file counts before including the workspace.
		workspace := termsafe.Line(m.idx.WorkspaceName())
		space := w - lipgloss.Width(title) - lipgloss.Width(right) - 26
		if space >= 8 {
			right = elideLeft(workspace, space) + chrome("   ·   ") + right
		}
	}
	footer := strings.Split(m.footer(hints), "\n")
	footer = footer[:min(len(footer), max(0, h-4))]
	n := max(0, h-3-len(footer))
	warn := m.freshness != "" && m.state == codegraph.IndexBuilt && n > 1
	if warn {
		n--
	}
	var body []string
	switch {
	case m.err != nil:
		body = []string{" " + termsafe.Line(m.err.Error()), " R to refresh"}
	case m.viewMode == "map":
		body = m.fileMap(w, n)
	case m.viewMode == "detail":
		body = m.calls(w, n)
	case m.viewMode == "source":
		body = m.source(w, n)
	default:
		body = m.overview(w, n)
	}
	lines := strings.Split(panelHeading(title, right, w), "\n")
	if warn {
		lines = append(lines, graphHotStyle.Render(fitWidth(" "+m.freshness, w)))
	}
	for _, l := range body[:min(n, len(body))] {
		lines = append(lines, fitWidth(l, w))
	}
	for len(lines) < h-len(footer)-1 {
		lines = append(lines, "")
	}
	lines = append(lines, panelRule(w))
	for _, f := range footer {
		lines = append(lines, fitWidth(f, w))
	}
	return strings.Join(lines[:min(h, len(lines))], "\n")
}

func graphPair(a, b string, w int) string {
	if lipgloss.Width(b)+4 >= w {
		return padRight(a, w)
	}
	return padRight(a, w-lipgloss.Width(b)) + b
}

func (m GraphModel) overview(w, n int) []string {
	filter := termsafe.Line(m.searchQuery)
	if m.searching {
		filter += "_"
	}
	if filter != "" {
		filter = "/" + filter + "  "
	}
	if m.filterKind != "" {
		filter += m.filterKind + "  "
	}
	var rows []string
	if filter != "" || len(m.matches) == 0 {
		count := graphCount(len(m.matches), "match")
		rows = append(rows, "  "+graphFilterStyle.Render(elideLeft(filter, w-2-len(count)))+graphNodeStyle.Render(count))
	}
	if len(m.matches) == 0 {
		if m.pending == nil {
			rows = append(rows, " No matching files. Clear filters or run /index update.")
		}
		return rows
	}
	bars := 0
	if w >= 82 {
		bars = 18
	}
	col := max(1, w-24-bars)
	if w < 36 {
		col = max(1, w-3)
	}
	if n-len(rows) >= 2 {
		header := "   " + padRight("File", col)
		if w >= 36 {
			header += fmt.Sprintf("%7s%7s%7s", "Syms", "In", "Out")
		}
		if bars > 0 {
			header += "  In + out"
		}
		rows = append(rows, panelMuted.Render(header))
	}
	// Reserve one file row plus a separator and selected file label.
	// Give spare file rows to symbols on short lists.
	room := max(0, n-len(rows)-2)
	preview := min(6, room/2)
	if m.expanded {
		preview = max(0, room-1)
	}
	count := min(len(m.matches), max(1, room-preview))
	preview = max(0, room-count)
	start := max(0, min(m.cursor-count/2, len(m.matches)-count))
	top := m.nodes[m.matches[0]]
	for j, index := range m.matches[start : start+count] {
		f := m.nodes[index]
		num := f.Count
		if m.filterKind != "" {
			num = f.Kinds[m.filterKind]
		}
		path := padRight(elideLeft(termsafe.Line(f.File), col), col)
		values := ""
		if w >= 36 {
			values = fmt.Sprintf("%7d%7d%7d", num, f.In, f.Out)
		}
		bar := ""
		if bars > 0 {
			size := 0
			if degree := f.In + f.Out; degree > 0 {
				size = max(1, (bars-2)*degree/max(1, top.In+top.Out))
			}
			bar = "  " + strings.Repeat(chrome("█"), size)
		}
		if j+start == m.cursor {
			rows = append(rows, panelFocus(path+values+bar, w))
			continue
		}
		style := graphNodeStyle
		if f.In+f.Out > 20 {
			style = graphHotStyle
		}
		rows = append(rows, style.Render("   "+path)+panelKey.Render(values)+graphSymbolStyle.Render(bar))
	}
	if preview == 0 || len(m.symbols) == 0 {
		return rows
	}
	f := m.nodes[m.matches[m.cursor]]
	total := graphCount(len(m.symbols), "symbol") + "  "
	name := elideLeft(termsafe.Line(f.File), w-len(total)-4)
	rows = append(rows, "", graphPair(graphHotStyle.Render("  "+name), panelMuted.Render(total), w))
	first := max(0, min(m.symbol-preview/2, len(m.symbols)-preview))
	for i, s := range m.symbols[first:min(len(m.symbols), first+preview)] {
		kind := termsafe.Line(string(s.Kind))
		if s.Kind == codegraph.SymbolInterfaceMethod {
			kind = "iface fn"
		}
		prefix, style, number := "    ", graphHotStyle, panelMuted
		if first+i == m.symbol {
			prefix, style, number = panelAccent.Render(chrome("  › ")), panelKey, panelAccent
		}
		if w >= 32 {
			prefix += style.Render(padRight(kind, 10))
		}
		name := panelLabel.Render(termsafe.Line(codegraph.DisplayName(s)))
		rows = append(rows, graphPair(prefix+name, number.Render(fmt.Sprintf(" %d  ", s.Line)), w))
	}
	return rows
}

func (m GraphModel) footer(items []string) string {
	width := max(1, m.width)
	// Keep the most useful overview controls on a single row on small
	// screens. Deeper views still wrap their full navigation hints.
	if width < 64 && m.viewMode == "overview" && !m.searching && !m.expanded {
		return panelKeys("↑↓ move|D detail|/ find|M map|Esc back", width)
	}
	var rows []string
	row := ""
	for _, it := range items {
		if key, action, ok := strings.Cut(it, "]"); ok {
			it = panelKey.Render(chrome(key+"]")) + panelMuted.Render(action)
		}
		switch {
		case row == "":
			row = " " + it
		case lipgloss.Width(row+"  "+it) <= width:
			row += "  " + it
		default:
			rows = append(rows, row)
			row = " " + it
		}
	}
	if row != "" {
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

func graphCount(n int, noun string) string {
	if n != 1 {
		if noun == "match" {
			noun += "es"
		} else {
			noun += "s"
		}
	}
	return fmt.Sprintf("%d %s", n, noun)
}

// Navigation also has a pointer and labels for monochrome terminals.
var (
	graphHeaderStyle = lipgloss.NewStyle().Bold(true).Foreground(ColorAccentLight).Background(ColorSurface)
	graphBarStyle    = lipgloss.NewStyle().Foreground(ColorBorder)
	graphNodeStyle   = lipgloss.NewStyle().Foreground(ColorTextSecondary)
	graphValueStyle  = lipgloss.NewStyle().Foreground(ColorText)
	graphCursorStyle = lipgloss.NewStyle().Foreground(ColorAccentLight).Bold(true).Background(ColorSelectionFill)
	graphHotStyle    = lipgloss.NewStyle().Foreground(ColorPurpleNeon).Bold(true)
	graphSymbolStyle = lipgloss.NewStyle().Foreground(ColorPurple)
	graphFilterStyle = lipgloss.NewStyle().Foreground(ColorGraphHighlight)
	graphLinkStyle   = lipgloss.NewStyle().Foreground(ColorGraphHighlight).Background(ColorSurfaceElevated).Bold(true)
	graphCoreStyle   = lipgloss.NewStyle().Foreground(ColorGraphCore)
	graphKeyStyle    = lipgloss.NewStyle().Foreground(ColorAccentLight)
)
