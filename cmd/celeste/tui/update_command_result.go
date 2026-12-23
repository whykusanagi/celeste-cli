package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/commands"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
)

func (m AppModel) applyChatCommand(cmd *commands.Command) (tea.Model, tea.Cmd) {
	// For other commands, use normal execution flow
	// Create context with current state (needed for model listing/validation)
	// Try to get config from LLMClient (available if it's the adapter from main.go)
	// If not available, commands will fall back to static model lists
	ctx := &commands.CommandContext{
		NSFWMode:      m.nsfwMode,
		Provider:      m.provider,
		CurrentModel:  m.model,
		SkillsEnabled: m.skillsEnabled,
		Version:       m.version,
		Build:         m.build,
	}
	// /set-model validates against the active endpoint's own
	// catalog (memory only), not whichever this provider loaded last.
	if src, ok := m.llmClient.(ActiveEndpointer); ok {
		ep := src.ActiveEndpoint()
		ctx.BaseURL, ctx.APIKey = ep.BaseURL, ep.APIKey
	}
	result := commands.Execute(cmd, ctx)
	if !result.Success && cmd.Name == "endpoint" && len(cmd.Args) > 0 {
		m = m.pauseEndpointQueue()
	}

	// Let the client accept the selection before showing success,
	// changing the header or releasing a resumed session's endpoint.
	if change := result.StateChange; change != nil && change.Model != nil {
		if switcher, ok := m.llmClient.(EndpointSwitcher); ok {
			if err := switcher.ChangeModel(*change.Model); err != nil {
				text := "Error changing model: " + termsafe.Line(err.Error())
				m.status = m.status.SetText(text)
				m.chat = m.chat.AddSystemMessage(text)
				return m, nil
			}
		}
	}

	// Publish a switch only after the client accepts it. A rejected switch
	// must not display a success notice or apply dependent image settings.
	var catalogCmd tea.Cmd
	if change := result.StateChange; change != nil {
		var err error
		switch {
		case change.EndpointChange != nil:
			m, catalogCmd, err = m.switchEndpoint(*change.EndpointChange)
		case change.NSFWMode != nil:
			m, catalogCmd, err = m.setNSFWMode(*change.NSFWMode)
		}
		if err != nil {
			return m.endpointFailure(err), nil
		}
		if change.EndpointChange != nil || change.NSFWMode != nil && *change.NSFWMode {
			m.endpointQueuePaused = false
		}
	}

	// Show command result message if needed. A command whose
	// handler writes the output (/session list, info) has none
	// yet: no empty bubble ahead of it.
	if result.ShouldRender && strings.TrimSpace(result.Message) != "" {
		m.chat = m.chat.AddSystemMessage(result.Message)
	}

	// Apply state changes
	if result.StateChange != nil {
		if result.StateChange.Model != nil {
			// A typed name is on trial until the provider confirms
			// it: a 404 restores this model instead of swapping in
			// another one.
			m.modelTrial, m.modelBeforeTrial = *result.StateChange.Model, m.model
			m.model = *result.StateChange.Model
			m.modelPinned = result.StateChange.PinModel
			m.header = m.header.SetModel(m.model).SetModelUnverified(result.StateChange.ModelUnverified)
			m.status = m.status.SetText(fmt.Sprintf("Model changed to %s", m.model))

			// A ToolsPerModel provider (Venice) only knows tool
			// support per model (#151 W6b).
			m.skillsEnabled = m.endpointTools(m.model)
			m.header = m.header.SetSkillsEnabled(m.skillsEnabled)

			// Persist to config so it survives restarts
			m.saveModelChoice(m.model, "")

			// An explicit model choice is made on the endpoint in
			// use, so a session resumed from another endpoint
			// stops keeping that one's (heldSession), as after a
			// turn: the save records the choice and its endpoint.
			m.heldSession, m.heldOn = nil, ""

			// Persist session state
			m.persistSession()

			// An unlisted name /set-model accepted is checked with
			// the provider off the UI loop (unless --force pinned it).
			var check tea.Cmd
			m, check = m.resolveServedModel()
			catalogCmd = tea.Batch(catalogCmd, check)
		}
		if result.StateChange.ImageModel != nil {
			m.imageModel = *result.StateChange.ImageModel
			m.header = m.header.SetImageModel(m.imageModel)
			m.status = m.status.SetText(fmt.Sprintf("Image model: %s", m.imageModel))

			// Persist session state
			m.persistSession()
		}
		// With NewSession, the "new" action saves the old session's
		// transcript and then clears the chat itself; clearing first
		// would save it empty (#398). /session clear does the same.
		// Without a session manager there is nothing to save, and the
		// chat is cleared here.
		sessionClears := result.StateChange.NewSession ||
			(result.StateChange.SessionAction != nil && result.StateChange.SessionAction.Action == "clear")
		if result.StateChange.ClearHistory && (!sessionClears || m.sessionManager == nil) {
			m.chat = m.chat.Clear()
			m.skills = m.skills.ResetStatus()
			m.untrackPlan()
		}
		if result.StateChange.NewSession {
			m = m.handleSessionAction(&commands.SessionAction{Action: "new"})
		}

		// Handle session actions
		if result.StateChange.SessionAction != nil {
			m = m.handleSessionAction(result.StateChange.SessionAction)
			// Another session's history is a different conversation:
			// the prompt follows it (the picker does the same).
			if a := result.StateChange.SessionAction.Action; a == "resume" || a == "merge" {
				if refresher, ok := m.llmClient.(PromptRefresher); ok {
					refresher.RefreshSystemPrompt()
				}
			}
		}

		// Handle selector request
		if result.StateChange.ShowSelector != nil {
			// Convert commands.SelectorItem to tui.SelectorItem
			tuiItems := make([]SelectorItem, len(result.StateChange.ShowSelector.Items))
			for i, item := range result.StateChange.ShowSelector.Items {
				tuiItems[i] = SelectorItem{
					ID:          item.ID,
					DisplayName: item.DisplayName,
					Description: item.Description,
					Badge:       item.Badge,
				}
			}

			// Activate selector
			m.selector = NewSelectorModel(result.StateChange.ShowSelector.Title, tuiItems)
			m.selector = m.selector.SetHeight(m.height - 2)
			m.selector = m.selector.SetWidth(m.width)
			m.selectorActive = true
		}
		return m, catalogCmd
	}

	return m, nil
}

func (m AppModel) pauseEndpointQueue() AppModel {
	if len(m.steerQueue)+len(m.followUpQueue) > 0 {
		m.endpointQueuePaused = true
		m.chat = m.chat.AddSystemMessage("Queue paused. Use F9 to review and /endpoint to choose where to continue.")
	}
	return m
}

func (m AppModel) endpointFailure(err error) AppModel {
	text := "Endpoint unchanged: " + termsafe.Line(err.Error())
	m.status = m.status.SetText(text)
	m.chat = m.chat.AddSystemMessage(text)
	return m.pauseEndpointQueue()
}
