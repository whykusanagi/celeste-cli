package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

// Only explicit chat overrides use this ceiling. Legacy profile and startup
// flags retain their existing validation.
const MaxChatBudget = 200

func (m AppModel) chatBudget() (int, string) {
	if m.nextBudget > 0 {
		return m.nextBudget, "next turn"
	}
	if s, ok := m.currentSession.(*config.Session); ok && s.ChatBudget > 0 && s.ChatBudget <= MaxChatBudget {
		return s.ChatBudget, "session"
	}
	if m.config != nil && m.config.MaxToolIterations > 0 {
		return m.config.MaxToolIterations, "startup/profile"
	}
	return config.DefaultMaxToolIterations, "default"
}

func (m AppModel) budgetCommand(name string, args []string) (AppModel, tea.Cmd) {
	s, _ := m.currentSession.(*config.Session)
	report := func(text string) (AppModel, tea.Cmd) { m.chat = m.chat.AddPlainSystemMessage(text); return m, nil }
	usage := "Use /budget N for the next turn, /budget session N, /budget reset or /continue [N] · N = 1–200"
	if name == "continue" {
		if len(args) > 1 {
			return report(usage)
		}
		if !m.capped && (s == nil || !s.ChatCapped) || len(m.chat.GetLLMMessages()) == 0 {
			return report("No capped chat turn to continue.")
		}
		limit := m.nextBudget
		if len(args) == 1 {
			n, err := strconv.Atoi(args[0])
			if err != nil || n < 1 || n > MaxChatBudget {
				return report(usage)
			}
			limit = n
		}
		if s != nil && m.sessionManager != nil {
			consumer, ok := m.sessionManager.(interface{ ConsumeChatCap(*config.Session) error })
			if !ok || consumer.ConsumeChatCap(s) != nil {
				return report("Cannot claim this saved stop. Check the latest session before continuing.")
			}
		}
		m.nextBudget = limit
		return m.submitPrompt("Continue the unfinished task from this conversation. Check the last tool results before repeating any action.", nil)
	}
	if len(args) == 1 && args[0] != "reset" {
		args = []string{"next", args[0]}
	}
	if len(args) > 0 {
		if len(args) == 1 && args[0] == "reset" {
			if s != nil {
				old := s.ChatBudget
				s.ChatBudget = 0
				if err := m.saveSession(); err != nil {
					s.ChatBudget = old
					return report("Could not reset the session budget.")
				}
			}
			m.nextBudget = 0
		} else if len(args) == 2 {
			n, err := strconv.Atoi(args[1])
			if err != nil || n < 1 || n > MaxChatBudget {
				return report(usage)
			}
			switch args[0] {
			case "next":
				m.nextBudget = n
			case "session":
				if s == nil || m.sessionManager == nil {
					return report("No saved session. Use /budget next N.")
				}
				old := s.ChatBudget
				s.ChatBudget = n
				if err := m.saveSession(); err != nil {
					s.ChatBudget = old
					return report("Could not save the session budget.")
				}
			default:
				return report(usage)
			}
		} else {
			return report(usage)
		}
	}
	n, source := m.chatBudget()
	if n > config.DefaultMaxToolIterations {
		usage += "\nHigher caps can increase cost. Timeouts and stall checks still apply."
	}
	return report(strings.Join([]string{fmt.Sprintf("Chat limit · %d model turns · %s", n, source), usage}, "\n"))
}
