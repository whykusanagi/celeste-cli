# What Celeste CLI can do

The standard registry contains **49 built-in tools**. The active set depends on
the run mode, permissions, project index, provider and available context.
See [the tool reference](../README.md#-tool-system-49-tools) for details.

## Work in a repository

- Start `celeste chat` to edit, review a diff, stage screenshots or compare
  sessions. [Chat controls](WHATS-NEW-2.1.md) cover paste capture, queueing
  and recovery from a held draft.
- Use `/plan` for read-only planning. Inspect the proposed changes before
  approving a plan. [Optional language servers](DIAGNOSTICS.md) can report
  diagnostics after a successful edit.
- Use `/index` to verify the workspace and `/graph` to explore symbols.
  Release binaries include tree-sitter for TypeScript, PHP, Python, Rust, Java, C/C++ and Ruby.
  Source builds with `CGO_ENABLED=0` use a regex fallback. See [code graph](CODEGRAPH.md).
- Load [skills and custom commands](COMMANDS.md) on demand and search
  [worktree notes](MEMORY.md) with `recall_memory`.
- `web_fetch` reaches public addresses only, including redirects. For a trusted
  local docs server, set `"web_fetch_allow_private": true` or
  `CELESTE_WEB_FETCH_ALLOW_PRIVATE=1` before starting the session.
  Switching endpoints mid-session leaves this setting unchanged.

## Call Celeste from another client

- [Managed reviews](MANAGED-RUNS.md) expose JSONL results, status and resume.
  Checked single-file edits require the macOS sandbox.
- [ACP](ACP.md) integrates editors. Direct codegraph MCP tools return results
  without a chat-model round trip. Use `celeste_index`, `celeste_code_search`,
  `celeste_code_review`, `celeste_code_graph` and `celeste_code_symbols`.
- Run `celeste tui selfcheck --json` for offline interaction checks.

## Choose a model

**9 Chat Providers:** Sakana (default), Grok/xAI, OpenAI, Anthropic, Gemini,
Venice (tool support depends on the model), Vertex AI, OpenRouter and local
OpenAI-compatible servers. [Check model limits](LLM_PROVIDERS.md#model-discovery)
before relying on image input, tool calls or a specific output size.
