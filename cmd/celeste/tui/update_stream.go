package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

func (m AppModel) handleStreamUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case StreamChunkMsg:
		var more []tea.Cmd
		m, more = m.onStreamChunk(msg)
		cmds = append(cmds, more...)

	case StreamStartMsg:
		if msg.AgentRun != 0 && !m.agentRunCurrent(msg.AgentRun) {
			// A cancelled /agent run's late start: stop it, and leave the
			// current run's cancel alone (2.0 F2e).
			if msg.Cancel != nil {
				msg.Cancel()
			}
			return m, nil
		}
		if msg.Run != 0 && msg.Run != m.orchRun {
			// An /orch run cancelled (Esc, Ctrl+C) before its cancel
			// arrived: stop it, and leave the current turn's cancel alone.
			if msg.Cancel != nil {
				msg.Cancel()
			}
			return m, nil
		}
		// Store the cancel function so Ctrl+C can cancel the active request
		m.cancelFunc = msg.Cancel
		return m, nil

	case StreamDoneMsg:
		var more []tea.Cmd
		m, more = m.onStreamDone(msg)
		cmds = append(cmds, more...)

	case StreamErrorMsg:
		m.cancelFunc = nil
		m.interruptPending = false
		m.streaming = false
		m.status = m.status.SetStreaming(false)
		m.status = m.status.SetText("Error: " + errorText(msg.Err))
		m.chat = m.chat.AddSystemMessage("Error: " + errorText(msg.Err))

	case HookWarningMsg:
		m.chat = m.chat.AddSystemMessage("Warning: " + msg.Text)
		return m, nil

	case PersonaNoticeMsg:
		m.chat = m.chat.AddSystemMessage(msg.Text)
		return m, nil

	case ToolProgressMsg:
		var cmd tea.Cmd
		m.toolProgress, cmd = m.toolProgress.Update(msg)
		cmds = append(cmds, cmd)

	case ContextSummarizedMsg:
		if m.turn != nil {
			// The loop's snapshots line up with the chat position by
			// position; applying a summary now would shift them. It waits
			// for the turn to end (onTurnDone re-validates it).
			held := msg
			m.heldSummary = &held
			break
		}
		m, _ = m.applySummary(msg)

	case HandoffReadyMsg:
		m = m.applyHandoff(msg)

	case ContextBudgetMsg:
		var cmd tea.Cmd
		m.contextBar, cmd = m.contextBar.Update(msg)
		cmds = append(cmds, cmd)

	}
	return m.finishUpdate(cmds)
}
