package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

func (m AppModel) handleRunsUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case AgentProgressMsg:
		if msg.AgentRun != 0 && !m.agentRunCurrent(msg.AgentRun) {
			// A cancelled /agent run still winding down: its events belong
			// to no run on screen. Its sender never blocks, so its chain is
			// simply not read further (2.0 F2e).
			return m, nil
		}
		var cmds []tea.Cmd

		switch msg.Kind {
		case AgentProgressTurnStart:
			m.streaming = true
			m.status = m.status.SetStreaming(true)
			// Reset per-turn timing so the TickMsg "typing complete" handler
			// measures only this turn's API latency.
			m.streamStart = time.Now()
			m.lastMsgInTok = 0
			m.lastMsgOutTok = 0
			// Initialise run-level accumulators on the first turn.
			if msg.Turn <= 1 {
				m.agentInputTokens = 0
				m.agentOutputTokens = 0
				m.agentRunStart = time.Now()
			}
			turnLabel := "Agent"
			if msg.MaxTurns > 0 {
				turnLabel = fmt.Sprintf("Agent: turn %d/%d", msg.Turn, msg.MaxTurns)
			}
			if msg.Text != "" {
				turnLabel += " · " + msg.Text
			}
			m.status = m.status.SetText(turnLabel)
			// Visible turn separator in the chat history for full traceability.
			if msg.Turn > 0 {
				sep := fmt.Sprintf("── turn %d/%d ──", msg.Turn, msg.MaxTurns)
				m.chat = m.chat.AddSystemMessage(sep)
			}

		case AgentProgressToolCall:
			entry := fmt.Sprintf("tool  %s", msg.Text)
			// First tool call of each turn carries per-turn stats.
			if msg.InputTokens > 0 || msg.Duration > 0 {
				entry += " " + formatOrchestratorStats(msg.Duration, msg.InputTokens, msg.OutputTokens)
				m.lastMsgInTok = msg.InputTokens
				m.lastMsgOutTok = msg.OutputTokens
				m.agentInputTokens += msg.InputTokens
				m.agentOutputTokens += msg.OutputTokens
			}
			m.status = m.status.SetText(fmt.Sprintf("Agent: calling %s", msg.Text))
			m.chat = m.chat.AddSystemMessage(entry)

		case AgentProgressStepDone:
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("✓ %s", msg.Text))

		case AgentProgressResponse:
			// Capture per-turn stats so the TickMsg "typing complete" path
			// displays timing + tokens in the status bar — same as regular chat.
			if msg.InputTokens > 0 || msg.OutputTokens > 0 {
				m.lastMsgInTok = msg.InputTokens
				m.lastMsgOutTok = msg.OutputTokens
				m.agentInputTokens += msg.InputTokens
				m.agentOutputTokens += msg.OutputTokens
			}
			if msg.Duration > 0 {
				// Back-date streamStart so elapsed == API latency, not wall-clock
				// time since turn start (which includes tool execution time).
				m.streamStart = time.Now().Add(-msg.Duration)
			}
			// Feed the response through the typing animation — same path as regular chat.
			// Agent responses are not streamed (the whole text arrives in one
			// msg.Text), so mark streamDone=true up front: the TickMsg
			// tick-complete branch will commit as soon as typing catches up
			// instead of idling forever waiting for a StreamDoneMsg that the
			// agent path never sends.
			if strings.TrimSpace(msg.Text) != "" {
				m.typingContent = msg.Text
				m.typingPos = 0
				m.streamDone = true
				m.chat = m.chat.AddAssistantMessage("")
				m.status = m.status.SetText("Agent: typing response...")
				cmds = append(cmds, m.tick(typingTickInterval))
			}

		case AgentProgressComplete:
			m = m.endAgentRun()
			m.cancelFunc = nil
			m.streaming = false
			m.status = m.status.SetStreaming(false)
			// Show run-level summary in status bar — total time + total tokens.
			totalElapsed := time.Since(m.agentRunStart)
			summary := formatOrchestratorStats(totalElapsed, m.agentInputTokens, m.agentOutputTokens)
			if summary != "" {
				m.status = m.status.SetText("Agent complete " + summary)
			} else {
				m.status = m.status.SetText("Agent complete")
			}
			m.persistSession()

		case AgentProgressError:
			m = m.endAgentRun()
			m.cancelFunc = nil
			m.streaming = false
			m.status = m.status.SetStreaming(false)
			m.status = m.status.SetText(fmt.Sprintf("Agent error: %s", termsafe.Line(msg.Text)))
			if strings.TrimSpace(msg.Text) != "" {
				m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Agent error: %s", termsafe.Text(msg.Text)))
			}
			m.persistSession()
		}

		// If there are more messages in the channel, schedule reading the next one.
		if next := msg.ReadNext(); next != nil {
			cmds = append(cmds, next)
		}

		return m, tea.Batch(cmds...)

	case OrchestratorEventMsg:
		if msg.Run != m.orchRun {
			// From a run that is no longer current (cancelled): keep
			// draining it so its goroutine can finish, change nothing.
			return m, msg.ReadNext()
		}
		var cmds []tea.Cmd

		if m.splitPanel == nil {
			panelH, _ := m.splitPanelRows(lipgloss.Height(m.header.View()), lipgloss.Height(m.status.View())+lipgloss.Height(m.input.View()), nil)
			m.splitPanel = NewSplitPanel(m.width, panelH)
		}
		m.splitPanelMode = true

		// EventKind constants (mirror orchestrator package without import cycle):
		// 0=Classified 1=Action 2=ToolCall 3=FileDiff 4=ReviewDraft 5=Defense 6=Verdict 7=Complete 8=Error 9=DebateStart
		switch msg.Kind {
		case 0: // EventClassified
			if msg.Lane == "unknown" {
				// No lane keyword matched: show the orchestrator's text
				// for that, not the lane name "unknown".
				m.splitPanel.AddAction(fmt.Sprintf("── %s ──", msg.Text))
				m.status = m.status.SetText("Orchestrator: " + msg.Text)
			} else {
				m.splitPanel.AddAction(fmt.Sprintf("── %s · %s ──", msg.Lane, msg.Text))
				m.status = m.status.SetText(fmt.Sprintf("Orchestrator: [%s] %s", msg.Lane, msg.Text))
			}
			m.streaming = true
			m.status = m.status.SetStreaming(true)
		case 1: // EventAction
			m.orchInputTokens += msg.InputTokens
			m.orchOutputTokens += msg.OutputTokens
			entry := msg.Text
			if msg.Model != "" {
				entry = fmt.Sprintf("[%s] %s", msg.Model, entry)
			}
			if msg.Duration > 0 || msg.InputTokens > 0 {
				entry += " " + formatOrchestratorStats(msg.Duration, msg.InputTokens, msg.OutputTokens)
			}
			m.splitPanel.AddAction(entry)
			if msg.Response != "" {
				m.splitPanel.SetOutput(msg.Response)
			}
			statusText := "Orchestrator: " + msg.Text
			if msg.Model != "" {
				statusText = fmt.Sprintf("Orchestrator: [%s] %s", msg.Model, msg.Text)
			}
			if m.orchInputTokens > 0 {
				statusText += fmt.Sprintf(" · ↑%s ↓%s total", formatOrchestratorTokens(m.orchInputTokens), formatOrchestratorTokens(m.orchOutputTokens))
			}
			m.status = m.status.SetText(statusText)
		case 2: // EventToolCall
			m.splitPanel.AddAction(msg.Text)
			m.splitPanel.AppendOutput(msg.Text + "\n")
			m.status = m.status.SetText(fmt.Sprintf("Orchestrator: %s", msg.Text))
		case 3: // EventFileDiff
			m.splitPanel.AddAction(fmt.Sprintf("wrote %s", msg.FilePath))
			if msg.FilePath != "" {
				m.splitPanel.SetDiff(msg.FilePath, msg.Diff)
			}
		case 4: // EventReviewDraft
			m.orchInputTokens += msg.InputTokens
			m.orchOutputTokens += msg.OutputTokens
			reviewer := "reviewer"
			if msg.Model != "" {
				reviewer = msg.Model
			}
			entry := fmt.Sprintf("[%s] %s", reviewer, fitRow(msg.Text, 60))
			if msg.Duration > 0 || msg.InputTokens > 0 {
				entry += " " + formatOrchestratorStats(msg.Duration, msg.InputTokens, msg.OutputTokens)
			}
			m.splitPanel.AddAction(entry)
			if msg.Response != "" {
				m.splitPanel.SetOutput("=== REVIEW: " + reviewer + " ===\n\n" + msg.Response)
			}
		case 5: // EventDefense
			m.orchInputTokens += msg.InputTokens
			m.orchOutputTokens += msg.OutputTokens
			model := "primary"
			if msg.Model != "" {
				model = msg.Model
			}
			entry := fmt.Sprintf("[%s] %s", model, fitRow(msg.Text, 60))
			if msg.Duration > 0 || msg.InputTokens > 0 {
				entry += " " + formatOrchestratorStats(msg.Duration, msg.InputTokens, msg.OutputTokens)
			}
			m.splitPanel.AddAction(entry)
			if msg.Response != "" {
				m.splitPanel.SetOutput("=== DEFENSE: " + model + " ===\n\n" + msg.Response)
			}
		case 6: // EventVerdict
			icon := "✓"
			if msg.Text == "contested" || msg.Text == "needs_work" {
				icon = "✗"
			}
			m.splitPanel.AddAction(fmt.Sprintf("%s verdict: %s (%.2f)", icon, msg.Text, msg.Score))
			m.splitPanel.SetVerdict(fmt.Sprintf("%s %s\nscore: %.2f", icon, msg.Text, msg.Score))
		case 9: // EventDebateStart
			label := fmt.Sprintf("── debate %s", msg.Text)
			reviewer := msg.Model
			if reviewer == "" {
				reviewer = "reviewer"
			}
			if msg.Model != "" {
				label = fmt.Sprintf("── debate %s · [%s] reviewing ──", msg.Text, msg.Model)
			}
			m.splitPanel.AddAction(label)
			m.splitPanel.SetOutput("=== REVIEWING: " + reviewer + " ===\n\n")
		case 7: // EventComplete
			m = m.closeModalsOf(RunOwner{Kind: OwnerOrch, Run: msg.Run})
			m.orchRun = 0
			m.cancelFunc = nil
			m.streaming = false
			// Keep splitPanelMode = true so results stay visible; user closes by sending next message
			m.status = m.status.SetStreaming(false)
			m.status = m.status.SetText("Orchestrator: complete — send a message to return to chat")
			if msg.Text != "" && m.splitPanel != nil {
				// Show primary response in right panel (lane label as header)
				label := "agent output"
				if msg.Lane != "" {
					label = msg.Lane + " output"
				}
				m.splitPanel.SetDiff(label, msg.Text)
			}
			m.persistSession()
		case 8: // EventError
			m = m.closeModalsOf(RunOwner{Kind: OwnerOrch, Run: msg.Run})
			m.orchRun = 0
			m.cancelFunc = nil
			m.streaming = false
			m.splitPanelMode = false
			m.status = m.status.SetStreaming(false)
			text := cleanErrorText(msg.Text)
			m.status = m.status.SetText("Orchestrator error: " + text)
			m.chat = m.chat.AddSystemMessage("Error: " + text)
			m.persistSession()
		}

		if next := msg.ReadNext(); next != nil {
			cmds = append(cmds, next)
		}
		return m, tea.Batch(cmds...)

	case AgentCommandResultMsg:
		if msg.AgentRun != 0 && !m.agentRunCurrent(msg.AgentRun) {
			return m, nil // an interrupted or older /agent run's result (2.0 F2e)
		}
		m = m.endAgentRun()
		m.streaming = false
		m.status = m.status.SetStreaming(false)

		if strings.TrimSpace(msg.Output) != "" {
			m.chat = m.chat.AddSystemMessage(termsafe.Text(msg.Output)) // the run's output: escaped before styling
		}

		if msg.Err != nil {
			m.status = m.status.SetText("Agent error: " + errorText(msg.Err))
			if strings.TrimSpace(msg.Output) == "" {
				m.chat = m.chat.AddSystemMessage("Agent error: " + errorText(msg.Err))
			}
		} else if m.agentInfoOnly {
			m.status = m.status.SetText("Ready") // nothing ran (N5)
		} else {
			m.status = m.status.SetText("Agent run complete")
		}
		m.agentInfoOnly = false

		m.persistSession()

	}
	return m.finishUpdate(cmds)
}
