package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/codegraph"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/commands"
)

func (m AppModel) handleIndexCommand(cmd *commands.Command) (tea.Model, tea.Cmd) {

	if m.codeGraphIndexer == nil {
		m.chat = m.chat.AddSystemMessage("No project graph here. Start Celeste in a specific project directory.")
		return m, nil
	}

	subCmd := "status"
	if len(cmd.Args) > 0 {
		subCmd = strings.ToLower(cmd.Args[0])
	}

	if m.codeGraphIndexer.Pending() && subCmd != "update" && subCmd != "rebuild" {
		return m.deferredGraphMessage(), nil
	}
	switch subCmd {
	case "rebuild", "update":
		return m.startIndex(subCmd)
	case "tree":
		m.chat = m.chat.AddPlainSystemMessage(RenderCodeGraphConstellation(m.codeGraphIndexer, m.chat.TextWidth()))
	case "snapshot":
		indexer := m.codeGraphIndexer
		snap, err := indexer.TakeSnapshot()
		if err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Snapshot failed: %v", err))
			return m, nil
		}
		if err := indexer.SaveSnapshot(snap); err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Save failed: %v", err))
			return m, nil
		}
		m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Snapshot saved: %s (%d symbols, %d edges)",
			snap.CommitSHA, snap.SymbolCount, snap.EdgeCount))

	case "diff":
		indexer := m.codeGraphIndexer
		current, err := indexer.TakeSnapshot()
		if err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Snapshot failed: %v", err))
			return m, nil
		}
		previous, err := indexer.LatestSnapshot()
		if err != nil || previous == nil {
			m.chat = m.chat.AddSystemMessage("No previous snapshot to diff against.\nRun `/index snapshot` first, then make changes and rebuild.")
			return m, nil
		}
		diff := codegraph.DiffSnapshots(previous, current)
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Graph diff: %s → %s\n", diff.BeforeSHA, diff.AfterSHA))
		sb.WriteString(fmt.Sprintf("  Symbols: +%d / -%d\n", diff.Summary.SymbolsAdded, diff.Summary.SymbolsRemoved))
		sb.WriteString(fmt.Sprintf("  Edges:   +%d / -%d\n", diff.Summary.EdgesAdded, diff.Summary.EdgesRemoved))
		if len(diff.AddedSymbols) > 0 {
			sb.WriteString(fmt.Sprintf("  Added: %s\n", strings.Join(diff.AddedSymbols[:min(len(diff.AddedSymbols), 10)], ", ")))
		}
		if len(diff.RemovedSymbols) > 0 {
			sb.WriteString(fmt.Sprintf("  Removed: %s\n", strings.Join(diff.RemovedSymbols[:min(len(diff.RemovedSymbols), 10)], ", ")))
		}
		m.chat = m.chat.AddSystemMessage(sb.String())

	case "impact":
		base := "HEAD~1"
		if len(cmd.Args) > 1 {
			base = cmd.Args[1]
		}
		indexer := m.codeGraphIndexer
		result, err := indexer.AnalyzeChanges(base)
		if err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Impact analysis failed: %v", err))
			return m, nil
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("Change Impact (diff: %s)\n\n", base))
		sb.WriteString(fmt.Sprintf("  Files changed:     %d\n", result.Summary.FilesChanged))
		sb.WriteString(fmt.Sprintf("  Symbols changed:   %d\n", result.Summary.SymbolsChanged))
		sb.WriteString(fmt.Sprintf("  Callers affected:  %d\n", result.Summary.CallersAffected))
		sb.WriteString(fmt.Sprintf("  Test gaps:         %d\n", result.Summary.TestGaps))
		sb.WriteString(fmt.Sprintf("  Max risk score:    %.2f\n", result.Summary.MaxRiskScore))
		if len(result.DirectlyChanged) > 0 {
			sb.WriteString("\nChanged symbols:\n")
			for i, sym := range result.DirectlyChanged {
				if i >= 15 {
					sb.WriteString(fmt.Sprintf("  ... +%d more\n", len(result.DirectlyChanged)-15))
					break
				}
				sb.WriteString(fmt.Sprintf("  [%.2f] %-10s %s\n", sym.RiskScore, sym.Kind, sym.Name))
			}
		}
		if len(result.AffectedCallers) > 0 {
			sb.WriteString("\nAffected callers (blast radius):\n")
			for i, sym := range result.AffectedCallers {
				if i >= 10 {
					sb.WriteString(fmt.Sprintf("  ... +%d more\n", len(result.AffectedCallers)-10))
					break
				}
				sb.WriteString(fmt.Sprintf("  [%.2f] %-10s %s\n", sym.RiskScore, sym.Kind, sym.Name))
			}
		}
		if len(result.UncoveredByTests) > 0 {
			sb.WriteString("\nTest gaps:\n")
			for i, name := range result.UncoveredByTests {
				if i >= 10 {
					sb.WriteString(fmt.Sprintf("  ... +%d more\n", len(result.UncoveredByTests)-10))
					break
				}
				sb.WriteString(fmt.Sprintf("  - %s\n", name))
			}
		}
		m.chat = m.chat.AddSystemMessage(sb.String())

	default: // "status" or no args
		m.chat = m.chat.AddPlainSystemMessage(RenderIndexStatus(m.codeGraphIndexer, m.chat.TextWidth(), false))
		if reason := m.codeGraphIndexer.IndexDeferral(); reason != "" {
			m.chat = m.chat.AddPlainSystemMessage(graphHotStyle.Render(string(reason)) + " · Index deferred. Run /index update to start. Esc cancels.")
			return m, nil
		}
		return m.scanIndex()
	}
	return m, nil

}

func (m AppModel) deferredGraphMessage() AppModel {
	m.chat = m.chat.AddSystemMessage("Index deferred · " + string(m.codeGraphIndexer.IndexDeferral()) + ". Run /index update to start.")
	return m
}
