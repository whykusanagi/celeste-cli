package tui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

// RenderCodeGraphConstellation produces a structured dependency tree visualization
// of the code graph using the corrupted theme palette. width is the width of
// the text it is shown in (the chat's ChatModel.TextWidth): the banner rules
// fit inside it (N8).
func RenderCodeGraphConstellation(indexer *codegraph.Indexer, width int) string {
	if width < 4 {
		width = 4 // the rules are width-2 wide; never wider than the chat
	}

	stats, err := indexer.Stats()
	if err != nil {
		return ""
	}

	// Try package-level graph first, fall back to file-level
	packages, pkgEdges, _ := indexer.PackageGraph()

	type nodeInfo struct {
		Name string
		Size int
	}
	type edgeInfo struct {
		Source string
		Target string
	}

	var nodes []nodeInfo
	var graphEdges []edgeInfo

	if len(packages) > 0 && len(pkgEdges) > 0 {
		for _, p := range packages {
			nodes = append(nodes, nodeInfo{Name: p.Name, Size: p.SymbolCount})
		}
		for _, e := range pkgEdges {
			graphEdges = append(graphEdges, edgeInfo{Source: e.Source, Target: e.Target})
		}
	} else {
		fileEdges, _ := indexer.Store().GetFileGraph()
		if len(fileEdges) == 0 {
			return renderTextStats(stats, indexer, width)
		}

		fileWeight := make(map[string]int)
		for _, e := range fileEdges {
			fileWeight[e.Source] += e.Count
			fileWeight[e.Target] += e.Count
			graphEdges = append(graphEdges, edgeInfo{Source: e.Source, Target: e.Target})
		}

		type fw struct {
			file   string
			weight int
		}
		var sorted []fw
		for f, w := range fileWeight {
			sorted = append(sorted, fw{f, w})
		}
		sort.Slice(sorted, func(i, j int) bool {
			if sorted[i].weight == sorted[j].weight {
				return sorted[i].file < sorted[j].file
			}
			return sorted[i].weight > sorted[j].weight
		})

		for _, s := range sorted {
			nodes = append(nodes, nodeInfo{Name: s.file, Size: s.weight})
		}
	}

	if len(nodes) == 0 {
		return renderTextStats(stats, indexer, width)
	}

	nodes = nodes[:min(16, len(nodes))]

	// Resolve edges only between the displayed nodes.
	nameToIdx := make(map[string]int, len(nodes))
	for i, n := range nodes {
		nameToIdx[n.Name] = i
	}

	connections := make(map[int][]int)
	visibleCount := 0
	for _, e := range graphEdges {
		si, sourceShown := nameToIdx[e.Source]
		ti, targetShown := nameToIdx[e.Target]
		if !sourceShown || !targetShown {
			continue
		}
		connections[si] = append(connections[si], ti)
		visibleCount++
	}

	// Render as dependency tree with size bars
	var sb strings.Builder

	rule := constBarStyle.Render("  " + strings.Repeat(chrome("─"), width-4))
	sb.WriteString(rule)
	sb.WriteString("\n")

	title := "  CODE GRAPH"
	counts := graphCount(len(nodes), "node") + chrome(" · ") + graphCount(visibleCount, "connection")
	if len(title)+2+lipgloss.Width(counts) > width {
		title += "\n"
	}
	sb.WriteString(constTitleStyle.Render(title))
	sb.WriteString(constStatsStyle.Render(fitWidth("  "+counts, width)))
	sb.WriteString("\n\n")

	// Find max size for scaling bars
	maxSize := 1
	for _, n := range nodes {
		if n.Size > maxSize {
			maxSize = n.Size
		}
	}

	// Reserve a gutter and the widest value before allocating any bar
	// cells. A field width in fmt is a minimum and counts runes, so it
	// cannot contain a long or double-width path.
	valueWidth := len(fmt.Sprint(maxSize))
	available := max(0, width-2-valueWidth-2)
	bars := min(20, available/2)
	labels := min(available-bars, 40)
	for i, n := range nodes {
		name := elideLeft(termsafe.Line(shortName(n.Name)), labels)
		barLen := min(bars, max(1, n.Size*bars/maxSize))
		sizeBar := strings.Repeat(chrome("█"), barLen)
		sb.WriteString(constNodeStyle.Render("  " + padRight(name, labels) + " "))
		sb.WriteString(constEdgeStyle.Render(padRight(sizeBar, bars)))
		sb.WriteString(constGlitchStyle.Render(fmt.Sprintf(" %*d", valueWidth, n.Size)))
		sb.WriteString("\n")

		// Connections
		conns := connections[i]
		if len(conns) > 0 {
			for ci, targetIdx := range conns {
				connector := "  ├─▸ "
				if ci == len(conns)-1 {
					connector = "  ╰─▸ "
				}
				sb.WriteString(constEdgeStyle.Render(chrome(connector)))
				sb.WriteString(constLabelStyle.Render(elideLeft(termsafe.Line(shortName(nodes[targetIdx].Name)), width-lipgloss.Width(connector))))
				sb.WriteString("\n")
			}
		}
	}

	sb.WriteString("\n")
	sb.WriteString(rule)
	sb.WriteString("\n")

	sb.WriteString(graphTreeTotals(stats, width))
	sb.WriteString("\n\n")

	sb.WriteString(constCTAStyle.Render("  /graph"))
	sb.WriteString(constCTADimStyle.Render(fitWidth(" to explore interactively", width-8)))

	return sb.String()
}

func graphTreeTotals(stats *codegraph.StoreStats, width int) string {
	values := []string{graphCount(stats.TotalFiles, "file"), graphCount(stats.TotalSymbols, "symbol"), graphCount(stats.TotalEdges, "edge")}
	line := "  " + strings.Join(values, chrome(" · "))
	if lipgloss.Width(line) > width {
		line = "  " + strings.Join(values, "\n  ")
	}
	return constStatsStyle.Render(fitWidth(line, width))
}

// shortName extracts a short display name from a file path.
func shortName(path string) string {
	parts := strings.Split(path, "/")
	if len(parts) <= 2 {
		return path
	}
	return strings.Join(parts[len(parts)-2:], "/")
}

// renderTextStats shows a styled text summary when there are no edges.
func renderTextStats(stats *codegraph.StoreStats, indexer *codegraph.Indexer, width int) string {
	var sb strings.Builder

	sb.WriteString(constTitleStyle.Render("  CODE GRAPH"))
	sb.WriteString("\n\n")

	sb.WriteString(graphTreeTotals(stats, width))
	sb.WriteString("\n\n")

	if len(stats.SymbolsByKind) > 0 {
		sb.WriteString(constLabelStyle.Render("  Symbols by kind:"))
		sb.WriteString("\n")
		for _, kind := range slices.Sorted(maps.Keys(stats.SymbolsByKind)) {
			row := fmt.Sprintf("    %s: %d", termsafe.Line(string(kind)), stats.SymbolsByKind[kind])
			sb.WriteString(constStatsStyle.Render(fitWidth(row, width)))
			sb.WriteString("\n")
		}
		sb.WriteString("\n")
	}

	topFiles, _ := indexer.Store().FileSummaries(context.Background())
	sort.SliceStable(topFiles, func(i, j int) bool { return topFiles[i].Count > topFiles[j].Count })
	if len(topFiles) > 0 {
		sb.WriteString(constLabelStyle.Render("  Top files:"))
		sb.WriteString("\n")
		for _, f := range topFiles[:min(len(topFiles), 10)] {
			count := " " + graphCount(f.Count, "symbol")
			col := min(45, max(1, width-4-len(count)))
			sb.WriteString(constStatsStyle.Render("    " + padRight(elideLeft(termsafe.Line(f.File), col), col) + count))
			sb.WriteString("\n")
		}
	}

	sb.WriteString("\n")
	sb.WriteString(constCTAStyle.Render("  /graph"))
	sb.WriteString(constCTADimStyle.Render(fitWidth(" to explore interactively", width-8)))

	return sb.String()
}

// Corrupted-theme styles
var (
	constTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorAccentLight)

	constBarStyle = lipgloss.NewStyle().
			Foreground(ColorBorder)

	constNodeStyle = lipgloss.NewStyle().
			Foreground(ColorAccentLight).
			Bold(true)

	constEdgeStyle = lipgloss.NewStyle().
			Foreground(ColorPurple)

	constLabelStyle = lipgloss.NewStyle().
			Foreground(ColorPurpleNeon)

	constGlitchStyle = lipgloss.NewStyle().
				Foreground(ColorText)

	constStatsStyle = lipgloss.NewStyle().
			Foreground(ColorPurpleNeon)

	constCTAStyle = lipgloss.NewStyle().
			Foreground(ColorAccentLight).
			Bold(true)

	constCTADimStyle = lipgloss.NewStyle().
				Foreground(ColorTextSecondary)
)
