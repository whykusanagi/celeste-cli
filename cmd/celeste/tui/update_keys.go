package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const (
	quitHint          = "Press Ctrl+C again to exit"
	cancelledQuitHint = "Cancelled. " + quitHint
)

func (m AppModel) handleKeysUpdate(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	// A key settles the held tail of an overflowed paste whichever
	// view takes it (K3).
	m.input = m.input.SettleTail(msg)
	// If permission prompt is active, route keys to it first
	if m.permissionPrompt.Active() {
		var cmd tea.Cmd
		m.permissionPrompt, cmd = m.permissionPrompt.Update(msg)
		// Resume before the return copies m: the call changes its tick state.
		resume := m.resumeTickAfterModal()
		return m, tea.Batch(cmd, resume)
	}

	// If ask prompt is active, route keys to it before normal handling
	if m.askPrompt.Active() {
		var cmd tea.Cmd
		m.askPrompt, cmd = m.askPrompt.Update(msg)
		// Resume before the return copies m: the call changes its tick state.
		resume := m.resumeTickAfterModal()
		return m, tea.Batch(cmd, resume)
	}

	if m.pending != nil && m.canShowPanel() {
		return m.queueKey(msg), nil
	}
	if m.reader != nil && m.canShowPanel() {
		return m.resourceKey(msg), nil
	}
	if m.peek && m.reference != nil && m.canShowPanel() {
		switch keyName(msg) {
		case "f5", "esc", "ctrl+c":
			m.peek = false
			m.sizeChats(m.chat.height)
		case "up", "down", "pgup", "pgdown", "home", "end":
			m.reference.chat, _ = m.reference.chat.Update(msg)
		}
		return m, nil
	}
	if m.gallery != nil && m.canShowPanel() {
		return m.galleryKey(msg)
	}
	if m.shellPicker != nil && m.canShowPanel() {
		return m.shellKey(msg)
	}
	// The MCP panel and the selector act on single keys too (#320).
	if isTextBurst(msg) && (m.mcpPanel.Active() || m.selectorActive) {
		return m, nil
	}

	// If MCP panel is active, route keys to it
	if m.mcpPanel.Active() {
		var cmd tea.Cmd
		m.mcpPanel, cmd = m.mcpPanel.Update(msg)
		return m, cmd
	}

	// If selector is active, route all keys to it
	if m.selectorActive {
		var cmd tea.Cmd
		m.selector, cmd = m.selector.Update(msg)
		return m, cmd
	}

	if m.viewMode == "chat" {
		key := keyName(msg)
		if m.reviewWidth() > 0 && !msg.Paste {
			if key == "tab" || key == "shift+tab" {
				m.feedFocus = !m.feedFocus
				return m, nil
			}
			if m.feedFocus {
				switch key {
				case "up", "down", "pgup", "pgdown", "home", "end", "shift+up", "shift+down":
					if key == "up" || key == "down" {
						msg.Alt = false
						msg.Type = tea.KeyShiftUp
						if key == "down" {
							msg.Type = tea.KeyShiftDown
						}
					}
					m.chat, _ = m.chat.Update(msg)
					return m, nil
				case "f2", "f3", "f4", "esc", "ctrl+c", "q":
					m.feedFocus = false
				default:
					return m, nil
				}
			}
		}
		if key == "f2" {
			m.changes = nil
		}
		if next, cmd, handled := m.inspectorKey(msg); handled {
			return next, cmd
		}
		switch key {
		case "f9":
			m.pending = m.queueSnapshot()
			return m, nil
		case "f5":
			if m.reference != nil {
				m.peek = true
				m.reference.chat = m.reference.chat.SetSize(m.width, max(1, m.height-2))
			} else {
				m.status = m.status.SetText("Use /split <session ID> to pin a conversation")
			}
			return m, nil
		case "f3":
			return m.inspectChange("diff")
		case "f4":
			return m.inspectChange("impact")
		}
		if m.changes != nil {
			if key == "r" {
				kind := m.changes.kind
				m.changes = nil
				return m.inspectChange(kind)
			}
			if key != "ctrl+c" {
				return m.changeKey(key), nil
			}
			m.changes = nil
		}
	}
	// Back out of the innermost draft action before clearing text or
	// interrupting a running turn. Panels and prompts above own Esc first.
	if next, cmd, handled := m.imageKey(msg); handled {
		return next, cmd
	}
	if !msg.Paste && !msg.Alt && m.showIndexOffer() {
		switch msg.Type {
		case tea.KeyCtrlG:
			return m.startIndex("update")
		case tea.KeyEsc:
			m.offerIndex = false
			m.status = m.status.SetText("Index deferred · /index update to start")
			return m, nil
		}
	}
	// Esc on an empty input interrupts a running turn (#172). With text in
	// the input, Esc keeps its old meaning (clear the draft).
	if keyName(msg) == "esc" && m.turnActive() && strings.TrimSpace(m.input.Value()) == "" && !m.input.HasSuggestions() {
		return m.interrupt(), nil
	}
	// Esc on an empty input, or Ctrl+C, cancels a running handoff; the
	// current session stays.
	if m.handoffCancel != nil && !m.turnActive() &&
		(keyName(msg) == "ctrl+c" || (keyName(msg) == "esc" && strings.TrimSpace(m.input.Value()) == "" && !m.input.HasSuggestions())) {
		return m.cancelHandoff(), nil
	}

	// keyName: a text burst names no key and goes to the input (#320).
	switch keyName(msg) {
	case "ctrl+c":
		if m.turn != nil || m.cancelFunc != nil {
			m.indexJob = nil
			// Active operation running: cancel it. Double Ctrl+C within 3s quits.
			again := m.interruptPending && time.Since(m.lastInterrupt) < 3*time.Second
			if m.turn != nil {
				m = m.interrupt()
			} else {
				m.cancelFunc()
				m.cancelFunc = nil
				m.orchRun = 0
				m = m.endAgentRun() // its late events are dropped (2.0 F2e)
				m.streaming = false
			}
			m.status = m.status.SetText(cancelledQuitHint)
			if again {
				m.persistSession()
				return m, tea.Quit
			}
			m.interruptPending = true
			m.lastInterrupt = time.Now()
			return m, nil
		}
		// No active operation — check for double tap
		if m.interruptPending && time.Since(m.lastInterrupt) < 3*time.Second {
			m.persistSession()
			return m, tea.Quit
		}
		m.interruptPending = true
		m.lastInterrupt = time.Now()
		m.status = m.status.SetText(quitHint)
		return m, nil
	case "ctrl+k":
		// Toggle skill call logs visibility
		m.chat = m.chat.ToggleSkillCalls()
		if m.chat.ShowingSkillCalls() {
			m.status = m.status.SetText("Skill call logs: visible")
		} else {
			m.status = m.status.SetText("Skill call logs: hidden")
		}
	case "pgup", "shift+up", "home":
		if m.splitPanelMode && m.splitPanel != nil {
			m.splitPanel.ScrollUp(5)
		} else {
			var cmd tea.Cmd
			m.chat, cmd = m.chat.Update(msg)
			cmds = append(cmds, cmd)
		}
	case "ctrl+up", "alt+up", "ctrl+down", "alt+down":
		// The split view's right pane (diff or output) pages on its
		// own keys; PgUp/PgDn page the action feed (#353).
		if m.splitPanelMode && m.splitPanel != nil {
			// One right-pane page less two lines, so each step
			// keeps the previous page's last lines in view.
			step := max(rightPageRows(max(m.splitPanel.height, 3)-2)-2, 1)
			if strings.HasSuffix(keyName(msg), "up") {
				step = -step
			}
			m.splitPanel.ScrollRight(step)
		} else if m.splitVisible() {
			m.scrollReference(keyName(msg))
		} else {
			// Outside the split view these keys go to the input, as
			// before.
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			cmds = append(cmds, cmd)
			m.skills = m.skills.SetCurrentInput(m.input.Value())
		}
	case "pgdown", "shift+down", "end":
		if m.splitPanelMode && m.splitPanel != nil {
			m.splitPanel.ScrollDown(5)
		} else {
			var cmd tea.Cmd
			m.chat, cmd = m.chat.Update(msg)
			cmds = append(cmds, cmd)
		}
	default:
		// Other keys go to input, its limit bounded by the current
		// model's context window (#358).
		if m.contextTracker != nil {
			m.input = m.input.SetContextWindow(m.contextTracker.MaxTokens)
		}
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		cmds = append(cmds, cmd)

		// Update skills panel with current input for contextual help;
		// mid-burst it waits for the input's redraw (reading the
		// input per key of a long paste would be quadratic, #358).
		if !m.input.Bursting() {
			m.skills = m.skills.SetCurrentInput(m.input.Value())
		}
	}

	return m.finishUpdate(cmds)
}
