// cmd/celeste/tools/mcp/manager.go
package mcp

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
)

// ServerInfo contains health/status information for a connected MCP server.
type ServerInfo struct {
	Name      string
	Transport string
	Connected bool
	ToolCount int
}

// Manager handles the lifecycle of all MCP server connections.
// It loads configuration, connects to servers, discovers tools,
// and registers them in the tool registry.
type Manager struct {
	configPath  string
	configPaths []string // multi-source discovery paths; if set, Start uses LoadMerged
	registry    *tools.Registry
	clients     map[string]*Client
	toolCounts  map[string]int
	transports  map[string]string
	toolNames   map[string][]string        // per-server registered tool names, for exact Disconnect
	origins     map[string]string          // per-server config file (ServerConfig.Origin), for RegisterGlobalInto
	home        string                     // the user's home: its configs alone may set "trusted"
	connecting  map[string]*connectAttempt // servers with a connectClient in flight
	skipped     []error                    // workspace configs the last load skipped (they did not parse)
	admit       func(name string, cfg ServerConfig) bool
	mu          sync.Mutex
}

// NewManager creates a new MCP Manager.
// configPath is the path to the MCP configuration file (e.g., ~/.celeste/mcp.json).
// registry is the tool registry where discovered MCP tools will be registered.
func NewManager(configPath string, registry *tools.Registry) *Manager {
	return &Manager{
		configPath: configPath,
		registry:   registry,
		clients:    make(map[string]*Client),
		toolCounts: make(map[string]int),
		transports: make(map[string]string),
		toolNames:  make(map[string][]string),
		origins:    make(map[string]string),
		home:       userHome(),
		connecting: make(map[string]*connectAttempt),
	}
}

func userHome() string {
	h, _ := os.UserHomeDir()
	return h
}

// trusts reports whether cfg's "trusted": true is honoured: only when it
// came from one of the home-level configs (GlobalConfigPaths). A server of
// unknown origin, or from a workspace's .mcp.json or .celeste/mcp.json,
// cannot vouch for itself (2.0 W4).
func (m *Manager) trusts(cfg ServerConfig) bool {
	if !cfg.Trusted || cfg.Origin == "" || m.home == "" {
		return false
	}
	return isGlobalConfig(m.home, cfg.Origin)
}

// isGlobalConfig reports whether path is one of home's GlobalConfigPaths.
func isGlobalConfig(home, path string) bool {
	for _, p := range GlobalConfigPaths(home) {
		if filepath.Clean(p) == filepath.Clean(path) {
			return true
		}
	}
	return false
}

// NewManagerMulti creates a Manager that merges MCP config from multiple
// discovered paths (see DiscoverConfigPaths / LoadMerged) instead of a single
// file. Lower-index paths are overridden by higher-index paths on name clash.
func NewManagerMulti(paths []string, registry *tools.Registry) *Manager {
	m := NewManager("", registry)
	m.configPaths = paths
	return m
}

// SetAdmit makes Start skip an enabled server admit refuses (a workspace
// server nobody approved). Connect is unaffected: the /mcp panel connects
// a server only when the person asks. Call it before Start.
func (m *Manager) SetAdmit(admit func(name string, cfg ServerConfig) bool) {
	m.admit = admit
}

// Start loads the MCP configuration, connects to all configured servers,
// discovers their tools, and registers them in the tool registry.
// If the config file does not exist, it returns nil (no MCP configured).
// If a server fails to connect, it logs a warning and continues with others.
func (m *Manager) Start(ctx context.Context) error {
	cfg, err := m.loadConfig()
	if err != nil {
		return fmt.Errorf("load MCP config: %w", err)
	}

	totalTools := 0
	connectedServers := 0

	for _, name := range startOrder(cfg.Servers) {
		if m.admit != nil && !m.admit(name, cfg.Servers[name]) {
			continue
		}
		if err := m.Connect(ctx, name, cfg.Servers[name]); err != nil {
			log.Printf("[mcp] warning: %v", err)
			continue
		}
		m.mu.Lock()
		totalTools += m.toolCounts[name]
		m.mu.Unlock()
		connectedServers++
	}

	if connectedServers > 0 {
		log.Printf("[mcp] connected to %d server(s), %d tool(s) discovered", connectedServers, totalTools)
	}

	// The other configs' servers started; say which workspace configs were
	// skipped.
	m.mu.Lock()
	skipped := m.skipped
	m.mu.Unlock()
	if len(skipped) > 0 {
		return errors.Join(skipped...)
	}
	return nil
}

// startOrder returns the enabled servers' names, sorted. Connecting in a
// fixed order means the server whose name sorts first keeps a tool name two
// servers sanitize to (e.g. "a.b" and "a_b") on every launch. Servers not
// explicitly enabled are skipped before any process is spawned or connection
// opened, so they cost nothing at startup.
func startOrder(servers map[string]ServerConfig) []string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		if servers[name].Enabled {
			names = append(names, name)
		}
	}
	return names
}

// loadConfig reads the manager's config: the merged discovery paths, or
// the single configPath with each server's Origin set to it (so trust and
// RegisterGlobalInto know where it came from).
func (m *Manager) loadConfig() (*MCPConfig, error) {
	if len(m.configPaths) > 0 {
		cfg, skipped, err := LoadMergedLenient(m.configPaths, m.home)
		if err != nil {
			return nil, err
		}
		m.mu.Lock()
		m.skipped = skipped
		m.mu.Unlock()
		return cfg, nil
	}
	cfg, err := LoadConfig(m.configPath)
	if err != nil {
		return nil, err
	}
	if m.configPath != "" {
		for name, sc := range cfg.Servers {
			sc.Origin = m.configPath
			cfg.Servers[name] = sc
		}
	}
	return cfg, nil
}

// connectAttempt is one connectClient in flight. Disconnect and Stop revoke
// it: its context is cancelled, and when it finishes it installs nothing
// (Aikido 806869778).
type connectAttempt struct {
	cancel  context.CancelFunc
	revoked bool          // guarded by Manager.mu
	done    chan struct{} // closed once the attempt has ended and given up its slot
}

// testHookConnectEnding, when set, runs as a connect ends, before it gives
// up its in-flight slot. Tests only.
var testHookConnectEnding func()

// testHookNewTransport, when set, replaces createTransport. Tests only.
var testHookNewTransport func(cfg ServerConfig) (Transport, error)

// revokeLocked revokes name's connect in flight, if any. m.mu must be held.
func (m *Manager) revokeLocked(name string) {
	if a := m.connecting[name]; a != nil {
		a.revoked = true
		if a.cancel != nil {
			a.cancel()
		}
	}
}

// connectClient initializes an already-built client, discovers + registers its
// tools, and records bookkeeping. The caller holds no lock; connectClient locks
// only while mutating manager maps. trusted honours the tools' readOnlyHint.
func (m *Manager) connectClient(ctx context.Context, name string, client *Client, transport string, trusted bool) error {
	attempt, ctx, err := m.reserveConnect(ctx, name)
	if err != nil {
		client.Close()
		return err
	}
	defer m.endConnect(name, attempt)
	return m.installClient(ctx, attempt, name, client, transport, trusted, "")
}

// reserveConnect takes name's in-flight connect slot, which Disconnect and
// Stop revoke, and returns the attempt with its cancellable context. The
// caller must endConnect it.
//
// One connect per server at a time: a second one racing it would register
// nothing (Add refuses the names the first holds) yet replace its client,
// leaving tools Disconnect never removes.
//
// A connect that Disconnect or Stop revoked is ending: wait for it (it has
// dropped its tools by then) instead of refusing, so a server switched off
// and straight back on reconnects.
func (m *Manager) reserveConnect(ctx context.Context, name string) (*connectAttempt, context.Context, error) {
	m.mu.Lock()
	for {
		if err := ctx.Err(); err != nil {
			m.mu.Unlock()
			return nil, nil, err
		}
		_, live := m.clients[name]
		prev := m.connecting[name]
		if live || (prev != nil && !prev.revoked) {
			m.mu.Unlock()
			return nil, nil, fmt.Errorf("connect %q: already connected or connecting", name)
		}
		if prev == nil {
			break
		}
		m.mu.Unlock()
		select {
		case <-prev.done:
		case <-ctx.Done():
			return nil, nil, fmt.Errorf("connect %q: %w", name, ctx.Err())
		}
		m.mu.Lock()
	}
	ctx, cancel := context.WithCancel(ctx)
	attempt := &connectAttempt{cancel: cancel, done: make(chan struct{})}
	m.connecting[name] = attempt
	m.mu.Unlock()
	return attempt, ctx, nil
}

// endConnect gives up the slot reserveConnect took.
func (m *Manager) endConnect(name string, attempt *connectAttempt) {
	attempt.cancel()
	if testHookConnectEnding != nil {
		testHookConnectEnding()
	}
	m.mu.Lock()
	if m.connecting[name] == attempt {
		delete(m.connecting, name)
	}
	m.mu.Unlock()
	close(attempt.done)
}

// installClient initializes client, registers its tools and installs it,
// unless attempt was revoked meanwhile: then it closes the client and
// removes the tools it registered. origin is the config file, if known.
func (m *Manager) installClient(ctx context.Context, attempt *connectAttempt, name string, client *Client, transport string, trusted bool, origin string) error {
	if err := client.Initialize(ctx); err != nil {
		client.Close()
		return fmt.Errorf("initialize %q: %w", name, err)
	}
	names, err := discoverAndRegister(ctx, client, m.registry, name, m.liveClient, trusted)
	if err != nil {
		client.Close()
		return err
	}

	m.mu.Lock()
	if attempt.revoked {
		// Disconnect or Stop ran while this connect was in flight: it
		// wins, so drop the tools this connect registered and its client.
		m.mu.Unlock()
		for _, tn := range names {
			m.registry.Unregister(tn)
		}
		client.Close()
		return fmt.Errorf("connect %q: disconnected while connecting", name)
	}
	defer m.mu.Unlock()
	m.clients[name] = client
	m.toolCounts[name] = len(names)
	m.transports[name] = transport
	m.toolNames[name] = names
	if origin != "" {
		m.origins[name] = origin
	}
	return nil
}

// Connect builds a transport from cfg, connects, and registers the server's
// tools at runtime. Safe to call after Start (lazy connect). A server that is
// already connected is a no-op. The connect is in flight, and a Disconnect
// or Stop revokes it, from before the transport is built (Aikido review of
// #424).
func (m *Manager) Connect(ctx context.Context, name string, cfg ServerConfig) error {
	m.mu.Lock()
	_, already := m.clients[name]
	m.mu.Unlock()
	if already {
		return nil
	}
	attempt, ctx, err := m.reserveConnect(ctx, name)
	if err != nil {
		return err
	}
	defer m.endConnect(name, attempt)
	transport, err := m.createTransport(cfg)
	if err != nil {
		return fmt.Errorf("create transport for %q: %w", name, err)
	}
	client := NewClient(transport, "celeste", "1.0")
	m.mu.Lock()
	revoked := attempt.revoked
	m.mu.Unlock()
	if revoked {
		client.Close()
		return fmt.Errorf("connect %q: disconnected while connecting", name)
	}
	return m.installClient(ctx, attempt, name, client, cfg.Transport, m.trusts(cfg), cfg.Origin)
}

// liveClient is the server's current client, if it is connected. A tool
// the manager registered calls through it, so a copy of the tool held by a
// nested run's registry follows a reconnect (2.0 F2e).
func (m *Manager) liveClient(name string) (*Client, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.clients[name]
	return c, ok
}

// IsConnected reports whether a server currently has a live client.
func (m *Manager) IsConnected(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.clients[name]
	return ok
}

// Disconnect closes a server's client and removes exactly the tools it added.
// No-op if the server is not connected.
func (m *Manager) Disconnect(name string) error {
	m.mu.Lock()
	client, ok := m.clients[name]
	names := m.toolNames[name]
	if !ok {
		// Not connected yet: a connect in flight must not finish after this
		// (Aikido 806869778).
		m.revokeLocked(name)
		m.mu.Unlock()
		return nil
	}
	delete(m.clients, name)
	delete(m.toolCounts, name)
	delete(m.transports, name)
	delete(m.toolNames, name)
	delete(m.origins, name)
	m.mu.Unlock()

	for _, tn := range names {
		m.registry.Unregister(tn)
	}
	return client.Close()
}

// RegisterInto registers every connected server's tools in dst, hidden until
// find_tools activates them (as discoverAndRegister does), and returns how
// many it added. A nested run's registry uses it to share this manager's
// clients instead of starting its own servers. Tools a server adds later are
// not mirrored; the nested registry is a snapshot.
func (m *Manager) RegisterInto(dst *tools.Registry) int {
	return m.registerInto(dst, func(string) bool { return true })
}

// RegisterGlobalInto is RegisterInto for a non-interactive run nested under
// the chat (2.0 F2e): only servers configured in one of home's global files
// (GlobalConfigPaths) are mirrored. A server from the workspace's
// .mcp.json or .celeste/mcp.json, or of unknown origin, stays the chat's:
// non-interactive runs never run a repo's MCP servers.
func (m *Manager) RegisterGlobalInto(dst *tools.Registry, home string) int {
	global := map[string]bool{}
	for _, p := range GlobalConfigPaths(home) {
		global[filepath.Clean(p)] = true
	}
	m.mu.Lock()
	origins := make(map[string]string, len(m.origins))
	for name, o := range m.origins {
		origins[name] = o
	}
	m.mu.Unlock()
	return m.registerInto(dst, func(server string) bool {
		o := origins[server]
		return o != "" && global[filepath.Clean(o)]
	})
}

func (m *Manager) registerInto(dst *tools.Registry, keep func(server string) bool) int {
	m.mu.Lock()
	var names []string
	for server, ns := range m.toolNames {
		if keep(server) {
			names = append(names, ns...)
		}
	}
	m.mu.Unlock()
	n := 0
	for _, name := range names {
		if t, ok := m.registry.Get(name); ok {
			// Add, never Register: a name dst already holds stays its own.
			if err := dst.Add(t); err != nil {
				log.Printf("[mcp] %v", err)
				continue
			}
			dst.SetHidden(name, true)
			n++
		}
	}
	return n
}

// createTransport creates the appropriate Transport based on server configuration.
func (m *Manager) createTransport(cfg ServerConfig) (Transport, error) {
	if testHookNewTransport != nil {
		return testHookNewTransport(cfg)
	}
	switch cfg.Transport {
	case "sse":
		if cfg.URL == "" {
			return nil, fmt.Errorf("SSE transport requires a URL")
		}
		return NewSSETransport(cfg.URL)
	case "stdio", "":
		if cfg.Command == "" {
			return nil, fmt.Errorf("stdio transport requires a command")
		}
		return newStdioTransport(cfg.Dir, cfg.Command, cfg.Args, cfg.Env)
	case "http":
		if cfg.URL == "" {
			return nil, fmt.Errorf("HTTP transport requires a URL")
		}
		tr, err := NewHTTPTransport(cfg.URL)
		if err != nil {
			return nil, err
		}
		tr.SetProtocolVersion(preferredProtocolVersion)
		return tr, nil
	default:
		return nil, fmt.Errorf("unknown transport type: %q", cfg.Transport)
	}
}

// Stop gracefully disconnects from all MCP servers.
func (m *Manager) Stop() error {
	m.mu.Lock()

	// Connects still in flight install nothing (Aikido 806869778).
	pending := make([]<-chan struct{}, 0, len(m.connecting))
	for name, attempt := range m.connecting {
		pending = append(pending, attempt.done)
		m.revokeLocked(name)
	}

	for name, client := range m.clients {
		if err := client.Close(); err != nil {
			log.Printf("[mcp] warning: error closing server %q: %v", name, err)
		}
	}

	m.clients = make(map[string]*Client)
	m.toolCounts = make(map[string]int)
	m.transports = make(map[string]string)
	// Closed servers' tools are no longer mirrored into nested runs.
	m.toolNames = make(map[string][]string)
	m.origins = make(map[string]string)
	m.mu.Unlock()

	// Cancellation may return to the editor before a partially initialized
	// stdio child finishes its close grace. Wait for the revoked transports
	// before exiting. endConnect needs the manager lock to signal completion.
	// One deadline covers all connects, including a stalled transport.
	if len(pending) > 0 {
		deadline := time.NewTimer(2*stdioCloseGrace + time.Second)
		defer deadline.Stop()
		for _, done := range pending {
			select {
			case <-done:
			case <-deadline.C:
				return errors.New("timed out closing pending MCP connections")
			}
		}
	}
	return nil
}

// ServerStatus returns health information for all connected MCP servers.
func (m *Manager) ServerStatus() []ServerInfo {
	m.mu.Lock()
	defer m.mu.Unlock()

	var infos []ServerInfo
	for name, client := range m.clients {
		_ = client // client is stored to confirm connection
		infos = append(infos, ServerInfo{
			Name:      name,
			Transport: m.transports[name],
			Connected: true,
			ToolCount: m.toolCounts[name],
		})
	}
	return infos
}

// ApprovedServers freezes the same enabled, admitted config Start uses,
// without opening any transports. The session keeps this map private.
func (m *Manager) ApprovedServers() (map[string]ServerConfig, error) {
	cfg, err := m.loadConfig()
	if err != nil {
		return nil, err
	}
	servers := make(map[string]ServerConfig)
	for _, name := range startOrder(cfg.Servers) {
		sc := cfg.Servers[name]
		if m.admit == nil || m.admit(name, sc) {
			servers[name] = sc
		}
	}
	return servers, nil
}

func (m *Manager) ConnectedTools(name string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.toolNames[name]...)
}
