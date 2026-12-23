package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"runtime"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/agent/managed"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/collections"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/costs"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/grimoire"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/hooks"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/shellrun"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/llm"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/prompts"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/subagents"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/builtin"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/mcp"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// initHint is the session-start line for a project with no context file.
const initHint = "No project context — run /init to create a .grimoire (and /init agents for AGENTS.md)."

// chatDeps are the pieces runChatTUI wires to the Bubble Tea program after
// it exists (prompt/ask funcs need p.Send), and that tests drive directly.
type chatDeps struct {
	env      *loop.Env // owns MCP clients, the code graph and hooks; Close it last
	registry *tools.Registry
	adapter  *TUIClientAdapter
	hooks    *hooks.Runner

	// restoreMigrationWarn undoes newChatApp's routing of config.MigrationWarn
	// to the tui log (#144 W6b review, I1(b)). runChatTUI's caller doesn't
	// need to call it — the process is exiting — but tests that build several
	// chat apps in one process do, via cleanupChatDeps.
	restoreMigrationWarn func()
}

// newChatApp builds the chat TUI model up to (not including) tea.NewProgram.
// loop.Setup(ModeChat) builds the registry, permissions, hooks, MCP clients,
// grimoire, memories, git state and code graph (2.0 F2d); the TUI-only tools
// go on top. The caller owns closing the deps (cleanupChatDeps in tests,
// runChatTUI's defers).
func newChatApp(cfg *config.Config, cwd, homeDir string) (tui.AppModel, *chatDeps, error) {
	// First, so Setup's warnings reach the log.
	if err := tui.InitLogging(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to init logging: %v\n", err)
	}

	// From here on, a migration note (config/migrate.go's MigrationWarn) must
	// reach the log instead of stderr: the alt screen is about to take over
	// the terminal, and /endpoint or SwitchEndpoint can still load a
	// different, not-yet-migrated profile while it's up (#144 W6b review,
	// I1(b)). The chat startup path itself migrates every profile once,
	// before this point, via MigrateConfigDir in runChatTUI — notes from
	// that one call are still fine on stderr.
	prevMigrationWarn := config.MigrationWarn
	config.MigrationWarn = func(msg string) { tui.LogInfo("celeste: " + msg) }
	restoreMigrationWarn := func() { config.MigrationWarn = prevMigrationWarn }

	// Use the model the provider serves now: a retired one is replaced for
	// this process. The resolved models live on a copy: cfg itself reaches
	// paths that save it (collections, /voice), and the config file must
	// keep what the user wrote. This may fetch the provider's catalog
	// (bounded by its timeout); we're not in the TUI yet.
	served := *cfg
	modelNotes := served.ResolveServedModels(context.Background())
	for _, n := range modelNotes {
		fmt.Fprintln(os.Stderr, "Warning: "+n)
	}

	// The session comes before Setup: its ID is the hooks' session_id.
	// A fresh session per chat unless `celeste resume <id>` asked for one
	// (auto-resume leaked agent markers into chat).
	sessionManager := config.NewSessionManager()
	var currentSession *config.Session
	if resumeSessionID != "" {
		if s, err := sessionManager.Load(resumeSessionID); err == nil {
			fmt.Fprintf(os.Stderr, "Resuming session %s (%d messages)\n", s.ID, len(s.Messages))
			currentSession = s
		} else {
			fmt.Fprintf(os.Stderr, "Could not load session %s: %v — starting a new one\n", resumeSessionID, err)
		}
	}
	if currentSession == nil {
		fmt.Fprintln(os.Stderr, "Starting new session")
		currentSession = sessionManager.NewSession()
	}
	resumed := resumeSessionID != "" && len(currentSession.Messages) > 0
	if currentSession.Workspace == "" {
		currentSession.Workspace = cwd // new, or saved by an older celeste (2.0 W4 ruling 1)
	}

	sink := newChatWarnSink()
	env, err := loop.Setup(loop.ModeChat, &served, cwd, loop.SetupOptions{
		SessionID:   currentSession.ID,
		DeferShell:  runtime.GOOS == "windows",
		IndexPrompt: true,
		Warn:        sink.warn,
		Notice:      sink.warn,
		Approve:     chatHookApprover,
	})
	if err != nil {
		restoreMigrationWarn()
		return tui.AppModel{}, nil, err
	}
	registry := env.Registry

	// TUI-only tools (F2a: Setup never registers them).
	registerChatOnlyTools(registry, cwd, cfg)
	// Subagents: chat users can delegate subtasks and parameterize their
	// persona. The top-level chat posts to the mailbox as "parent" (#31).
	isChild := os.Getenv("CELESTE_SUBAGENT") == "1"
	subMgr := subagents.NewManager(&served, cwd, isChild)
	registry.RegisterWithModes(subagents.NewSpawnAgentTool(subMgr), tools.ModeAgent, tools.ModeChat)
	registry.RegisterWithModes(subagents.NewPostMessageTool(subMgr, "parent"), tools.ModeAgent, tools.ModeChat)
	// Plan mode's submit_plan (2.0 W4e): chat only.
	plan := &planState{}
	registerSubmitPlan(registry, env.Workspace, plan)
	env.RefreshDiscovery()

	chatCfg := llm.ConfigFrom(cfg)
	chatCfg.Model = served.Model
	client := llm.NewClient(chatCfg, registry)
	source := "startup"
	if resumed {
		source = "resume"
	}
	env.StartSession(context.Background(), source)

	scanCollections(cfg)

	tuiClient := &TUIClientAdapter{
		client:         client,
		registry:       registry,
		baseConfig:     &served,
		costTracker:    costs.NewSessionTracker(),
		subMgr:         subMgr,
		projectContext: env.ProjectContext,
		gitSnapshot:    env.GitSnapshot,
		memories:       env.Memories,
		hooks:          env.Hooks,
		rules:          env.Rules,
		snapshots:      env.Snapshots,
		workspace:      env.Workspace,
		plan:           plan,
	}
	tuiClient.lifeCtx, tuiClient.lifeCancel = context.WithCancel(context.Background())
	tuiClient.gate = chatGate(registry)
	// The persona is composed for the served model's window (W5 guard).
	tuiClient.applySystemPrompt()
	// The tool schemas follow the same window: a small one gets a core set
	// (#310).
	client.SetWindowFunc(tuiClient.windowForTools)
	// Plan mode narrows them first, so the fit and its notice count only
	// the tools a request carries (K2).
	client.SetToolFilter(func(defs []tui.SkillDefinition) []tui.SkillDefinition {
		return planFilter(defs, plan, registry)
	})

	// Subagents and /agent nest under the chat's Env (2.0 F2e): they share
	// its MCP clients (global servers only), hooks (this session's ID) and
	// code graph instead of starting their own, and their warnings reach
	// the chat.
	subMgr.UseParent(env, tuiAgentWarn)
	tuiClient.parentEnv = env
	tuiClient.state = env.RenderState

	app := tui.NewApp(tuiClient).WithRunStatus(managed.Status).WithDiagnostic(managed.Diagnostic)
	app = app.SetVersion(Version, Build)
	app = app.SetConfig(cfg).WithShell(env.Shell)
	if env.Shell.State == "checking" {
		preference, override := served.Shell, served.ShellOverride
		app = app.WithShellProbe(func() shellrun.Selection {
			return shellrun.DiscoverContext(tuiClient.lifeCtx, cwd, preference, override)
		})
	}
	if env.GrimoireContext != "" {
		app = app.WithGrimoireContent(env.GrimoireContext)
	}
	if env.CodeGraphSummary != "" {
		app = app.WithCodeGraphSummary(env.CodeGraphSummary)
	}
	if env.Indexer != nil {
		app = app.WithCodeGraphIndexer(env.Indexer)
	}
	if len(currentSession.Messages) > 0 {
		app = app.WithMessages(tui.ChatMessagesFromSession(currentSession.Messages))
	}
	// Setup's warnings printed before the alt screen hid stderr; show them
	// in the chat too.
	for _, w := range sink.done() {
		app = app.WithSystemMessage("Warning: " + w)
	}
	for _, n := range modelNotes {
		app = app.WithSystemMessage("Warning: " + n)
	}
	// A build without the official persona says so at every startup (W5
	// ruling 17). It is computed from state, not latched, so it shows once
	// per chat and never reaches a turn.
	if n := prompts.PersonaNotice(); n != "" {
		app = app.WithSystemMessage(prompts.NoticePrefix + n)
	}
	// 2.0 W4 (ruling 6): nothing writes .grimoire implicitly any more, so a
	// session in a project without context says how to add one.
	if !grimoire.HasProjectContext(cwd) {
		app = app.WithSystemMessage(initHint)
	}

	app, endpointNote := restoreEndpoint(app, cfg, tuiClient, sessionManager, currentSession)
	if endpointNote != "" {
		app = app.WithSystemMessage("Warning: " + endpointNote)
	}
	// A window too small for the full persona says so once (W5 ruling 7),
	// after a restored endpoint has recomposed the prompt.
	if n := tuiClient.takePersonaNotice(); n != "" {
		app = app.WithSystemMessage(prompts.NoticePrefix + n)
	}
	// So does a window too small for every tool schema (#310).
	tuiClient.GetSkills()
	if n := client.TakeToolNotice(); n != "" {
		app = app.WithSystemMessage(prompts.NoticePrefix + n)
	}

	if hist := currentSession.GetCommandHistory(); len(hist) > 0 {
		app = app.WithCommandHistory(hist)
	}
	if currentSession.GetModel() == "" {
		tui.LogInfo(fmt.Sprintf("Setting model from config: %s", served.Model))
		currentSession.SetModel(served.Model)
		if err := sessionManager.Save(currentSession); err != nil {
			log.Printf("Warning: Failed to save session with model: %v", err)
		}
	}
	app = app.SetSessionManager(&SessionManagerAdapter{manager: sessionManager, workspace: cwd}, currentSession)
	app = app.SetWorkDir(cwd).SetPermissionChecker(env.Checker)

	// The /mcp panel shows configured-but-disconnected servers too; a load
	// error was already reported by Setup.
	var mcpConfigs map[string]mcp.ServerConfig
	if merged, _, _ := mcp.LoadMergedLenient(mcp.DiscoverConfigPaths(cwd, homeDir), homeDir); merged != nil {
		mcpConfigs = merged.Servers
	}
	app = app.SetMCPManager(env.MCP, mcpConfigs).SetMCPApproval(mcpPanelApproval{home: homeDir})

	return app, &chatDeps{env: env, registry: registry, adapter: tuiClient, hooks: env.Hooks, restoreMigrationWarn: restoreMigrationWarn}, nil
}

// scanCollections lists the xAI collections in the background when a
// management key is set, pruning stale active collection IDs from config.
func scanCollections(cfg *config.Config) {
	// Auto-scan collections if management key is set.
	// Also prunes stale collection IDs that no longer exist in the API.
	if cfg.XAIManagementAPIKey != "" {
		go func() {
			client := collections.NewClient(cfg.XAIManagementAPIKey)
			cols, err := client.ListCollections()
			if err != nil {
				return
			}

			// Prune stale active collection IDs
			if cfg.Collections != nil && len(cfg.Collections.ActiveCollections) > 0 {
				validIDs := make(map[string]bool)
				for _, col := range cols {
					validIDs[col.ID] = true
				}
				var kept []string
				pruned := 0
				for _, id := range cfg.Collections.ActiveCollections {
					if validIDs[id] {
						kept = append(kept, id)
					} else {
						pruned++
					}
				}
				if pruned > 0 {
					cfg.Collections.ActiveCollections = kept
					_ = config.SaveCollections(cfg)
					fmt.Fprintf(os.Stderr, "Pruned %d stale collection IDs from config\n", pruned)
				}
			}

			activeCount := 0
			if cfg.Collections != nil {
				activeCount = len(cfg.Collections.ActiveCollections)
			}
			if len(cols) > 0 {
				fmt.Fprintf(os.Stderr, "%d collections available (%d active) — /collections to manage\n", len(cols), activeCount)
			}
		}()
	}
}

// restoreEndpoint restores the endpoint/provider from the session, or
// detects it from the config's base URL.
//
// When the session's profile cannot be loaded, the startup provider stays
// and the returned note says so, for the chat to show.
func restoreEndpoint(app tui.AppModel, cfg *config.Config, a *TUIClientAdapter, sm *config.SessionManager, s *config.Session) (tui.AppModel, string) {
	// Restore endpoint/provider from session, or detect from config
	sessionEndpoint := s.GetEndpoint()
	tui.LogInfo(fmt.Sprintf("Session endpoint from file: '%s'", sessionEndpoint))
	tui.LogInfo(fmt.Sprintf("Config BaseURL: '%s'", providers.CleanBaseURL(cfg.BaseURL)))

	restored := false
	unloaded := false
	if sessionEndpoint != "" && sessionEndpoint != "default" {
		// The live client was built from the startup config: switch it, not
		// just the header, to the session's profile, or the resumed
		// conversation would go to a provider other than the one shown.
		// When the profile cannot be loaded, the startup provider stays and
		// is what the header shows.
		if namedCfg, loadErr := config.LoadNamed(sessionEndpoint); loadErr == nil {
			// Its agent and small models drive /agent, /orchestrate and
			// the summarizer: resolve them (we're not in the TUI yet).
			if !namedCfg.ModelPinned() {
				providers.PrepareModels(context.Background(), providers.DetectProvider(namedCfg.BaseURL), namedCfg.BaseURL, namedCfg.APIKey, namedCfg.AgentModel, namedCfg.SmallModel)
			}
			a.baseConfig = servedAgentModels(namedCfg)
			a.client.UpdateConfig(llm.ConfigFrom(a.baseConfig))
			a.summarize = nil // built for the startup endpoint's small model
			a.applySystemPrompt()
			app = app.WithEndpointAs(sessionEndpoint, providers.DetectProvider(namedCfg.BaseURL))
			restored = true
			tui.LogInfo(fmt.Sprintf("✓ Using endpoint from session: %s", sessionEndpoint))
		} else {
			tui.LogInfo(fmt.Sprintf("Warning: Could not load named config for %s, keeping the startup endpoint: %v", sessionEndpoint, loadErr))
			unloaded = true
		}
	}
	if restored {
		return app, ""
	}
	// Detect provider from base URL in config
	detectedProvider := providers.DetectProvider(cfg.BaseURL)
	tui.LogInfo(fmt.Sprintf("DetectProvider() returned: '%s'", detectedProvider))
	note := func(current string) string {
		if !unloaded {
			return ""
		}
		return fmt.Sprintf("session used %s, which could not be loaded; continuing on %s", sessionEndpoint, current)
	}
	if detectedProvider == "unknown" {
		tui.LogInfo("Warning: Could not detect provider from BaseURL")
		return app, note("the startup endpoint")
	}
	tui.LogInfo(fmt.Sprintf("✓ Setting endpoint to detected provider: %s", detectedProvider))
	app = app.WithEndpoint(detectedProvider)
	if sessionEndpoint != "" && sessionEndpoint != "default" {
		// The session keeps the profile it was using, for a later resume
		// once that profile loads again.
		return app, note(detectedProvider)
	}
	// Also update the session with the detected endpoint
	s.SetEndpoint(detectedProvider)
	if err := sm.Save(s); err != nil {
		log.Printf("Warning: Failed to save session with detected endpoint: %v", err)
	} else {
		tui.LogInfo(fmt.Sprintf("✓ Saved session with endpoint: %s", detectedProvider))
	}
	return app, ""
}

// registerChatOnlyTools adds the config-backed skills and collections search
// to Setup's registry. Before F2d they were registered ahead of the user's
// custom skills (~/.celeste/skills), so a custom skill with the same name
// won; keep that. At this point only a custom skill can hold one of these
// names (builtins never do, MCP tools are mcp__-prefixed), and custom skills
// are registered for all modes, so putting back what was replaced restores
// the old order exactly.
func registerChatOnlyTools(registry *tools.Registry, workspace string, cfg *config.Config) {
	before := map[string]tools.Tool{}
	for _, t := range registry.GetAll() {
		before[t.Name()] = t
	}
	builtin.RegisterConfigTools(registry, workspace, newBuiltinConfigAdapter(config.NewConfigLoader(cfg)))
	builtin.RegisterCollectionsTools(registry, cfg)
	if lore := builtin.NewPersonaLoreTool(workspace); lore != nil {
		registry.RegisterWithModes(lore, tools.ModeChat)
	}
	for name, t := range before {
		if cur, _ := registry.Get(name); cur != t {
			registry.Register(t)
		}
	}
}
