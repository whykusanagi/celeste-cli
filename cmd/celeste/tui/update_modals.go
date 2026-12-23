package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

func (m AppModel) handleModalsUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case PermissionRequestMsg:
		owner, live := m.requestOwner(msg.Owner, msg.Done)
		if !live {
			// Its run ended before the request arrived: deny, never show.
			PermissionPromptModel{response: msg.Response}.Dismiss()
			break
		}
		var cmd tea.Cmd
		if msg.ToolName == "bash" && m.shell.Ready() {
			msg.InputSummary = "[" + m.shell.Label() + "] " + msg.InputSummary
		}
		msg.Owner = owner
		if msg.Workspace == "" {
			msg.Workspace = m.workDir
		}
		m.permissionPrompt.SetSize(m.width, m.height)
		m.permissionPrompt, cmd = m.permissionPrompt.Update(msg)
		m.permissionOwner = owner
		cmds = append(cmds, cmd)

	case AskRequestMsg:
		owner, live := m.requestOwner(msg.Owner, msg.Done)
		if !live {
			AskPromptModel{response: msg.Response}.Dismiss()
			break
		}
		var cmd tea.Cmd
		m.askPrompt, cmd = m.askPrompt.Update(msg)
		m.askOwner = owner
		cmds = append(cmds, cmd)

	case SelectorResultMsg:
		// Handle selector result
		m.selectorActive = false

		if msg.Cancelled {
			// User cancelled - show cancellation message
			m.chat = m.chat.AddSystemMessage("Selection cancelled")
			m.status = m.status.SetText("Selection cancelled")
		} else if msg.Selected != nil {
			// User selected an item - trigger model change
			modelName := msg.Selected.ID

			// Use the switcher interface to change model
			if switcher, ok := m.llmClient.(EndpointSwitcher); ok {
				if err := switcher.ChangeModel(modelName); err != nil {
					m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to change model: %v", err))
					m.status = m.status.SetText(fmt.Sprintf("Error: %v", err))
				} else {
					m.model = modelName
					m.header = m.header.SetModel(modelName)

					// Check provider capabilities for the current provider.
					// A ToolsPerModel provider (Venice) decides per model, so
					// this can turn skills on as well as off (#151 W6b).
					if m.provider != "" {
						if _, ok := providers.GetProvider(m.provider); ok {
							enabled := m.endpointTools(modelName)
							if !enabled && m.skillsEnabled {
								m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Warning: model '%s' does not support function calling. Skills will be unavailable.", modelName))
							}
							m.skillsEnabled = enabled
							m.header = m.header.SetSkillsEnabled(enabled)
						}
					}

					m.modelPinned = false // picked from the provider's list
					m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Model changed to: %s", modelName))
					m.status = m.status.SetText(fmt.Sprintf("Model changed to: %s", modelName))

					// Persist to config so it survives restarts
					m.saveModelChoice(modelName, "")
					m = m.updateModelLimits()

					// A picked model is an explicit choice on the endpoint in
					// use, as with /set-model: it ends the hold so the save
					// records the model and the endpoint it was picked on.
					m.heldSession, m.heldOn = nil, ""

					// Persist the change to session
					m.persistSession()
				}
			}
		}

	}
	return m.finishUpdate(cmds)
}
