package acp

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/loop"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/builtin"
	"github.com/whykusanagi/celeste-cli/v2/cmd/celeste/tools/mcp"
)

// A separate tool and immutable list for each Env keep auth, cwd, trust
// and cancellation scoped to the session that requested discovery.
type openMCP struct {
	builtin.BaseTool
	env     *loop.Env
	servers map[string]mcp.ServerConfig
}

func (a *Agent) prepareMCP(sid, cwd string, env *loop.Env, editor []McpServer) {
	servers, err := env.MCP.ApprovedServers()
	if err != nil {
		a.logf("acp: session %s: cannot read global MCP config", sid)
		return
	}
	for _, srv := range editor {
		if srv.Type != "" && srv.Type != "stdio" || srv.Name == "" || srv.Command == "" {
			continue
		}
		if _, exists := servers[srv.Name]; exists {
			a.logf("acp: session %s: MCP server %q is already configured globally; the editor's entry is ignored", sid, srv.Name)
			continue
		}
		vars := map[string]string{}
		for _, v := range srv.Env {
			vars[v.Name] = v.Value
		}
		servers[srv.Name] = mcp.ServerConfig{Enabled: true, Transport: "stdio", Command: srv.Command, Args: srv.Args, Env: vars, Dir: cwd}
	}
	if len(servers) == 0 {
		return
	}
	names := slices.Sorted(maps.Keys(servers))
	schema, _ := json.Marshal(map[string]any{"type": "object", "properties": map[string]any{"server": map[string]any{"type": "string", "enum": names}}, "required": []string{"server"}, "additionalProperties": false})
	op := &openMCP{BaseTool: builtin.BaseTool{ToolName: "open_mcp", ToolDescription: "Connect a configured MCP server on demand and discover its tools. Choose its exact name from server.", ToolParameters: schema, RequiredFields: []string{"server"}, Interrupt: tools.InterruptCancel, ExecTimeout: mcpConnectTimeout}, env: env, servers: servers}
	if err := env.Registry.Add(op, tools.ModeChat); err != nil {
		a.logf("acp: session %s: MCP discovery tool already registered", sid)
	}
}

func (op *openMCP) Execute(ctx context.Context, in map[string]any, _ chan<- tools.ProgressEvent) (tools.ToolResult, error) {
	name, _ := in["server"].(string)
	cfg, ok := op.servers[name]
	if !ok {
		return tools.ToolResult{Error: true, Content: "Unknown MCP server in this session."}, nil
	}
	if err := ctx.Err(); err != nil {
		return tools.ToolResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, mcpConnectTimeout)
	defer cancel()
	if err := op.env.MCP.Connect(ctx, name, cfg); err != nil {
		if ctx.Err() != nil {
			return tools.ToolResult{}, ctx.Err()
		}
		return tools.ToolResult{Error: true, Content: "Could not connect to the configured MCP server."}, nil
	}
	op.env.RefreshDiscovery()
	names := op.env.MCP.ConnectedTools(name)
	slices.Sort(names)
	if len(names) > 64 {
		names = names[:64]
	}
	return tools.ToolResult{Content: "Connected. Tools (up to 64 shown): " + strings.Join(names, ", ") + ". Use find_tools to activate hidden tools."}, nil
}
