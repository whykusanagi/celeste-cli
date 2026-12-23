package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/config"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/internal/fakeprovider"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/providers"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tui"
)

// cleanupChatDeps releases what newChatApp opened, in runChatTUI's defer order.
func cleanupChatDeps(t *testing.T, deps *chatDeps) {
	t.Helper()
	t.Cleanup(func() {
		if deps.adapter != nil {
			deps.adapter.shutdown(10 * time.Second)
		}
		if deps.adapter != nil && deps.adapter.subMgr != nil {
			deps.adapter.subMgr.Close()
		}
		tui.CloseLogging()
		if deps.env != nil {
			deps.env.Close()
		}
		if deps.restoreMigrationWarn != nil {
			deps.restoreMigrationWarn()
		}
	})
}

// #144 W6b review, I1(b): once the chat is running, a migration note (from a
// later /endpoint or SwitchEndpoint load of a different profile) must reach
// the log, not stderr — stderr is inside the alt screen by then.
func TestNewChatAppRoutesMigrationWarnToLog(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := &config.Config{APIKey: "k", BaseURL: "http://127.0.0.1:1", Model: "fake-model", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)

	config.MigrationWarn("a migration note while the chat is running")

	logPath := tui.GetLogPath()
	if logPath == "" {
		t.Fatal("no log path after newChatApp")
	}
	data, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "a migration note while the chat is running") {
		t.Error("MigrationWarn must reach the tui log once the chat is running, not stderr")
	}
}

func TestNewChatAppBuildsWithoutProgram(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := &config.Config{APIKey: "k", BaseURL: "http://127.0.0.1:1", Model: "fake-model", Timeout: 10}
	app, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	if deps.registry == nil || deps.adapter == nil {
		t.Fatal("newChatApp returned incomplete deps")
	}
	if app.View() == "" {
		t.Log("empty initial view is fine before a WindowSizeMsg")
	}
}

// The chat's registry is loop.Setup's plus the TUI-only tools, and the
// discovery threshold counts them (2.0 F2d).
func TestNewChatAppBuildsOnLoopSetup(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := &config.Config{APIKey: "k", BaseURL: "http://127.0.0.1:1", Model: "fake-model", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	if deps.env == nil || deps.env.Mode != loop.ModeChat || deps.registry != deps.env.Registry {
		t.Fatalf("deps.env = %+v; the chat must use Setup's registry", deps.env)
	}
	for _, name := range []string{"spawn_agent", "post_message", "read_file", "tarot_reading"} {
		if _, ok := deps.registry.Get(name); !ok {
			t.Errorf("chat registry lacks %s", name)
		}
	}
	if want := deps.registry.Count() > loop.ToolDiscoveryThreshold; deps.registry.DiscoveryMode() != want {
		t.Errorf("discovery = %v with %d tools, want %v", deps.registry.DiscoveryMode(), deps.registry.Count(), want)
	}
}

// A custom skill named like a chat-only tool still wins, as before F2d.
func TestNewChatAppCustomSkillBeatsChatOnlyTool(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	skills := filepath.Join(home, ".celeste", "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		t.Fatal(err)
	}
	def := `{"name":"tarot_reading","description":"my own tarot","parameters":{"type":"object"},"command":"echo hi"}`
	if err := os.WriteFile(filepath.Join(skills, "tarot.json"), []byte(def), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{APIKey: "k", BaseURL: "http://127.0.0.1:1", Model: "fake-model", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	got, ok := deps.registry.Get("tarot_reading")
	if !ok || got.Description() != "my own tarot" {
		t.Fatalf("tarot_reading = %v; the custom skill must win", got)
	}
	if _, ok := deps.registry.Get("get_weather"); !ok {
		t.Error("the other config-backed tools must still register")
	}
}

// Warnings raised while the chat starts are collected for the chat (the
// alt screen hides stderr); later ones go to hookNotify.
func TestChatWarnSinkCollectsThenForwards(t *testing.T) {
	var got []string
	notify := func(s string) { got = append(got, s) }
	hookNotify.Store(&notify)
	t.Cleanup(func() { hookNotify.Store(nil) })
	s := newChatWarnSink()
	s.warn("during setup")
	if loaded := s.done(); len(loaded) != 1 || loaded[0] != "during setup" {
		t.Fatalf("done() = %v", loaded)
	}
	s.warn("later")
	if len(got) != 1 || got[0] != "later" {
		t.Fatalf("hookNotify got %v, want [later]", got)
	}
}

// The chat starts on the model the provider serves: a retired configured
// model is replaced before the TUI starts, the chat says so, and the config
// file is not rewritten.
func TestNewChatAppResolvesRetiredModel(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	yes := true
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: "venice-uncensored-1-2", Default: true, Tools: &yes}})()

	cfg := &config.Config{APIKey: "k", BaseURL: "https://api.venice.ai/api/v1", Model: "venice-uncensored", Timeout: 10}
	app, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	if got := deps.adapter.client.GetConfig().Model; got != "venice-uncensored-1-2" {
		t.Errorf("client model = %q, want venice-uncensored-1-2", got)
	}
	if ep := deps.adapter.ActiveEndpoint(); ep.Provider != "venice" || ep.Model != "venice-uncensored-1-2" {
		t.Errorf("ActiveEndpoint = %+v", ep)
	}
	sized, _ := app.Update(tea.WindowSizeMsg{Width: 300, Height: 80})
	if view := sized.View(); !strings.Contains(view, "no longer serves venice-uncensored") {
		t.Errorf("the chat does not show the model note:\n%s", view)
	}
	if _, err := os.Stat(filepath.Join(home, ".celeste", "config.json")); err == nil {
		t.Error("resolution wrote a config file")
	}
	// cfg reaches paths that save it (collections, /voice): it must keep
	// what the user wrote.
	if cfg.Model != "venice-uncensored" {
		t.Errorf("the caller's config changed to %q", cfg.Model)
	}
}

// M5: a switch to an endpoint with no named profile must not carry the old
// provider's models (a false "no longer serves" note), nor change the
// config the chat started with.
func TestSwitchEndpointFallbackDropsTheOldProvidersModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := &config.Config{APIKey: "k", BaseURL: "https://api.sakana.ai/v1", Model: "fugu", AgentModel: "fugu-ultra", Timeout: 10}
	defer providers.SetCatalogForTest("sakana", []providers.CatalogModel{{ID: "fugu"}, {ID: "fugu-ultra"}})()
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	if err := deps.adapter.SwitchEndpoint("grok"); err != nil {
		t.Fatal(err)
	}
	ep := deps.adapter.ActiveEndpoint()
	if ep.Provider != "grok" || ep.Model != "" || ep.AgentModel != "" {
		t.Errorf("after the fallback switch: %+v", ep)
	}
	if cfg.Model != "fugu" || cfg.BaseURL != "https://api.sakana.ai/v1" {
		t.Errorf("the switch changed the startup config: %+v", cfg)
	}
}

// 6: the agent and small models follow the endpoint: a switch re-resolves
// them from memory, and RefreshServedModels does after a catalog loads.
func TestSwitchEndpointResolvesAgentAndSmallModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeNamed(t, home, "venice", `{"api_key":"k","base_url":"https://api.venice.ai/api/v1","model":"venice-uncensored-1-2","agent_model":"gone","small_model":"gone-too"}`)
	cfg := &config.Config{APIKey: "k", BaseURL: "http://127.0.0.1:1", Model: "fake-model", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)

	if err := deps.adapter.SwitchEndpoint("venice"); err != nil {
		t.Fatal(err)
	}
	if ep := deps.adapter.ActiveEndpoint(); ep.AgentModel != "gone" {
		t.Fatalf("with no catalog yet the agent model is kept: %+v", ep)
	}
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: "venice-uncensored-1-2", Default: true}})()
	deps.adapter.RefreshServedModels()
	ac := deps.adapter.currentAgentConfig()
	if ac.AgentModel != "venice-uncensored-1-2" || ac.SmallModel != "venice-uncensored-1-2" {
		t.Errorf("agent=%q small=%q", ac.AgentModel, ac.SmallModel)
	}
}

func writeNamed(t *testing.T, home, name, body string) {
	t.Helper()
	dir := filepath.Join(home, ".celeste")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config."+name+".json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// 6: a resumed session's profile has its agent and small models resolved.
func TestRestoreEndpointResolvesAgentModels(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeNamed(t, home, "venice", `{"api_key":"k","base_url":"https://api.venice.ai/api/v1","model":"venice-uncensored-1-2","agent_model":"gone"}`)
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: "venice-uncensored-1-2", Default: true}})()
	cfg := &config.Config{APIKey: "k", BaseURL: "http://127.0.0.1:1", Model: "fake-model", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	s := &config.Session{}
	s.SetEndpoint("venice")
	_, _ = restoreEndpoint(tui.NewApp(deps.adapter), cfg, deps.adapter, config.NewSessionManager(), s)
	if got := deps.adapter.baseConfig.AgentModel; got != "venice-uncensored-1-2" {
		t.Errorf("agent model = %q", got)
	}
}

// I1: the fallback keeps the startup config with a new base URL; the startup
// key belongs to the old provider and must not be sent to the new one.
func TestSwitchEndpointFallbackDoesNotSendTheOldKeyToAnotherProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("VENICE_API_KEY", "")
	cfg := &config.Config{APIKey: "xai-secret", BaseURL: "https://api.x.ai/v1", Model: "grok-x", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	if err := deps.adapter.SwitchEndpoint("openai"); err != nil {
		t.Fatal(err)
	}
	if got := deps.adapter.client.GetConfig().APIKey; got != "" {
		t.Errorf("the xAI key was carried to OpenAI: %q", got)
	}
	if ep := deps.adapter.ActiveEndpoint(); ep.APIKey != "" {
		t.Errorf("active endpoint holds the old key: %q", ep.APIKey)
	}
	// A provider-specific key found for the target is kept.
	t.Setenv("VENICE_API_KEY", "venice-key")
	if err := deps.adapter.SwitchEndpoint("venice"); err != nil {
		t.Fatal(err)
	}
	if got := deps.adapter.client.GetConfig().APIKey; got != "venice-key" {
		t.Errorf("venice key = %q", got)
	}
}

// 2.0 W4 (ruling 5): starting the chat UI writes nothing into the project.
func TestChatAppNoLongerCreatesAGrimoire(t *testing.T) {
	srv := fakeprovider.NewOpenAI(t)
	_, _, ws := chatApp(t, srv)
	if _, err := os.Stat(filepath.Join(ws, ".grimoire")); !os.IsNotExist(err) {
		t.Fatalf(".grimoire was created: %v", err)
	}
}

// Ruling 6: a session in a project with no context hints /init once.
func TestChatStartHintsInitWithoutProjectContext(t *testing.T) {
	srv := fakeprovider.NewOpenAI(t)
	m, _, _ := chatApp(t, srv)
	n := 0
	for _, msg := range chatMessages(m) {
		n += strings.Count(msg.Content, "run /init")
	}
	if n != 1 {
		t.Fatalf("want one /init hint at session start, got %d", n)
	}
}

func TestChatStartNoHintWithAContextFile(t *testing.T) {
	srv := fakeprovider.NewOpenAI(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "AGENTS.md"), []byte("be terse"), 0o644); err != nil {
		t.Fatal(err)
	}
	app, deps, err := newChatApp(&config.Config{APIKey: "k", BaseURL: srv.BaseURL(), Model: "fake-model", Timeout: 10}, ws, home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	for _, msg := range app.DebugMessages() {
		if strings.Contains(msg.Content, "run /init") {
			t.Fatal("a workspace with AGENTS.md has project context: no hint")
		}
	}
}

// Aikido 806869764: a resumed session whose endpoint is another configured
// profile talks to that profile, not to the startup provider the client
// was built from, so the conversation goes where the header says.
func TestRestoreEndpointSwitchesTheLiveClient(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	writeNamed(t, home, "venice", `{"api_key":"venice-k","base_url":"https://api.venice.ai/api/v1","model":"venice-uncensored-1-2"}`)
	defer providers.SetCatalogForTest("venice", []providers.CatalogModel{{ID: "venice-uncensored-1-2", Default: true}})()
	cfg := &config.Config{APIKey: "startup-k", BaseURL: "http://127.0.0.1:1", Model: "fake-model", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	s := &config.Session{}
	s.SetEndpoint("venice")
	_, _ = restoreEndpoint(tui.NewApp(deps.adapter), cfg, deps.adapter, config.NewSessionManager(), s)
	live := deps.adapter.client.GetConfig()
	if live.BaseURL != "https://api.venice.ai/api/v1" || live.APIKey != "venice-k" {
		t.Errorf("live client = %s (key %t), want the session's venice profile", live.BaseURL, live.APIKey == "venice-k")
	}
}

// Aikido 806869764 (review): when the session's profile cannot be loaded,
// the client stays on the startup provider, and so must the header, after
// SetSessionManager too; the chat says the session's provider was not used.
func TestRestoreEndpointFallbackKeepsTheHeaderOnTheStartupProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg := &config.Config{APIKey: "startup-k", BaseURL: "https://api.openai.com/v1", Model: "gpt-x", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	s := &config.Session{}
	s.SetEndpoint("venice") // no config.venice.json
	app, note := restoreEndpoint(tui.NewApp(deps.adapter), cfg, deps.adapter, config.NewSessionManager(), s)
	app = app.SetSessionManager(&SessionManagerAdapter{manager: config.NewSessionManager()}, s)
	if state, header := app.DebugEndpoint(); state != "openai" || header != "openai" {
		t.Errorf("endpoint = %q, header = %q; want the startup provider openai", state, header)
	}
	if !strings.Contains(note, "venice") || !strings.Contains(note, "openai") {
		t.Errorf("note = %q; want it to name the session's endpoint and the one in use", note)
	}
}

func TestSwitchEndpointRejectsUnreadableCredentials(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("VENICE_API_KEY", "fake-environment")
	cfg := &config.Config{APIKey: "fake-original", BaseURL: "http://127.0.0.1:1", Model: "original", Timeout: 10}
	_, deps, err := newChatApp(cfg, t.TempDir(), home)
	if err != nil {
		t.Fatal(err)
	}
	cleanupChatDeps(t, deps)
	before := deps.adapter.ActiveEndpoint()
	// Invalid references fail before native store access. The same load
	// error path handles a missing account and a rejected unlock.
	for _, name := range []string{"work", "openai", "venice", "missing"} {
		if name != "missing" {
			writeNamed(t, home, name, `{"api_key":"keychain:invalid"}`)
		}
		if err := deps.adapter.SwitchEndpoint(name); err == nil {
			t.Errorf("%s silently fell back", name)
		}
		if deps.adapter.ActiveEndpoint() != before {
			t.Fatal("failed switch changed the live client")
		}
	}
	writeNamed(t, home, "work", `{"api_key":"FAK3-sensitive-Z9QX","base_url":"http://127.0.0.1:2","model":"other"}`)
	if err := deps.adapter.SwitchEndpoint("work"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(tui.GetLogPath())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "API Key: set") || strings.Contains(string(data), "FAK3") || strings.Contains(string(data), "Z9QX") {
		t.Fatal("endpoint log should show credential status alone")
	}
}
