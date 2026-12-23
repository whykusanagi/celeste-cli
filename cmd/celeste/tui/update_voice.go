package tui

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/commands"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
)

func (m AppModel) handleVoiceCommand(cmd *commands.Command) (tea.Model, tea.Cmd) {

	cfg, err := config.Load()
	if err != nil {
		m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to load config: %v", err))
		return m, nil
	}
	if len(cmd.Args) == 0 {
		// Show current voice config
		key := "not set"
		if cfg.ElevenLabsAPIKey != "" {
			key = "set"
		}
		voice := cfg.ElevenLabsVoiceID
		if voice == "" {
			voice = "not set"
		}
		m.chat = m.chat.AddSystemMessage(fmt.Sprintf("ElevenLabs TTS:\n  API Key: %s\n  Voice ID: %s\n\nUsage: /voice set-key <key> | /voice set-voice <id>", key, voice))
		return m, nil
	}
	sub := cmd.Args[0]
	switch sub {
	case "set-key":
		if len(cmd.Args) < 2 {
			m.chat = m.chat.AddSystemMessage("Usage: /voice set-key <elevenlabs-api-key>")
			return m, nil
		}
		cfg.ElevenLabsAPIKey = cmd.Args[1]
		if err := config.Save(cfg); err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to save: %v", err))
		} else {
			m.chat = m.chat.AddSystemMessage("ElevenLabs API key saved.")
		}
	case "set-voice":
		if len(cmd.Args) < 2 {
			m.chat = m.chat.AddSystemMessage("Usage: /voice set-voice <voice-id>")
			return m, nil
		}
		cfg.ElevenLabsVoiceID = cmd.Args[1]
		if err := config.Save(cfg); err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to save: %v", err))
		} else {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Voice ID saved: %s", cmd.Args[1]))
		}
	case "list":
		apiKey := cfg.ElevenLabsAPIKey
		if apiKey == "" {
			apiKey = os.Getenv("ELEVEN_LABS_API_KEY")
		}
		if apiKey == "" {
			apiKey = os.Getenv("ELEVENLABS_API_KEY")
		}
		if apiKey == "" {
			apiKey = os.Getenv("ELEVEN_KEY")
		}
		if apiKey == "" {
			m.chat = m.chat.AddSystemMessage("No ElevenLabs API key configured.\nSet one with: /voice set-key <key>")
			return m, nil
		}
		m.chat = m.chat.AddSystemMessage("Fetching voices from ElevenLabs...")
		m.streaming = true
		m.status = m.status.SetStreaming(true)
		m.status = m.status.SetText("Fetching voices...")
		return m, func() tea.Msg {
			voices, err := fetchElevenLabsVoices(apiKey)
			if err != nil {
				return AgentProgressMsg{Kind: AgentProgressResponse, Text: "Failed: " + errorText(err)}
			}
			return AgentProgressMsg{Kind: AgentProgressResponse, Text: voices}
		}
	default:
		m.chat = m.chat.AddSystemMessage("Usage: /voice list | /voice set-key <key> | /voice set-voice <id>")
	}
	return m, nil

}
