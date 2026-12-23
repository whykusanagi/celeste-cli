# Use Celeste with MCP

## Give another agent the project graph

Run these commands in the project you want the client to see. Inspect the
preview before choosing a client.

```sh
celeste index
celeste mcp install --workspace . --dry-run
celeste mcp install --workspace . --client claude-code
```

The installer records the absolute executable path and backs up configs
it edits. Restart the client after changing its configuration.

| Client | What to do |
| --- | --- |
| Claude Code, Claude Desktop, Cursor or Celeste | Choose `claude-code`, `claude-desktop`, `cursor` or `celeste-cli`. Fully quit and reopen desktop apps. |
| Codex | Run `celeste mcp install --client codex --workspace .` and add the printed TOML to `~/.codex/config.toml`. |
| Antigravity | Run `celeste mcp install --client agy --workspace .`. Review the printed command, run it in a POSIX shell or PowerShell and check `agy mcp list`. |

The default `all` target edits supported installed clients. Codex and
Antigravity require the manual steps above.

### Direct graph tools

These return index data without asking a chat model to summarize it.

| MCP tool | Purpose |
| --- | --- |
| `celeste_index` | Check status, update or rebuild with progress reports |
| `celeste_code_search` | Rank related symbols |
| `celeste_code_graph` | Follow callers, callees and references |
| `celeste_code_symbols` | List symbols in a file or package |
| `celeste_code_review` | Return structural findings as JSON |

Queries never update the graph implicitly. After an edit, call `celeste_index`
with `{"operation":"update"}`. Check freshness before drawing conclusions.

### Workspace boundaries

The client launches `celeste serve`. File tools operate in its workspace.
An explicit `--workspace` takes precedence. Without it, the server uses
the launch directory unless it is a home, filesystem root or sensitive
directory. In those cases it reports the fallback `~/celeste-workspace`.
For SSE bearer storage, see [client migration](MIGRATING-2.1.md).

## Connect Celeste to another server

Use `/mcp` in chat to connect, disconnect, reconnect, toggle or approve
a server. Inspect configuration without starting any servers with
`celeste mcp list`.

```sh
celeste mcp trust SERVER
celeste mcp untrust SERVER
```

Only enabled servers start automatically. A project server in `.mcp.json`
or `.celeste/mcp.json` also needs approval. Chat records approval or refusal
and asks again when the command, arguments, environment or URL change.
Agents, ACP and MCP chat use home-level configurations for discovery.

A server's read-only hints take effect only if you trust that server in a
home configuration such as `~/.celeste/mcp.json`, `~/.claude/mcp.json` or
`~/.cursor/mcp.json`. Review commands before granting trust. Tool names take
the form `mcp__SERVER__TOOL`. On a collision the first server in sorted order
keeps the name.

For Claude Code slash commands, see the optional
[celeste-for-claude companion](https://github.com/whykusanagi/celeste-for-claude).
