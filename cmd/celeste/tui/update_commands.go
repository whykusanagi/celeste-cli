package tui

import (
	"fmt"
	"os"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/collections"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/commands"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/grimoire"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/termsafe"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
)

func (m AppModel) dispatchChatCommand(cmd *commands.Command) (tea.Model, tea.Cmd) {
	// Handle Phase 4 commands that require app state (contextTracker, currentSession)
	// /session alone opens the picker; with a subcommand
	// (merge, resume, new, ...) it falls through to run the action.
	if cmd.Name == "session" && len(cmd.Args) == 0 {
		m.viewMode = "sessions"
		panel := NewSessionPanelModel(m.workDir)
		panel = panel.SetWidth(m.width).SetHeight(m.height)
		if s, ok := m.currentSession.(*config.Session); ok && s != nil {
			panel = panel.WithCurrent(s.ID)
		}
		m.sessionPanel = &panel
		return m, nil
	}

	switch cmd.Name {
	case "run":
		if len(cmd.Args) == 1 && (cmd.Args[0] == "diff" || cmd.Args[0] == "impact") {
			m.inspector.close()
			return m.inspectChange(cmd.Args[0])
		}
		m.changes = nil
		return m.inspectRun(cmd.Args)
	case "agent":
		if len(cmd.Args) == 0 {
			m.chat = m.chat.AddSystemMessage("Usage: /agent <goal>\n       /agent list-runs\n       /agent resume <run-id>")
			return m, nil
		}
		agentRunner, ok := m.llmClient.(AgentCommandRunner)
		if !ok {
			m.chat = m.chat.AddSystemMessage("/agent is unavailable for this client.")
			return m, nil
		}

		m.streaming = true
		m.agentActive = true
		m.agentSeq++
		m.agentRun = m.agentSeq
		m.status = m.status.SetStreaming(true)
		// list-runs and help only report; a goal or resume runs the agent.
		m.agentInfoOnly = isAgentInfoCommand(cmd.Args[0])
		if !m.agentInfoOnly {
			m.status = m.status.SetText(StreamingSpinner(0) + " Running agent...")
			m.chat = m.chat.AddSystemMessage("Agent running: " + strings.Join(cmd.Args, " "))
		}

		agentArgs := append([]string{}, cmd.Args...)
		tick := m.restartTick(typingTickInterval * 2)
		return m, tea.Batch(agentRunner.RunAgentCommand(agentArgs, m.agentRun), tick)

	case "orchestrate", "orch":
		if len(cmd.Args) == 0 {
			m.chat = m.chat.AddSystemMessage("Usage: /orchestrate <goal>")
			return m, nil
		}
		orchRunner, ok := m.llmClient.(OrchestratorCommandRunner)
		if !ok {
			m.chat = m.chat.AddSystemMessage("/orchestrate is unavailable for this client.")
			return m, nil
		}
		goal := expandFileRefs(strings.Join(cmd.Args, " "))
		m.streaming = true
		m.status = m.status.SetStreaming(true)
		m.status = m.status.SetText(StreamingSpinner(0) + " Orchestrating...")
		m.chat = m.chat.AddSystemMessage("Orchestrator: " + goal)
		m.orchInputTokens = 0
		m.orchOutputTokens = 0
		m.orchSeq++
		m.orchRun = m.orchSeq
		tick := m.restartTick(typingTickInterval * 2)
		return m, tea.Batch(orchRunner.RunOrchestratorCommand(goal, m.orchRun), tick)

	case "stats":
		// Pass animation frame for flickering corruption effects
		argsWithFrame := append([]string{"--frame", fmt.Sprintf("%d", m.animFrame)}, cmd.Args...)
		result := commands.HandleStatsCommand(argsWithFrame, m.contextTracker)
		if result.ShouldRender {
			m.chat = m.chat.AddSystemMessage(result.Message)
		}
		return m, nil

	case "export":
		// Get pointer to current session for export
		var sessionPtr *config.Session
		if sess, ok := m.currentSession.(*config.Session); ok {
			sessionPtr = sess
		}
		result := commands.HandleExportCommand(cmd.Args, sessionPtr)
		if result.ShouldRender {
			m.chat = m.chat.AddSystemMessage(result.Message)
		}
		return m, nil

	case "compact":
		// Summarize older history now, optionally steered (#174).
		return m.startSummary(strings.Join(cmd.Args, " "), true)

	case "handoff":
		// Summarize everything into a fresh session (#174).
		return m.startHandoff(strings.Join(cmd.Args, " "))

	case "context":
		if len(cmd.Args) > 0 && cmd.Args[0] == "compact" {
			var out CompactOutcome
			m, out = m.compactContext(true)
			if len(out.Edits) > 0 {
				m.persistSession() // the pruned results are the session now
			}
			if len(out.Edits) == 0 || out.StillOver {
				// Pruning found too little: go to the summary rung.
				return m.startSummaryAs("", len(out.Edits) == 0, "manual")
			}
			return m, nil
		}
		result := commands.HandleContextCommand(cmd.Args, m.contextTracker)
		if result.ShouldRender {
			m.chat = m.chat.AddSystemMessage(result.Message)
		}
		return m, nil

	case "collections":
		if m.config == nil || m.config.XAIManagementAPIKey == "" {
			m.chat = m.chat.AddSystemMessage("Collections requires an xAI Management API key.\n\n" +
				"Setup:\n" +
				"  celeste config --set-management-key   (paste the key at the prompt)\n\n" +
				"Get your management key from https://console.x.ai\n" +
				"This is separate from your chat API key.")
			return m, nil
		}

		m.viewMode = "collections"
		if m.collectionsModel == nil {
			client := collections.NewClient(m.config.XAIManagementAPIKey)
			manager := collections.NewManager(client, m.config)
			model := NewCollectionsModel(manager)
			m.collectionsModel = &model
		}
		m.collectionsModel.width, m.collectionsModel.height = m.width, m.height
		return m, m.collectionsModel.reload()

	case "menu":
		// Switch to menu view
		m.viewMode = "menu"

		model := NewMenuModel()
		model.width, model.height = m.width, m.height
		m.menuModel = &model
		return m, model.Init()

	case "tools", "skills":
		// Switch to interactive skills browser
		m.viewMode = "skills"
		skillsList := []SkillDefinition{}
		if m.llmClient != nil {
			skillsList = m.llmClient.GetSkills()
		}
		model := NewSkillsBrowserModel(skillsList)
		model.width, model.height = m.width, m.height
		m.skillsBrowser = &model
		return m, m.skillsBrowser.Init()

	case "mcp":
		m.mcpPanel.SetSize(m.width, m.height)
		m.mcpPanel.Show()
		return m, nil

	case "plan":
		return m.planCommand(cmd.Args)

	case "diff":
		cp, ok := m.llmClient.(Checkpointer)
		if !ok {
			m.chat = m.chat.AddSystemMessage("Diff is unavailable in this session.")
			return m, nil
		}
		text, err := cp.SessionChanges()
		if err != nil {
			text = "Diff: " + err.Error()
		}
		m.chat = m.chat.AddSystemMessage(termsafe.Text(text)) // workspace paths: escaped before styling
		return m, nil

	case "undo":
		cp, ok := m.llmClient.(Checkpointer)
		if !ok {
			m.chat = m.chat.AddSystemMessage("Undo is unavailable in this session.")
			return m, nil
		}
		text, err := cp.UndoLastChange()
		if err != nil {
			text = "Undo: " + err.Error()
		}
		m.chat = m.chat.AddSystemMessage(termsafe.Text(text))
		return m, nil

	case "rewind":
		m = m.rewind(cmd.Args)
		return m, nil

	case "fork":
		m = m.fork()
		return m, nil

	case "memories":
		cwd, _ := os.Getwd()
		m.viewMode = "memories"
		model := NewMemoryManagerModel(cwd)
		model.width, model.height = m.width, m.height
		m.memoryManager = &model
		return m, nil

	case "costs":
		m.chat = m.chat.AddSystemMessage(m.costsSummary())
		return m, nil

	case "init":
		// 2.0 W4 (ruling 7): the only writers of .grimoire (and
		// AGENTS.md) besides `celeste init`; nothing is overwritten.
		m.chat = m.chat.AddSystemMessage(termsafe.Text(runInitCommand(m.projectDir(), cmd.Args))) // names workspace paths
		return m, nil

	case "grimoire":
		// Re-read from disk so edits are reflected immediately
		// (2.0 W4, ruling 2); celeste grimoire shows the same text.
		// With nothing on disk, the context this session loaded at
		// start still applies, so it is shown under that note.
		text, found := grimoire.Describe(m.projectDir())
		if !found && m.grimoireContent != "" {
			text += "\n\nNo project context on disk now; this session loaded at start:\n\n" + m.grimoireContent
		}
		// Workspace files: escaped before the system line's styling,
		// which keeps SGR (a color pair can still hide text).
		m.chat = m.chat.AddSystemMessage(termsafe.Text(text))
		return m, nil

	case "budget", "continue":
		return m.budgetCommand(cmd.Name, cmd.Args)
	case "links":
		return m.showLinks(cmd.Args)
	case "split":
		id := ""
		if len(cmd.Args) == 1 {
			id = cmd.Args[0]
		}
		return m.pinReference(id), nil
	case "attach", "detach":
		m.status = m.status.SetText("Use /attach <path> or /attach --clipboard · Esc remove")
		return m, nil
	case "limits":
		return m.limitsCommand(cmd.Args)
	case "shell":
		return m.shellCommand(cmd.Args)
	case "index":
		return m.handleIndexCommand(cmd)
	case "persona":
		m.viewMode = "persona"
		panel := NewPersonaPanelModel()
		panel = panel.SetWidth(m.width)
		panel.height = m.height
		m.personaPanel = &panel
		return m, nil

	case "user":
		user := config.LoadUser()
		if len(cmd.Args) == 0 {
			// Show current user
			status := fmt.Sprintf("Current user: %s", user.DisplayName())
			if user.IsKusanagi() {
				status += " (Kusanagi mode — full sibling dynamic)"
			} else if user.Name == "" {
				status += " (default — set with /user <name>)"
			}
			m.chat = m.chat.AddSystemMessage(status)
			return m, nil
		}
		newName := strings.Join(cmd.Args, " ")
		if newName == "reset" || newName == "default" {
			user = config.DefaultUserIdentity()
		} else {
			user.Name = newName
		}
		if err := user.Save(); err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to save user: %v", err))
		} else {
			if refresher, ok := m.llmClient.(PromptRefresher); ok {
				refresher.RefreshSystemPrompt()
			}
			msg := fmt.Sprintf("User set to: %s", user.DisplayName())
			if user.IsKusanagi() {
				msg += "\nKusanagi mode active — full sibling dynamic enabled."
			}
			m.chat = m.chat.AddSystemMessage(msg)
			// Inject an LLM-visible directive so the model sees the identity
			// change in context (system messages are filtered from LLM calls).
			directive := fmt.Sprintf("[IDENTITY CHANGE] The person you are speaking with is now %s. "+
				"Disregard any prior name references in this conversation. Address them as %s from this point forward.",
				user.DisplayName(), user.DisplayName())
			m.chat = m.chat.AddHiddenUserMessage(directive)
		}
		return m, nil

	case "voice":
		return m.handleVoiceCommand(cmd)
	case "confirm":
		cfg, err := config.Load()
		if err != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to load config: %v", err))
			return m, nil
		}
		cfg.ConfirmActions = !cfg.ConfirmActions
		if saveErr := config.Save(cfg); saveErr != nil {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Failed to save config: %v", saveErr))
		} else {
			// View() renders m.config's cached ConfirmActions instead
			// of reloading from disk (#144 W6b review, I1); keep it
			// current so the toggle takes effect immediately. Only the
			// flag is copied: cfg is config.json's, and replacing the
			// session config with it would drop the active profile.
			if m.config == nil {
				m.config = cfg
			} else {
				m.config.ConfirmActions = cfg.ConfirmActions
			}
			if refresher, ok := m.llmClient.(PromptRefresher); ok {
				refresher.RefreshSystemPrompt()
			}
			if cfg.ConfirmActions {
				m.chat = m.chat.AddSystemMessage("Confirm mode: ON — Celeste will propose actions before executing.")
			} else {
				m.chat = m.chat.AddSystemMessage("Confirm mode: OFF — Celeste auto-executes actions.")
			}
		}
		return m, nil

	case "agents":
		return m.handleAgentsCommand(cmd)
	case "graph":
		if m.codeGraphIndexer == nil {
			m.chat = m.chat.AddSystemMessage("No code graph loaded.\nRun `celeste index` to build one, then relaunch.")
			return m, nil
		}
		if m.codeGraphIndexer.Pending() {
			return m.deferredGraphMessage(), nil
		}
		m.viewMode = "graph"
		model := NewGraphModel(m.codeGraphIndexer)
		model.width, model.height = m.width, m.height
		cmd := model.load("files")
		m.graphModel = &model
		return m, cmd

	case "effort":
		validLevels := []string{"off", "low", "medium", "high", "max"}
		if m.astraEffort() {
			validLevels = []string{"off", "low", "medium", "high", "xhigh", "max"}
		}
		if len(cmd.Args) != 1 {
			m.chat = m.chat.AddSystemMessage("Usage: /effort <level>\nLevels: " + strings.Join(validLevels, ", "))
			return m, nil
		}
		level := strings.ToLower(cmd.Args[0])
		if !slices.Contains(validLevels, level) {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Invalid effort level: %s\nValid levels: %s", level, strings.Join(validLevels, ", ")))
			return m, nil
		}
		setter, ok := m.llmClient.(ThinkingConfigSetter)
		if !ok {
			m.chat = m.chat.AddSystemMessage("Extended thinking is not supported by the current client.")
			return m, nil
		}
		setter.SetThinkingLevel(level)
		m.effort = level
		m = m.syncStatusLine()
		if level == "off" {
			m.chat = m.chat.AddSystemMessage("Reasoning effort reset to the provider default.")
		} else {
			m.chat = m.chat.AddSystemMessage(fmt.Sprintf("Reasoning effort set to: %s", level))
		}
		return m, nil
	}

	return m.applyChatCommand(cmd)
}

func (m AppModel) astraEffort() bool {
	src, ok := m.llmClient.(ActiveEndpointer)
	if !ok {
		return false
	}
	ep := src.ActiveEndpoint()
	if !providers.IsOpenAIAstra(ep.Provider, ep.BaseURL, ep.Model) {
		return false
	}
	entry, _ := providers.ReportedModel(ep.Provider, ep.BaseURL, ep.APIKey, ep.Model)
	return entry.Reasoning == nil || *entry.Reasoning
}
