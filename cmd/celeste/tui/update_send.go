package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/commands"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/venice"
)

func (m AppModel) handleSendUpdate(msg SendMessageMsg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	content := strings.TrimSpace(msg.Content)
	m.dispatchPending = false
	if content != "" {
		// Sending a normal message is also a choice to continue without
		// indexing. The manual command remains available.
		m.offerIndex = false
	}

	// A turn is still running: queue instead of starting a concurrent
	// request (#172). Enter steers, Tab queues a follow-up; commands wait
	// for the turn to finish, except /agents so a subagent can be killed.
	suggestedEndpoint := commands.DetectRoutingHints(content)
	if content != "" && m.turnActive() && !runsDuringTurn(content) {
		// A routed prompt must never join an in-flight turn on another account.
		routed := suggestedEndpoint != "" && suggestedEndpoint != m.endpoint
		return m.enqueue(content, msg.FollowUp || strings.HasPrefix(content, "/") || routed), nil
	}
	// A quit word quits even during a handoff, which is abandoned.
	if m.handingOff && isQuitWord(strings.ToLower(content)) {
		m = m.cancelHandoff()
		m.persistSession()
		return m, tea.Quit
	}
	// A handoff is replacing the session: hold the input until the new
	// session is in place (#352).
	if content != "" && m.handingOff {
		return m.holdForHandoff(content), nil
	}
	// Idle again, so an earlier interrupt no longer applies.
	m.interrupted = false
	// A status text ("Selection cancelled", "Model changed to …")
	// belongs to the command that set it; the next one starts from
	// Ready and sets its own (V17).
	if content != "" && !m.streaming && !m.turnActive() && !m.mediaInFlight && !m.handingOff {
		m.status = m.status.SetText("Ready")
	}

	// Clear completed tool progress from previous turn
	m.toolProgress.ClearCompleted()

	// Dismiss the split panel when user sends next message (unless it's another /orchestrate)
	if m.splitPanelMode && !strings.HasPrefix(content, "/orchestrate") && !strings.HasPrefix(content, "/orch ") {
		m.splitPanelMode = false
		m.splitPanel = nil
	}

	// Check if it's a slash command first
	if cmd := commands.Parse(content); cmd != nil {
		return m.dispatchChatCommand(cmd)
	}

	// Handle legacy text commands (for backward compatibility)
	lowerContent := strings.ToLower(content)
	if isQuitWord(lowerContent) {
		m.persistSession()
		return m, tea.Quit
	}
	if run := legacyCommands[lowerContent]; run != nil {
		return run(m)
	}

	if suggestedEndpoint != "" && suggestedEndpoint != m.endpoint {
		var catalog tea.Cmd
		var err error
		m, catalog, err = m.switchEndpoint(suggestedEndpoint)
		if err != nil {
			if m.input.Value() == "" && len(m.images) == 0 && m.imageRead == nil {
				m.input = m.input.SetValue(msg.Content)
			} else {
				// The user may already be editing another draft.
				m.followUpQueue = append([]string{msg.Content}, m.followUpQueue...)
			}
			return m.endpointFailure(err), nil
		}
		cmds = append(cmds, catalog)
		m.header = m.header.SetAutoRouted(true)
		m.status = m.status.SetText(fmt.Sprintf("Auto-routed to %s", m.endpoint))
	} else {
		m.header = m.header.SetAutoRouted(false)
	}

	// Check for Venice media commands in NSFW mode
	if m.nsfwMode {
		LogInfo(fmt.Sprintf("Checking for media command in: '%s'", content))
		mediaType, prompt, params, isMediaCmd := venice.ParseMediaCommand(content)
		LogInfo(fmt.Sprintf("ParseMediaCommand result: isMediaCmd=%v, mediaType=%s, prompt='%s'", isMediaCmd, mediaType, prompt))

		if isMediaCmd {
			// Handle media generation directly (bypass LLM)
			LogInfo(fmt.Sprintf("✓ Detected %s media command, bypassing LLM", mediaType))
			m.chat = m.chat.AddUserMessage(content)
			m.chat = m.chat.AddAssistantMessage(fmt.Sprintf("Generating %s... please wait", mediaType))
			m.status = m.status.SetText(fmt.Sprintf("Venice.ai %s generation in progress...", mediaType))
			m.mediaInFlight = true

			// Add messages to session for persistence
			if m.currentSession != nil {
				if configSession, ok := m.currentSession.(*config.Session); ok {
					configSession.Messages = append(configSession.Messages, config.SessionMessage{
						Role:      "user",
						Content:   content,
						Timestamp: time.Now(),
					})
					configSession.Messages = append(configSession.Messages, config.SessionMessage{
						Role:      "assistant",
						Content:   fmt.Sprintf("Generating %s... please wait", mediaType),
						Timestamp: time.Now(),
					})
				}
			}

			// Persist media generation request
			m.persistSession()

			// Trigger async media generation
			cmds = append(cmds, func() tea.Msg {
				return GenerateMediaMsg{
					MediaType:  mediaType,
					Prompt:     prompt,
					Params:     params,
					ImageModel: m.imageModel, // Pass current image model from app state
				}
			})
			return m, tea.Batch(cmds...)
		} else {
			LogInfo("No media command detected, sending to LLM chat")
		}
	}

	m, turn := m.submitPrompt(content, nil)
	return m, tea.Batch(append(cmds, turn)...)
}
