package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/commands"
)

func (m AppModel) routeSubview(msg tea.Msg) (tea.Model, tea.Cmd) {
	// A text burst in a sub-view (#320): the skills filter takes it as
	// text, as does graph search; the other views act on single
	// keys and drop it, so a pasted word neither reads as a named key nor
	// runs its letters as commands ("dog" would delete a session).
	if k, ok := msg.(tea.KeyMsg); ok && isTextBurst(k) && m.viewMode != "chat" {
		switch {
		case m.viewMode == "skills":
		case m.viewMode == "menu" && m.menuModel != nil && m.menuModel.searching:
		case m.viewMode == "graph" && m.graphModel != nil && m.graphModel.searching:
			// The search applies the whole burst with one filter and read.
		default:
			return m, nil
		}
	}

	// Route to collections view if in that mode
	if m.viewMode == "collections" {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			if msg.String() == "q" || msg.String() == "Q" || msg.String() == "esc" {
				// Return to chat mode
				m.viewMode = "chat"
				return m, nil
			}
		}

		// Update collections model
		if m.collectionsModel != nil {
			updated, cmd := m.collectionsModel.Update(msg)
			if updatedModel, ok := updated.(CollectionsModel); ok {
				*m.collectionsModel = updatedModel
			}
			return m, cmd
		}
	}

	// If in menu view, handle all inputs there
	if m.viewMode == "menu" {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			if (m.menuModel == nil || !m.menuModel.searching) && (msg.String() == "q" || msg.String() == "Q" || msg.String() == "esc") {
				// Return to chat mode
				m.viewMode = "chat"
				return m, nil
			}
		case tea.WindowSizeMsg:
			if m.menuModel != nil {
				m.menuModel.width, m.menuModel.height = msg.Width, msg.Height
			}
			return m.finishUpdate(nil)
		case menuItemSelectedMsg:
			// User selected a menu item, execute it
			m.viewMode = "chat"
			if msg.command == "exit" {
				// exit is not a slash command (#314): quit the way typing it does.
				m.persistSession()
				return m, tea.Quit
			}
			return m, SendMessage("/" + msg.command)
		}

		// Update menu model
		if m.menuModel != nil {
			updated, cmd := m.menuModel.Update(msg)
			if updatedModel, ok := updated.(MenuModel); ok {
				*m.menuModel = updatedModel
			}
			return m, cmd
		}
	}

	// In skills view the browser owns filtering + navigation (letters feed the
	// type-ahead filter); the app only reacts to the messages it emits back.
	if m.viewMode == "skills" {
		switch msg := msg.(type) {
		case skillsBrowserBackMsg:
			m.viewMode = "chat"
			return m, nil
		case skillSelectedMsg:
			m.viewMode = "chat"
			m.input = m.input.SetValue(msg.skillName + " ")
			m.input = m.input.Focus()
			return m, nil
		}

		if m.skillsBrowser != nil {
			updated, cmd := m.skillsBrowser.Update(msg)
			if updatedModel, ok := updated.(SkillsBrowserModel); ok {
				*m.skillsBrowser = updatedModel
			}
			return m, cmd
		}
	} else if m.viewMode == "graph" {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			if m.graphModel == nil || m.graphModel.closeKey(msg) {
				if m.graphModel != nil {
					m.graphModel.stopRead()
					m.graphModel = nil
				}
				m.viewMode = "chat"
				return m, nil
			}
		}
		if m.graphModel != nil {
			updated, cmd := m.graphModel.Update(msg)
			if updatedModel, ok := updated.(GraphModel); ok {
				*m.graphModel = updatedModel
			}
			return m, cmd
		}
	} else if m.viewMode == "persona" {
		switch msg := msg.(type) {
		case tea.KeyMsg:
			if msg.String() == "esc" || msg.String() == "q" {
				// Save on close if modified
				if m.personaPanel != nil && m.personaPanel.Modified() {
					if err := m.personaPanel.Save(); err != nil {
						m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to save persona sliders: %v", err))
					} else {
						// The prompt reads the sliders only when it is
						// rebuilt; refresh like /user and /confirm (W-P1).
						if refresher, ok := m.llmClient.(PromptRefresher); ok {
							refresher.RefreshSystemPrompt()
						}
						m.chat = m.chat.AddSystemMessage("Persona sliders saved.")
					}
				}
				m.viewMode = "chat"
				return m, nil
			}
		}
		if m.personaPanel != nil {
			updated, cmd := m.personaPanel.Update(msg)
			*m.personaPanel = updated
			return m, cmd
		}
	} else if m.viewMode == "sessions" {
		if m.sessionPanel != nil {
			if key, ok := msg.(tea.KeyMsg); ok && m.sessionPanel.pending == "" {
				switch keyName(key) {
				case "esc", "q", "Q", "backspace":
					m.viewMode = "chat"
					m.sessionPanel = nil
					return m, nil
				}
			}
			updated, cmd := m.sessionPanel.Update(msg)
			*m.sessionPanel = updated

			// Handle selection
			if sel := m.sessionPanel.Selected(); sel != "" {
				m.viewMode = "chat"
				m = m.handleSessionAction(&commands.SessionAction{
					Action:    "resume",
					SessionID: sel,
				})
				if refresher, ok := m.llmClient.(PromptRefresher); ok {
					refresher.RefreshSystemPrompt()
				}
				m.sessionPanel = nil
				return m, nil
			}

			// Handle deletion
			if del := m.sessionPanel.Deleted(); del != "" {
				var err error
				if m.sessionManager == nil {
					err = fmt.Errorf("session store unavailable")
				} else {
					err = m.sessionManager.Delete(del)
				}
				m.sessionPanel.finishDelete(err)
			}

			return m, cmd
		}
	} else if m.viewMode == "memories" {
		if key, ok := msg.(tea.KeyMsg); ok && (m.memoryManager == nil || !m.memoryManager.confirming()) {
			switch keyName(key) {
			case "q", "Q", "esc", "backspace":
				m.viewMode = "chat"
				m.memoryManager = nil
				return m, nil
			}
		}
		if m.memoryManager != nil {
			updated, cmd := m.memoryManager.Update(msg)
			if updatedModel, ok := updated.(MemoryManagerModel); ok {
				*m.memoryManager = updatedModel
			}
			return m, cmd
		}
	}

	return nil, nil
}
