<div align="center">

<img src="https://s3.whykusanagi.xyz/optimized_assets/hypnosis_expression_trans_ghub.png" alt="Celeste character portrait" width="210"/>

# Celeste CLI

**Explore a codebase, review changes and run coding tasks from your terminal.**

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go)](https://golang.org/)
[![License](https://img.shields.io/badge/License-MIT-purple)](LICENSE)
[![TUI Framework](https://img.shields.io/badge/TUI-Bubble%20Tea-d94f90)](https://github.com/charmbracelet/bubbletea)

[Install](#install) · [First run](#first-run) · [Code graph](#trace-a-change) · [Automation](#automate-a-review) · [Guides](docs/README.md)

<sub>Artwork by <a href="https://x.com/ikawasa23">いかわさ (ikawasa23)</a></sub>

</div>

Celeste is a coding assistant written in Go. Work with her in terminal chat,
request a read-only review from a script, or let another agent query your
project's code graph through the Model Context Protocol (MCP).

> **Upgrading from 2.0?** Back up `~/.celeste/` first. Even `celeste config --show`
> can move credentials into the OS store. Version 2.0 needs the original files
> if you roll back. [Migration guide](docs/MIGRATING-2.1.md) · [From 1.x](MIGRATING-2.0.md) · [What changed](docs/WHATS-NEW-2.1.md)

## Install

[Download a signed build](https://github.com/whykusanagi/celeste-cli/releases/latest)
for macOS, Linux or Windows and [verify it](VERIFY.md). With Go 1.26 or later
and your Go binary directory on `PATH`, you can also run

```sh
go install github.com/whykusanagi/celeste-cli/v2/cmd/celeste@latest
celeste update
celeste persona verify
```

On first use, the Go build downloads and verifies the official binary.
`celeste update` does this explicitly. Check for updates with
`celeste update --check` or set `CELESTE_NO_AUTO_UPGRADE=1` to keep the Go build.

<details>
<summary>Build from a checkout</summary>

### Build from source

```sh
git clone https://github.com/whykusanagi/celeste-cli.git
cd celeste-cli
make install
export PATH="$HOME/.local/bin:$PATH"
celeste version
```

A checkout uses the public persona. Use `make install` on macOS so the
binary is re-signed. Release builds include tree-sitter for
TypeScript, PHP, Python, Rust, Java, C/C++ and Ruby.

Set `CGO_ENABLED=0` for regex parsing. Go can also disable CGo when you
cross-compile or when `CC` is unset and no default compiler is available.
Explicit `CGO_ENABLED=1` requires a working C compiler.

</details>

## First run

Open your project and choose a provider. If it requires a key, enter it at
the hidden prompt to keep it out of shell history.

**Sakana AI (default)** uses Fugu.

```sh
celeste config --set-key-stdin
celeste chat
```

<details>
<summary>Use another provider or a local model</summary>

For a new xAI profile, keep `-config grok` on every command after initialization.
Skip the first line if the profile already exists.

```sh
celeste config --init grok
celeste -config grok config --set-key-stdin
celeste -config grok chat
```

- **OpenAI** [Set up GPT-6 Astra](docs/LLM_PROVIDERS.md#gpt-6-astra) or [check an existing profile after upgrading to 2.1.1](docs/MIGRATING-2.1.md#from-210).
- **Local** (mlx-vlm, Ollama, LM Studio, llama.cpp) can run on this machine or your local network. [Connect a local server](docs/LLM_PROVIDERS.md#local-models-mlx-vlm-ollama-lm-studio-llamacpp).
- Venice tool support depends on the model. Use `/limits refresh` to check
  tools, images, context size and response limits.
- [Named profiles](docs/CLI.md#named-profiles) · [All providers](docs/LLM_PROVIDERS.md) · [Collections](docs/COLLECTIONS.md)

</details>

In chat, try asking for a plan before making changes.

```text
/plan Trace how this project handles a failed request. Find the test that covers it.
```

[Plan mode](docs/PLAN_MODE.md) stays read-only until you approve the plan.
Open `/menu` to browse commands or `/shell` to check the active interpreter.
Windows supports PowerShell and Git Bash.

## Trace a change

Suppose you want to change how sessions expire. In this example, two request
handlers share the same validation function. Following its callers reveals
which paths need regression tests.

```mermaid
flowchart LR
    web["Account page"] --> auth["ValidateSession"]
    api["API request"] --> auth
    auth --> store["Session store"]
    auth --> clock["Expiry check"]
    classDef focus fill:#39172d,stroke:#ff56a4,color:#fff0f8,stroke-width:2px
    classDef caller fill:#102c35,stroke:#32cddb,color:#e2fbff
    classDef dependency fill:#251f39,stroke:#b997ff,color:#f2ecff
    class auth focus
    class web,api caller
    class store,clock dependency
```

Check `/index` for the workspace and freshness, then use `/graph` to follow
calls. Small projects index automatically. If Celeste defers a large scan,
press `Ctrl+G` to proceed or `Esc` to keep chatting. You can run `/index update`
later. [How indexing works](docs/CODEGRAPH.md#automatic-indexing)

### Keyboard shortcuts

| Key | In chat |
| --- | --- |
| `Enter` / `Shift+Enter` | Send a ready draft or insert a newline |
| `F2` / `F3` / `F4` | Inspect checks, the tracked diff or caller impact |
| `F6` / `Ctrl+R` | Capture a multiline paste or review it before sending |
| `F7` / `F8` | Preview screenshots or remove the last attachment |
| `F9` | Review queued follow-ups |
| `Esc` | Close a panel or back out of a draft. With an empty composer it interrupts the running turn |
| `Ctrl+C` | Cancel the running operation. Press again within 3 seconds to exit |

Use `/split ID` to keep another session in view while you work.
Use `/diff` to inspect changes and `/undo` to restore a checkpoint.
From the shell, use `celeste revert <file>`. [Command reference](docs/CLI.md)

## Automate a review

Run this in the project root. A managed review uses your provider and
read-only tools. It does not start a shell, repository hooks or MCP servers.
For a named profile such as `local`, use `celeste -config local agent`
in place of `celeste agent` in both examples.

```sh
celeste agent --access review --goal "Review error handling in main.go" --output jsonl
```

Save the run ID from the JSON Lines stream. If the stream stops early,
check `celeste agent --status RUN_ID --output json` before retrying.

```mermaid
flowchart TD
    result{"Review outcome"}
    result -->|"completed_unverified"| inspect["Inspect the findings"]
    result -->|"budget"| resume["Resume with a higher limit"]
    result -->|"blocked or stalled"| stop["Inspect the reason before retrying"]
    classDef decision fill:#251f39,stroke:#b997ff,color:#f2ecff
    classDef action fill:#102c35,stroke:#32cddb,color:#e2fbff
    classDef attention fill:#39172d,stroke:#ff56a4,color:#fff0f8
    class result decision
    class inspect,resume action
    class stop attention
```

A completed review still needs verification. [Outcomes, resume and checked edits](docs/MANAGED-RUNS.md)

## Integrations and permissions

| Task | Start here |
| --- | --- |
| Give Claude Code, Codex or another MCP client the graph | Preview `celeste mcp install --workspace . --dry-run`. [MCP setup](docs/MCP.md) |
| Use Celeste in Zed or JetBrains | Configure the editor to launch `celeste acp`. [Editor setup](docs/ACP.md) |
| Choose which actions need approval | [Tool permissions](docs/PERMISSIONS.md) and [OS sandboxing](docs/SANDBOX.md) |
| Run project hooks | Inspect `celeste hooks list` before `celeste hooks trust`. [Hooks](docs/HOOKS.md) |
| Coordinate longer tasks | [Subagents](docs/SUBAGENTS.md), [steering](docs/STEERING.md) and [built-in tools](docs/TOOLS.md) |

[Compare coding assistants](docs/COMPARISON.md) · [Roadmap](docs/ROADMAP.md) · [Changelog](CHANGELOG.md) · [Contribute](CONTRIBUTING.md) · [Issues](https://github.com/whykusanagi/celeste-cli/issues) · [Security](SECURITY.md)

## License

[MIT](LICENSE) covers the CLI. The [Celeste persona](docs/PERSONALITY.md)
and encrypted profiles are © whyKusanagi, all rights reserved, under a
[separate license](cmd/celeste/prompts/persona/LICENSE).
