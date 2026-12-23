# Built-in tools

Celeste registers **49 built-in tools** in a fully configured chat.
Of those, 42 are always on in the standard registry. A further 6
code-graph tools require a project index. Collections search needs an
active collection.

Chat offers all 49 when the workspace, model and settings allow them.
Agent runs offer 25 built-ins. `celeste message` sends no tools.
[Managed reviews](MANAGED-RUNS.md) have a restricted read-only set.
For small context windows, `find_tools` loads more definitions on demand.

## Files and commands

| Tool | Description |
|------|-------------|
| **bash** | Execute shell commands in the workspace |
| **read_file** | Read file contents |
| **write_file** | Write files with snapshot backup |
| **patch_file** | Apply targeted edits to files |
| **splice_file** | Move lines between files using anchors or line numbers |
| **list_files** | List directory contents with glob patterns |
| **search** | Search file contents with regex |
| **git_status** | Show working tree status |
| **git_log** | Show commit history |
| **recall_tool_result** | Restore a tool result that context compaction pruned from the conversation |

## Code graph

| Tool | Description |
|------|-------------|
| **code_search** | Rank indexed symbols using MinHash and BM25 |
| **code_review** | Find stubs, lazy redirects, placeholders, TODOs, swallowed errors and hardcoded values |
| **code_graph** | Query symbol relationships and call chains |
| **code_symbols** | List symbols in a file or package |
| **code_impact** | Find callers affected by a changed symbol |
| **code_snapshot** | Save and diff graph state to track what changed between sessions |

Graph quality depends on scope and freshness. See [indexing](CODEGRAPH.md)
and [direct MCP access](MCP.md). To check a change, start with `code_impact`,
then read the proposed callers and run their tests.

## Delegation

`spawn_agent` starts a worker. `post_message` sends a message to a named
worker. Use `/agents` to inspect progress. The [subagent guide](SUBAGENTS.md)
covers roles, dependencies, isolation and cleanup.

## Media

Venice tool support depends on the model. With an authorized account,
check the active mode and image model before generating or upscaling.
These actions can incur provider charges.

```text
image: a rainy street at dusk
upscale: ~/Pictures/street.png
```

Image input is a separate chat feature. Use `/attach` for a screenshot
you want Celeste to inspect. See [chat commands](CLI.md#chat-commands).

## Additional services

| Skill | Description | Dependencies |
|-------|-------------|--------------|
| **Tarot Reading** | Three-card or Celtic Cross spreads | Tarot API (requires auth token) |
| **Content Generation** | Platform-specific templates (Twitter/TikTok/YouTube/Discord) | None (LLM-powered) |
| **Image Generation** | Venice.ai image creation | Venice.ai API key |
| **Weather** | Current conditions and forecasts | wttr.in API (free, no key) |
| **Currency Converter** | Real-time exchange rates | ExchangeRate-API (free) |
| **Twitch Live Check** | Check if streamers are online | Twitch API (client ID required) |
| **YouTube Videos** | Get recent uploads from channels | YouTube Data API (key required) |

## Utilities

| Skill | Description | Dependencies |
|-------|-------------|--------------|
| **Unit Converter** | Length, weight, temperature, volume | None (local calculations) |
| **Timezone Converter** | Convert times between zones | None (local calculations) |
| **Hash Generator** | MD5, SHA256, SHA512 | None (crypto/sha256) |
| **Base64 Encode** | Encode text to base64 | None (encoding/base64) |
| **Base64 Decode** | Decode base64 to text | None (encoding/base64) |
| **UUID Generator** | Generate random UUIDs (v4) | None (google/uuid) |
| **Password Generator** | Secure random passwords (customizable) | None (crypto/rand) |
| **QR Code Generator** | Create QR codes from text/URLs | None (skip2/go-qrcode) |

## Productivity

| Skill | Description | Dependencies |
|-------|-------------|--------------|
| **Set Reminder** | Create reminders with timestamps | Local storage (~/.celeste/reminders.json) |
| **List Reminders** | View all active reminders | Local storage |
| **Save Note** | Store notes by name | Local storage (~/.celeste/notes.json) |
| **Get Note** | Retrieve saved notes | Local storage |
| **List Notes** | View all saved note names | Local storage |

## Add or restrict tools

- Use `celeste skills --list` and `celeste skills --info NAME` to inspect the
  current setup. See [skills and custom commands](COMMANDS.md) for precedence.
- Set per-tool allow, deny and prompt rules in [permissions](PERMISSIONS.md).
  `/confirm` asks the model to show a proposed action. Execution policy
  still controls whether the tool runs.
- Review [hooks](HOOKS.md) and [sandbox settings](SANDBOX.md) before
  permitting project commands. [Language servers](DIAGNOSTICS.md) are opt-in.
- See [IPFS](IPFS_SETUP.md), [Alchemy](ALCHEMY_SETUP.md) and
  [wallet monitoring](BLOCKCHAIN_MONITORING.md) for service setup.
