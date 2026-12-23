package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/commands"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

func (m AppModel) handleAgentsCommand(cmd *commands.Command) (tea.Model, tea.Cmd) {

	// /agents resume <checkpoint-id>
	if len(cmd.Args) >= 2 && strings.ToLower(cmd.Args[0]) == "resume" {
		checkpointID := cmd.Args[1]
		resumer, ok := m.llmClient.(SubagentResumer)
		if !ok {
			m.chat = m.chat.AddSystemMessage("Subagent resume not available.")
			return m, nil
		}
		m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Resuming subagent from checkpoint %s...", termsafe.Line(checkpointID)))
		return m, func() tea.Msg {
			result, err := resumer.ResumeSubagent(context.Background(), checkpointID)
			if err != nil {
				return AgentProgressMsg{Kind: AgentProgressResponse, Text: "Resume failed: " + errorText(err)}
			}
			return AgentProgressMsg{Kind: AgentProgressResponse, Text: fmt.Sprintf("Resumed subagent completed.\n\n%s", result)}
		}
	}

	// /agents kill <id> — cancel a specific in-flight subagent (task 6ffb5a7c)
	if len(cmd.Args) >= 2 && strings.ToLower(cmd.Args[0]) == "kill" {
		id := cmd.Args[1]
		killer, ok := m.llmClient.(SubagentKiller)
		if !ok {
			m.chat = m.chat.AddSystemMessage("Subagent kill not available.")
			return m, nil
		}
		if killer.KillSubagent(id) {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Killed subagent %s.", termsafe.Line(id)))
		} else {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("No in-flight subagent matching %q (already finished or unknown id).", id))
		}
		return m, nil
	}

	if len(cmd.Args) == 2 && cmd.Args[0] == "check" {
		if checker, ok := m.llmClient.(interface {
			ReviewAssembly(context.Context, string) ([]string, error)
		}); ok {
			task := cmd.Args[1]
			owner := &resourceReader{}
			m.reader = owner
			width := max(1, m.width-10)
			return m, func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				lines, err := checker.ReviewAssembly(ctx, task)
				if err != nil {
					lines = []string{"Dependency check blocked. Inspect /agents and refresh the saved run with /run."}
				}
				var rows []string
				for _, line := range lines {
					rows = append(rows, strings.Split(ansi.Hardwrap(termsafe.Line(line), width, true), "\n")...)
				}
				return resourceResult{owner: owner, page: &resourceReader{name: "Review dependencies · " + termsafe.Line(task), lines: rows}}
			}
		}
	}
	lister, ok := m.llmClient.(SubagentLister)
	if !ok {
		m.chat = m.chat.AddSystemMessage("Subagent listing not available.")
		return m, nil
	}
	agents := lister.ListSubagents()
	if len(agents) == 0 {
		m.chat = m.chat.AddSystemMessage("No subagents spawned this session.")
		return m, nil
	}
	var sb strings.Builder
	sb.WriteString("Subagents:\n")
	for _, a := range agents {
		icon := "◇"
		switch a.Status {
		case "running":
			icon = "▶"
		case "completed":
			icon = "✓"
		case "failed":
			icon = "✗"
		case "waiting":
			icon = "◇"
		}
		// Names, IDs and summaries come from the model: escaped
		// before the line is styled.
		line := fmt.Sprintf("  %s 〔%s〕 %s  %d turns  %s",
			icon, termsafe.Line(a.Name), termsafe.Line(a.Status), a.Turns,
			a.Elapsed.Round(time.Millisecond))
		if a.ID != "" {
			line += fmt.Sprintf("  id:%s", termsafe.Line(a.ID))
		}
		if a.TaskID != "" {
			line += fmt.Sprintf("  (task: %s)", termsafe.Line(a.TaskID))
		}
		if a.Type != "" {
			line += "  [" + termsafe.Line(a.Type) + "]"
		}
		sb.WriteString(line + "\n")
		sb.WriteString(dependencyRows(a, agents))
		if a.Summary != "" {
			sb.WriteString("      " + termsafe.Line(agentSummaryLine(a.Summary)) + "\n")
		}
	}
	sb.WriteString("\nCancel one with: /agents kill <id|name>  (e.g. the 〔name〕 shown above)\n")
	m.chat = m.chat.AddSystemMessage(sb.String())
	return m, nil

}

func dependencyRows(a SubagentInfo, agents []SubagentInfo) string {
	var sb strings.Builder
	if a.ManagedRun != "" {
		label := "owner " + termsafe.Line(a.Owner)
		if a.ReturnTo != "" {
			label += " · returned from " + termsafe.Line(a.ReturnTo)
		}
		fmt.Fprintf(&sb, "    %s · /agents check %s\n", label, termsafe.Line(a.TaskID))
	}
	for _, branch := range []struct {
		label string
		ids   []string
	}{{"required", a.Required}, {"optional", a.Optional}} {
		for _, id := range branch.ids {
			state := "missing"
			for _, dep := range agents {
				if dep.TaskID == id {
					state = dep.Status
					if a.ManagedRun != dep.ManagedRun {
						state = "different run"
					}
					break
				}
			}
			fmt.Fprintf(&sb, "    ↳ %s  %s  ·  %s\n", branch.label, termsafe.Line(id), termsafe.Line(state))
		}
	}
	return sb.String()
}
