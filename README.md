<div align="center">

<img src="https://s3.whykusanagi.xyz/optimized_assets/hypnosis_expression_trans_ghub.png" alt="Celeste - Corrupted AI Assistant" width="300"/>

<sub>Character artwork by [いかわさ (ikawasa23)](https://x.com/ikawasa23)</sub>

# 👁️ Celeste CLI - Interactive AI Assistant

**A premium, corruption-aesthetic command-line interface for CelesteAI**

[![Go Version](https://img.shields.io/badge/Go-1.26+-00ADD8?style=flat&logo=go)](https://golang.org/)
[![License](https://img.shields.io/badge/License-MIT-purple)](LICENSE)
[![TUI Framework](https://img.shields.io/badge/TUI-Bubble%20Tea-d94f90)](https://github.com/charmbracelet/bubbletea)

*Built with [Charm's Bubble Tea](https://github.com/charmbracelet/bubbletea) for flicker-free, modern terminal experiences*

</div>

---

**[What’s new in 2.1.0](docs/WHATS-NEW-2.1.md)** · [Upgrade from 2.0](docs/MIGRATING-2.1.md) · [Managed runs](docs/MANAGED-RUNS.md) · [All guides](docs/README.md)

> **Before upgrading**, back up your Celeste configuration. Ordinary 2.1 builds
> can migrate credentials to the OS store on first configuration use.
> See [storage options and rollback](docs/MIGRATING-2.1.md) before opening a profile.

## ✨ What is Celeste CLI?

Celeste CLI is a **full standalone agentic development tool** with her own persona, featuring:
- 🎨 **Premium TUI** - Flicker-free rendering with corrupted-theme aesthetics
- 🔮 **49 Built-in Tools** - File I/O, shell, web search, code graph, code review, collections search, git, crypto, subagent orchestration, and more
- 📖 **`.grimoire` Project Context** - Persona-themed project config files with auto-discovery; `AGENTS.md` / `CLAUDE.md` are read too
- 🧠 **Code Graph + Semantic Search** - MinHash + BM25 fused ranking with LSH band table for sub-linear queries, structural rerank; tree-sitter parsing (TypeScript, PHP, Python, Rust, Java, C/C++ and Ruby) for accurate call-graph edges in release binaries (a `CGO_ENABLED=0` source build falls back to regex parsers); embedded celeste-stopwords v1.0.0 noise filter
- 🔍 **Graph-Based Code Review** - Structural analysis detecting stubs, lazy redirects, placeholders, error swallowing, and hardcoded values
- 🔌 **Direct Codegraph MCP Tools** - `celeste_index`, `celeste_code_search`, `celeste_code_review`, `celeste_code_graph`, `celeste_code_symbols` served verbatim from the cached graph (no chat-LLM round-trip, no `max_tokens` ceiling, streaming progress notifications)
- 🔒 **Permission System** - Multi-layer allow/deny/ask rules with pattern matching
- 💾 **Session Persistence** - JSONL auto-save, resume, file checkpointing with stale detection and revert
- 🌐 **Multi-Provider** - Sakana AI (default), Grok/xAI, OpenAI, Anthropic (native SDK), Gemini, Venice.ai, Vertex AI, OpenRouter, local OpenAI-compatible servers
- 💰 **Cost Tracking** - Per-model pricing with live session cost display
- 🪝 **Hooks** - Commands that run around tool calls, prompts and sessions (`hooks.json`, or a grimoire `## Hooks` section); a repository's hooks run only after you approve them (`celeste hooks list`, `celeste hooks trust`). See [docs/HOOKS.md](docs/HOOKS.md)
- 🧱 **Sandbox (opt-in)** - `bash` can run under the OS sandbox (seatbelt on macOS, bubblewrap on Linux), writing only to the workspace, temp directories and build caches, with the network optionally cut. See [docs/SANDBOX.md](docs/SANDBOX.md)
- ↩️ **Checkpoints** - Every file change is checkpointed per session: `/undo`, `/diff` and `/rewind` in the chat, `celeste revert <file>` from the shell
- 🧠 **Extended Thinking** - Leverage reasoning tokens (Claude, Gemini, Grok) with `/effort` control
- 🖼️ **Image Input** - Multimodal support for vision-capable models
- 🎭 **Celeste persona** - The full persona in official releases (encrypted, all rights reserved); a public persona in source builds. See [Persona](#persona) and [docs/PERSONALITY.md](docs/PERSONALITY.md)
- 🔗 **Blockchain Tools** - IPFS, Alchemy, wallet security monitoring

### Three Ways to Run

| Mode | Command | What it does |
|------|---------|-------------|
| **Chat** | `celeste chat` (default) | Interactive chat with a configurable default (25-turn safety cap). Use `/budget` to change it. |
| **Agent** | `/agent <goal>` (in TUI) or `celeste agent --goal "..."` | Fully autonomous multi-turn agent with planning, file I/O, checkpointing, and resume. For long-running tasks. |
| **Orchestrator** | `/orchestrate <goal>` (in TUI) | Agent run with a second reviewer model that critiques and debates the output. For high-quality deliverables. |

> **Chat vs Agent**: Chat is interactive with tool auto-looping — you guide the conversation while Celeste
> calls tools as needed. Agent is autonomous, with a planning phase, a checkpoint store and workspace
> awareness. Both run on the same tool loop, with the same caps, guards, permissions and hooks. The
> orchestrator adds a reviewer model on top of the agent. Editors that speak the Agent Client Protocol
> (Zed, JetBrains) can run Celeste as their agent with `celeste acp`.

**In your editor:** `celeste acp` runs celeste as an Agent Client Protocol agent for Zed and the JetBrains IDEs: the editor's agent panel drives the chat, with tool calls, plans and permission prompts shown in the editor. See [docs/ACP.md](docs/ACP.md) for the setup.

---

## 🚀 Quick Start

### Quick Install (Recommended)

> **Upgrading from 1.x?** Read [MIGRATING-2.0.md](MIGRATING-2.0.md) first: it lists every
> 2.0 change that can affect an existing setup (install path, persona, hooks, config keys,
> environment variables, custom tools, the permission prompt) and what to do about each.

If you have Go 1.26+ installed:

```bash
go install github.com/whykusanagi/celeste-cli/v2/cmd/celeste@latest
```

`go install` needs the Go module proxy (the default, `proxy.golang.org`). With `GOPROXY=direct` it
can fail on a dependency whose upstream tag was moved after the proxy cached it (for example
`github.com/charmbracelet/glamour` v1.0.0 reports a checksum mismatch); the signed release
binaries below avoid this.

The `celeste` binary is installed to `$GOPATH/bin` (or `~/go/bin` by default). The first time
you run a command with it (`celeste chat`, say; `help`, `version`, `update` and `persona` don't
count), it downloads the official signed release binary of the same version from
[Releases](https://github.com/whykusanagi/celeste-cli/releases), checks its GPG signature and
checksums against the release key built into celeste, replaces itself and carries on, so you
get the full persona from the first run (stderr says
`celeste: installing the official vX.Y.Z build ...`). If the download fails
(offline, say), that run uses the public persona and celeste tries again in an hour.
`celeste update` moves to a newer release; `celeste update --check` only reports one. Set
`CELESTE_NO_AUTO_UPGRADE=1` to keep the binary `go install` built.

**Requirements:**
- Go 1.26.0 or higher
- `$GOPATH/bin` (or `~/go/bin`) in your PATH

No Go toolchain? Download a pre-built, signed binary for your platform from the
[Releases](https://github.com/whykusanagi/celeste-cli/releases) page and verify
it (see [Security & Verification](#-security--verification) below).

To add to PATH:
```bash
export PATH="$PATH:$(go env GOPATH)/bin"
```

### Build from source

```bash
# Clone the repository
git clone https://github.com/whykusanagi/celeste-cli.git
cd celeste-cli

# Build + install to ~/.local/bin (handles macOS code-signing for you)
make install
export PATH="$HOME/.local/bin:$PATH"
celeste version
```

Keep the PATH line in your shell profile to use this build in new terminals.
Development builds show the last release version until release-please updates
it. Check the commit in brackets to identify the checkout.

The code graph's tree-sitter parsers are C, so a source build compiles them with CGo and
needs a C compiler (Xcode's command line tools, `gcc`, or MinGW-w64 on Windows). With
`CGO_ENABLED=0`, celeste still builds and the code graph falls back to regex parsers, with
less accurate call edges. So does a build with `CGO_ENABLED` and `CC` both unset on a machine
whose default C compiler is missing, since Go then turns CGo off by itself; an explicit
`CGO_ENABLED=1`, or a `CC` naming a compiler that is missing, fails the build instead.
A cross-compile (`GOOS` or `GOARCH` not the host's) with `CGO_ENABLED` unset also builds
without CGo. Release binaries always include tree-sitter.

A build from a checkout never downloads anything. It runs Celeste's **public persona** (a
one-line identity, the honesty rule and the voice boundary rule) and says so at startup: the
full persona ships only in official release binaries, which `go install` and the Releases page
give you.

> **macOS note:** don't `cp` the binary over an existing `~/.local/bin/celeste` —
> on Apple Silicon that invalidates its ad-hoc code signature and the kernel will
> SIGKILL it at launch (`zsh: killed celeste`). `make install` builds straight to
> the destination and re-signs. If you install by hand, build directly to the
> target and re-sign:
>
> ```bash
> go build -o ~/.local/bin/celeste ./cmd/celeste
> codesign --force --sign - ~/.local/bin/celeste   # macOS only
> ```

### Persona

Official release binaries, and `go install` builds once they have upgraded themselves, run
Celeste's full persona. Builds from a checkout run the public persona. To check a binary, run
`celeste persona verify`: it prints `official persona: ...` and exits 0 on an official build,
and exits 1 with the reason otherwise. It never downloads, so after a fresh `go install` run
`celeste update` first (it installs the official binary), then `celeste persona verify`. A local model with a small context window gets a smaller
persona profile; set `context_limit` in your config to the server's real window. How the
persona is built and chosen: [docs/PERSONALITY.md](docs/PERSONALITY.md). How to verify a
download: [VERIFY.md](VERIFY.md).

### First Run

**Sakana/Fugu (the shipped default):** a fresh install already points at
`https://api.sakana.ai/v1` with model `fugu`, so you only need a key.
```bash
celeste config --set-key-stdin
celeste chat
```

**xAI/Grok** uses a named profile to keep its endpoint, model and keys together.
Skip initialization if you already have this profile.

```bash
celeste config --init grok
celeste -config grok config --set-key-stdin
celeste -config grok chat
```

**With xAI Collections** use the same profile. Replace `COLLECTION_ID` with
an ID from the list.

```bash
celeste -config grok config --set-management-key
celeste -config grok collections list
celeste -config grok collections enable COLLECTION_ID
celeste -config grok chat
```

**OpenAI:**
```bash
celeste config --init openai
celeste -config openai config --set-key-stdin
celeste -config openai chat
```

**Sakana (Fugu):**
```bash
celeste config --init sakana
celeste -config sakana config --set-url https://api.sakana.ai/v1 --set-key-stdin --set-model fugu
celeste -config sakana chat
```
Get a key from the Fugu install (`curl -fsSL https://sakana.ai/fugu/install | bash`)
or your Sakana account. Use `--set-model fugu-ultra` for the heavier multi-agent variant.

**Other providers:** `celeste config --init <name>` where name is: `openai`, `grok`, `elevenlabs`, `venice`, `sakana`, `digitalocean`

### Project Setup

Celeste reads a project's `.grimoire` and its `AGENTS.md` / `CLAUDE.md` (from the
workspace up to the git root) into every session. Create these instruction files explicitly when you need them.
```bash
cd your-project
celeste init           # create .grimoire
celeste init --agents  # also create AGENTS.md (build and test commands)
celeste index          # build code graph
celeste index status   # check graph stats
celeste index status --json  # inspect the index from another tool
```

In the chat, `/init` and `/init agents` do the same. An existing file is never overwritten.
Use `/index` to check the workspace, coverage and source changes. Open `/graph` to [follow calls and inspect source](docs/CODEGRAPH.md#explore-a-project). Start Celeste in the project you want to trace.

Chat automatically indexes small projects. At filesystem roots and recognized
homes automatic indexing is skipped. Large, slow or uncertain scans can defer
indexing. **Ctrl+G** accepts an indexing offer and **Esc** dismisses it.
Keep typing to chat without a fresh graph, or use `/index update` later.
See [preflight thresholds and recovery](docs/CODEGRAPH.md).

**Long chat tasks**

Use `/budget` to see the next chat limit. `/budget 40` changes one
request. `/budget session 60` saves a preference in this chat, including
after resume. One request takes precedence over the session setting, then
the startup flag, profile and default of 25. `/budget reset` clears both
chat overrides. After hitting the cap, `/continue 40` starts one more bounded
turn from the current history. These overrides accept 1–200 model turns
and preserve the existing stall, cost, cancellation and permission checks.
ACP keeps its configured limit. Agent runs use `--max-turns` and subagents
retain their own limits.

**Checking your work**

Use `/menu` then **/** to filter the command list. Open a saved result with
`/run <review-id>`. **F2** reopens checks, **F3** shows tracked changes and
**F4** traces callers against the working tree. At 120×28 and above, **Tab** moves
between the conversation and the inspector. Press **m** in F2 to see task
memory. Press **Esc** to go back.
See [review, status and checked edits](docs/MANAGED-RUNS.md).

If a managed edit stops during a write, [reconcile the saved operation](docs/MANAGED-RUNS.md#recover-an-interrupted-edit)
before considering another attempt.

**Pasting a long message**

If the terminal sends line breaks as Enter keys, press **F6** before pasting.
Press **Ctrl+R** or **F6** to review the whole draft, then **Enter** to send once.
**Esc** cancels capture. Celeste also enters paste mode when it detects a
rapid multiline burst. The same review and cancel keys work there.
Multiline pastes are sent as literal text, including lines that start with
a slash. Wait for the current response to finish before sending one.

**Attaching screenshots**

Copy a screenshot and press **Ctrl+V** in chat if your terminal passes
that key to Celeste. Celeste prefers text if the clipboard provides both
formats. Use `/attach --clipboard` to request the image explicitly.

Some terminals paste a temporary file path with **⌘V** or drag and drop.
When a single absolute PNG or JPEG path arrives as a marked paste, Celeste
stages the image alongside your draft. If you see a bare path in the
composer, press **Enter** with just that path to stage it. For a relative
path, use `/attach "path to/screenshot.png"` from the workspace.

Check the filename and dimensions, then press **Enter** with your question
to send the images together. To discuss a path as text, include it in a
sentence. Multiline pasted blocks remain literal text.

If Enter holds the draft, press **Esc** or **F8** in the composer. This
cancels a pending image load or removes the last attachment. Your text
stays in place. Repeat for any remaining images, then press **Enter** to
send the text alone. **F7** opens the preview. Use **↑/↓** to select a
copy and **Backspace**, **Delete** or **F8** to remove it. **Esc** in the
preview returns to the draft. The original file stays on disk.

With an empty composer, `/detach` removes the last image and `/detach 2`
removes the second. When no attachments or panels remain, **Esc** clears
a nonempty draft. Press **Ctrl+C** twice in succession to quit chat.

Staging reads a local file. Only the submitted turn carries image data to
the provider. Saved chat messages retain a text receipt. Reattach the file
to use it again. The limit is four PNG or JPEG files, each up to 12 MiB
and 12 megapixels. Celeste fits them to a maximum edge of 2,000 pixels and
allows 8 MiB combined after fitting.

Use `/limits` to check image support. For `fugu` at `https://api.sakana.ai/v1`,
Celeste uses a verified model default when the catalog omits image support.
If a provider explicitly rejects images, that decision takes precedence.
Celeste holds the draft if the target changes or support is unknown.
For a compatible endpoint that omits this capability from its catalog, list
the exact models in your profile, for example
`"image_input_models": ["my-vision-model"]`.

**Comparing sessions and following links**

Use `/session list`, then `/split <session-id>` to pin a read-only snapshot.
**Alt+↑/↓** scrolls the reference. **PgUp/PgDn** scrolls the active chat.
Only the active conversation goes to the model. The reference hides below
110 columns and returns when you widen the terminal. Close it with `/split off`.

`/links` lists Markdown links from the last reply. Use `/links copy 2` to
copy the second destination. Celeste accepts HTTP(S) and relative file links
and never opens them automatically.

**Offline TUI diagnostics**

Run `celeste tui selfcheck --json` to exercise paste handling, image preview
and removal, inspector resizing, navigation and approval prompts without a
provider. The command returns a versioned JSON report and exits nonzero on
failure. It feeds simulated events to the installed TUI. Actual terminal key
delivery, system clipboard access and live chat need a separate test.

**Choosing a shell**

Use `celeste shell` to inspect the interpreter or `celeste shell --json` for
automation. In chat, use `/shell`. Windows tries PowerShell 7, Windows
PowerShell 5.1, then Bash. On macOS and Linux, Celeste checks a supported
login shell first, then prefers zsh on macOS and Bash on Linux.

```sh
celeste --shell pwsh chat   # PowerShell 7 on Windows
celeste --shell bash chat   # includes Git Bash on Windows
celeste --shell none chat   # disable shell-backed tools and checks
```

Set `"shell": "bash"` in your personal profile to keep a preference.
The launch flag takes precedence. Use `/shell` to switch within a session.
Windows chat checks shells in the background. File tools work while it checks.
Successful checks are cached for five minutes. Windows shares validated
results between invocations under `%LOCALAPPDATA%\celeste\shell-probes-v1`.
Other platforms keep results in memory for the current process.
Use `/shell refresh` to force a new check.

Each interpreter gets 20 seconds on Windows and 2 seconds elsewhere, subject
to a shared discovery budget of twice that limit plus one second. Set
`CELESTE_SHELL_PROBE_TIMEOUT` to a duration from `100ms` to `2m`, such as
`30s`, to override the per-interpreter limit. Invalid values use the default.
`celeste shell --json` shows `cached`, `timeout_ms` and `timeout_source`.
`celeste shell --json` reports a timeout with exit 1, `state=timeout`,
`executable`, `elapsed_ms` and `timeout_ms`. Command execution limits are unchanged.

If detection fails, Celeste warns at startup and leaves file tools available.
The tool name stays `bash` for compatibility. Hooks keep their own interpreters.

---

## 🔒 Security & Verification

All Celeste CLI releases are cryptographically signed with GPG to ensure authenticity and integrity.

### Quick Verification

Before using a downloaded binary, verify its authenticity:

```bash
# Download verification script
curl -O https://raw.githubusercontent.com/whykusanagi/celeste-cli/main/scripts/verify.sh
chmod +x verify.sh

# Verify your download
./verify.sh celeste-linux-amd64.tar.gz
```

### Manual Verification

For manual verification or more details, see the complete [Verification Guide](VERIFY.md).

**Release Signing:**
- All commits are GPG-signed
- All releases include GPG signatures
- Checksums are signed with GPG
- Complete manifest with build metadata

**PGP Key Information:**
- **Key ID**: `875849AB1D541C55`
- **Fingerprint**: `9404 90EF 09DA 3132 2BF7  FD83 8758 49AB 1D54 1C55`
- **Keybase**: [@whykusanagi](https://keybase.io/whykusanagi)
- **GitHub**: [whykusanagi.gpg](https://github.com/whykusanagi.gpg)

**Import Key** — use the repository copy; it carries the signing subkey the
releases are signed with:
```bash
# From this repository (recommended — complete key with signing subkey)
curl -O https://raw.githubusercontent.com/whykusanagi/celeste-cli/main/whykusanagi.asc
gpg --import whykusanagi.asc

# Cross-check the primary fingerprint against the key GitHub serves:
gpg --fingerprint 940490EF09DA31322BF7FD83875849AB1D541C55
#   → 9404 90EF 09DA 3132 2BF7  FD83 8758 49AB 1D54 1C55
```

For security issues, see our [Security Policy](SECURITY.md) or contact security@whykusanagi.xyz.

---

## 📚 Table of Contents

- [Installation](#-quick-start)
- [Security & Verification](#-security--verification)
- [Features](#-features)
- [Tool System (49 Tools)](#-tool-system-49-tools)
- [Claude Code Integration](#-claude-code-integration)
- [Comparison](#-how-celeste-compares)
- [LLM Provider Compatibility](#-llm-provider-compatibility)
- [Function Calling Flow](#-function-calling-flow-mermaid-diagram)
- [Configuration](#-configuration)
- [Usage](#-usage)
- [Architecture](#-architecture)
- [Documentation](#-documentation)
- [Contributing](#-contributing)

---

## 🎯 Features

### Interactive TUI Mode
- **Flicker-Free Rendering** - Double-buffered Bubble Tea rendering (no screen tearing)
- **Scrollable Chat** - PgUp/PgDown navigation through conversation history
- **Input History** - Arrow keys to browse previous messages (like bash history)
- **Skills Panel** - Real-time skill execution status with demonic eye animation
- **Corrupted Theme** - Lip Gloss styling with pink/purple abyss aesthetic
- **Real Streaming + Corruption Animation** - Token-by-token streaming with corrupted glitch phrases at the typing cursor
- **Markdown Rendering** - glamour-powered markdown with corrupted theme (code blocks, tables, headers, bold)

### Tool System
**49 built-in tools** powered by the standard registry. Of these, 42 are always on
in the full registry. A further 6 code-graph tools require a project index, and
collections search requires an active collection.

Tool availability depends on the mode, workspace, model and context window.
Chat offers all 49 when fully configured. Agent runs offer 25 built-ins in that configuration.

- Dev Tools (bash, read/write/patch files, search, list files)
- Code Graph (semantic search with MinHash+BM25 fusion, code review, symbol analysis, tree-sitter parsing)
- Direct Codegraph MCP Tools (`celeste_index`, `celeste_code_search`, `celeste_code_review`, `celeste_code_graph`, `celeste_code_symbols` — verbatim, no chat-LLM round-trip)
- Git (status, log)
- Web (search, fetch)
- Information Services (Weather, Currency, Twitch, YouTube)
- Utilities (Conversions, Encoding, Generators, QR codes)
- Productivity (Reminders, Notes, Todo tracking)
- Blockchain (IPFS, Alchemy, wallet security)
- Subagent Orchestration (`spawn_agent`, `post_message`)

Chat can coordinate workers with `spawn_agent` and `post_message`.
Agent runs use a narrower set of development and verification tools.
On small windows, `find_tools` brings additional tools into context on demand.
`celeste message` sends no tools. Managed reviews use a restricted read-only set.

[See the tool reference](#-tool-system-49-tools)

### Collections Support (xAI RAG)
- **Upload Custom Documents** - Create knowledge bases with your own documentation
- **Semantic Search** - Celeste automatically searches collections when answering questions
- **Interactive TUI** - Manage collections with `/collections` command in chat
- **CLI Management** - Create, upload, enable/disable collections from command line
- **Multiple Collections** - Organize by topic, enable only what's relevant

[See Collections Guide](docs/COLLECTIONS.md) for setup and usage.

### Tool System (v1.7)
- **MCP (Model Context Protocol) support** for external tool servers
- **Permission system** with configurable allow/deny rules
- **Streaming tool execution** with concurrent dispatch
- **Automatic context window management**

### Session Management
- **Conversation Persistence** - Auto-save and resume sessions seamlessly
- **File Revert** - `celeste revert <file> [--session id] [--force]` restores a file from the latest session that changed it
- **Message History** - Full conversation logging with timestamps
- **Session Listing** - Browse and load previous sessions by ID
- **Session Clearing** - Bulk delete sessions when needed

### Multi-Provider Support (9 Chat Providers)

celeste uses the model the provider serves now. At startup it reads the provider's model list (cached for a day under `~/.celeste/cache/models`); if your configured model has been retired, it falls back to the provider's current default and says so. A model is replaced only when celeste is sure it's gone: a model missing from the list is first checked with the provider where it can answer (Anthropic, OpenAI, xAI), so aliases keep working, and presets (`@...`), fine-tunes (`ft:...`) are never touched. Your config file is not changed. To turn this off, set `"pin_model": true` in the config or `CELESTE_PIN_MODEL=1`; in the chat, `/set-model <name> --force` pins that model until you switch endpoints. Gemini, Vertex, DigitalOcean and local servers publish no list, so their configured model is used as is. The model names below are offline fallbacks.

- ✅ **Grok/xAI** (grok-4.20-0309-non-reasoning) - reliable tool calling, no reasoning-token burn, never routes to the cost-prohibitive grok-4.3 • Token tracking ✓
- ✅ **OpenAI** (gpt-4.1-mini, gpt-4.1) - Full function calling with streaming • Token tracking ✓
- ✅ **Anthropic Claude** (claude-sonnet-4-5) - Native SDK with prompt caching and extended thinking • Token tracking ✓
- ✅ **Google Gemini AI** (gemini-flash-latest) - Simple API keys, free tier, full streaming • Token tracking ✓
- ⚠️ **Google Vertex AI** (gemini-2.0-flash, unverified) - Enterprise, requires GCP project + billing. The default has not been checked against Vertex's own model lifecycle • Token tracking ✓
- ⚠️ **Venice.ai** (Venice's own default, currently venice-uncensored-1-2) - NSFW mode, image generation/upscaling. Tool calling depends on the model (checked against the live Venice catalog) • Token tracking ✓
- ✅ **OpenRouter** (multi-provider) - Parallel function calling support • Token tracking ✓
- ✅ **Sakana AI** (fugu, fugu-ultra) - **DEFAULT** - 1M context, OpenAI-compatible chat completions, deep reasoning • Token tracking ✓
- ✅ **Local** (mlx-vlm, Ollama, LM Studio, llama.cpp) - any OpenAI-compatible server on this machine or the local network, any port; tools supported. No `api_key` needed at all • Cost tracked as $0

Use `/limits` to inspect the active model's context window, response limit, tools and image support. `/limits refresh` queries the current provider. For JSON use `celeste -config venice config --limits deepseek-v4-1-flash`. Fields vary by provider and model. See [model discovery](docs/LLM_PROVIDERS.md#model-discovery) and the [Windows Venice test guide](docs/WINDOWS-2.1-TEST.md).
`celeste providers` lists 11: these nine plus DigitalOcean (its tools run in its own
cloud) and ElevenLabs (voice).

**Dynamic Model Selection** - Auto-selects best tool-calling model per provider
**Capability Indicators** - Visual feedback (✓ skills / ⚠️ no skills) in header

[See full compatibility matrix](#-llm-provider-compatibility)

### Configuration
- **JSON-based Config** - Modern `~/.celeste/config.json` format
- **Named Configs** - Multi-profile support (openai, grok, venice, etc.)
- **Skills Config** - Separate `skills.json` for skill-specific API keys
- **Secrets Handling** - Separate `secrets.json` for backward compatibility
- **Persona** - Always on in chat and agent runs, sized to the model's context window (`context_limit`); tune it with `/persona` sliders
- **Environment Override** - Env vars override file config

---

## 🔮 Tool System (49 Tools)

Celeste CLI uses **OpenAI-compatible function calling** to power its tools. You don't invoke tools directly — you chat naturally, and the AI decides when to call them.

### Dev Tools (10 Tools)

| Tool | Description |
|------|-------------|
| **bash** | Execute shell commands in the workspace |
| **read_file** | Read files with checkpointing |
| **write_file** | Write files with snapshot backup |
| **patch_file** | Apply targeted edits to files |
| **splice_file** | Move a region between files by anchors/line-ranges (deterministic, no model-routed bytes) |
| **list_files** | List directory contents with glob patterns |
| **search** | Search file contents with regex |
| **git_status** | Show working tree status |
| **git_log** | Show commit history |
| **recall_tool_result** | Restore a tool result that context compaction pruned from the conversation |

### Code Graph Tools (6 Tools)

| Tool | Description |
|------|-------------|
| **code_search** | MinHash semantic search across all indexed symbols |
| **code_review** | Graph-based code review (6 categories: stubs, lazy redirects, placeholders, TODOs, error swallowing, hardcoded values) |
| **code_graph** | Query symbol relationships and call chains |
| **code_symbols** | List symbols in a file or package |
| **code_impact** | Blast-radius analysis: which callers are affected by a changed symbol |
| **code_snapshot** | Save and diff graph state to track what changed between sessions |

> **v1.10 accuracy improvements:** STUB detection now skips dunder methods (`__init__`, `__lt__`, …), `@abstractmethod`-decorated methods, and methods on `Protocol`/`ABC`/`ABCMeta` classes — eliminating the largest classes of false positives. Decorator `@syntax` calls and `@property.setter` assignments are now captured as call edges, producing more accurate impact/caller counts.

### Subagent Orchestration Tools (2 Tools)

| Tool | Description |
|------|-------------|
| **spawn_agent** | Spawn a subagent to handle a subtask; supports DAG dependencies, worktree isolation, and background execution |
| **post_message** | Post a message to another subagent's mailbox by element name for loosely-coupled coordination |

You never call these directly — you describe multi-step work in chat and Celeste decides when to delegate. The parameters below show what the model can specify:

**`spawn_agent` parameters:**

| Parameter | Type | Description |
|-----------|------|-------------|
| `goal` | string | **(required)** What the subagent should accomplish |
| `type` | string | `explore` (read-only tools, no persona, small model), `review` (read and code-graph tools, no persona) or `general` (default: every tool and the persona). Every type returns JSON `{summary, findings, files}`; see [docs/SUBAGENTS.md](docs/SUBAGENTS.md) |
| `workspace` | string | Working directory (defaults to current workspace) |
| `task_id` | string | Unique ID for DAG dependency references |
| `depends_on` | array of strings | Task IDs that must finish before this subagent starts |
| `max_turns` | integer | Max agent turns (default 20; raise for complex tasks, lower for simple lookups) |
| `isolate_worktree` | boolean | Run in its own git worktree so concurrent subagents can't conflict on the same files; merged back on success, removed afterward. Requires a git repo. Default `false`. |
| `background_after` | integer | Seconds before auto-backgrounding a slow subagent so the parent resumes immediately. Result appears in `/agents` when it finishes. `0` = foreground/blocking (default). |
| `persona` | object | Override personality sliders (`flirt`, `warmth`, `register`, `lewdness`, `r18`) or load a named `preset`. `general` only |

**`post_message` parameters:**

| Parameter | Type | Description |
|-----------|------|-------------|
| `to` | string | **(required)** Recipient element name (`fire`, `water`, `earth`, `light`, `dark`, `wind`, …) |
| `message` | string | **(required)** Message body delivered when the recipient agent next starts |

**TUI commands:**

```
/agents                   List all spawned subagents and their status (waiting/running/completed/failed)
/agents resume <id>       Resume a failed subagent from its last checkpoint
/agents kill <id|name>    Cancel a specific in-flight subagent (by id, task id, or the on-screen name e.g. "mizu")
```

**Example — parallel audio production with DAG:**

When you ask Celeste to produce audio with voice and SFX mixed together, the model emits a DAG like:

```json
{ "goal": "generate voice narration", "task_id": "voice" }
{ "goal": "generate SFX layer",       "task_id": "sfx" }
{ "goal": "mix voice and SFX tracks", "task_id": "mix", "depends_on": ["voice", "sfx"] }
```

The mixer waits until both voice and sfx complete, then starts with their results injected into its context.

**Example — isolated file edits with worktree:**

```json
{ "goal": "refactor auth module", "isolate_worktree": true }
```

The subagent works in a separate git worktree so its changes don't conflict with the parent or other subagents editing the same files simultaneously. On success the changes merge back; the worktree is removed either way.

**Reliability:** transient LLM errors (429 rate limits, 5xx, network drops) are automatically retried with exponential backoff — 429s retry up to 3× (2 s / 4 s / 8 s), server errors up to 2× (1 s / 2 s), network errors up to 2× (1 s / 2 s). This applies to both the main loop and all subagents. 4xx errors (other than 429) fail immediately.

### Divination & Entertainment

| Skill | Description | Dependencies |
|-------|-------------|--------------|
| **Tarot Reading** | Three-card or Celtic Cross spreads | Tarot API (requires auth token) |

**Example:**
```
You: Give me a tarot reading
Celeste: *calls tarot_reading skill*
Celeste: Your cards reveal... [interpretation]
```

### Content & Media

| Skill | Description | Dependencies |
|-------|-------------|--------------|
| **NSFW Mode** | Venice.ai uncensored responses | Venice.ai API key |
| **Content Generation** | Platform-specific templates (Twitter/TikTok/YouTube/Discord) | None (LLM-powered) |
| **Image Generation** | Venice.ai image creation | Venice.ai API key |

**Example:**
```
You: Generate a tweet about cybersecurity
Celeste: *calls generate_content skill*
Celeste: Here's your tweet: [280 char tweet with hooks]
```

### Information Services

| Skill | Description | Dependencies |
|-------|-------------|--------------|
| **Weather** | Current conditions and forecasts | wttr.in API (free, no key) |
| **Currency Converter** | Real-time exchange rates | ExchangeRate-API (free) |
| **Twitch Live Check** | Check if streamers are online | Twitch API (client ID required) |
| **YouTube Videos** | Get recent uploads from channels | YouTube Data API (key required) |

**Example:**
```
You: What's the weather in 10001?
Celeste: *calls get_weather skill*
Celeste: It's 45°F and cloudy in New York City...
```

### Utilities (9 Skills)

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

**Example:**
```
You: Convert 100 miles to kilometers
Celeste: *calls convert_units skill*
Celeste: 100 miles is 160.93 kilometers
```

### Productivity (5 Skills)

| Skill | Description | Dependencies |
|-------|-------------|--------------|
| **Set Reminder** | Create reminders with timestamps | Local storage (~/.celeste/reminders.json) |
| **List Reminders** | View all active reminders | Local storage |
| **Save Note** | Store notes by name | Local storage (~/.celeste/notes.json) |
| **Get Note** | Retrieve saved notes | Local storage |
| **List Notes** | View all saved note names | Local storage |

**Example:**
```
You: Remind me to call mom tomorrow at 3pm
Celeste: *calls set_reminder skill*
Celeste: Reminder set for December 4, 2025 at 3:00 PM

You: Save a note called groceries: milk, eggs, bread
Celeste: *calls save_note skill*
Celeste: Note 'groceries' saved successfully!
```

### Skills Configuration

Shared provider settings live in `~/.celeste/skills.json`. With OS storage
enabled, supported credentials use references. Keep this file private.
Use [the migration guide](docs/MIGRATING-2.1.md) for existing credentials
and [the commands guide](docs/COMMANDS.md) for executable JSON files.

```bash
celeste config --set-weather-zip 12345
celeste config --set-twitch-streamer example
```

### 🔒 Permission Gate

Celeste runs a **hard permission gate** on every tool execution in TUI mode. In the default permission mode:

- **Read-only tools** (read_file, search, list_files, code_search, git_status, …) auto-approve silently.
- **Write/destructive tools** (write_file, patch_file, bash, spawn_agent, …) pause and show a modal before executing.

When the modal appears, press one of:

| Key | Action |
|-----|--------|
| `a`, then Enter | Allow this invocation once |
| `A`, then Enter | Always allow this tool (persists a rule to `~/.celeste/permissions.json`) |
| `d` or Esc | Deny this invocation |
| `D` | Always deny this tool (persists a deny rule) |

Nothing is pre-selected: Enter on its own does nothing. Typing into the
modal never answers it. Any printable key after `a` or `A` cancels the pick
(Esc denies). Any other printable key (or a paste) starts typing mode: every
key, `d` and `D` included, is ignored with a hint until you press Enter, and
Esc still denies.

In headless or non-TUI contexts, any tool that would trigger the modal is **denied by default** — the gate cannot be silently bypassed.

**`/confirm`** — toggles a complementary LLM-level behavior: when on, Celeste proposes a plain-language summary of what it plans to do and waits for your approval before issuing write tool calls. This is prompt-level, not the hard modal gate.

```
/confirm    # toggle — Celeste narrates plans and waits before writing
```

---

## 🔌 Claude Code Integration

Celeste v1.9.0+ exposes the codegraph as **first-class MCP tools** (no chat-LLM
round-trip, no output-token ceiling, verbatim results). Register `celeste serve`
once per workspace and any MCP client — Claude Code, Codex, Cursor, etc. — gets:

- `celeste_index` — `status`, `update`, `rebuild` operations with `notifications/progress` streaming
- `celeste_code_search` — semantic search (MinHash Jaccard + BM25 fusion + structural rerank)
- `celeste_code_review` — structural code review findings as verbatim JSON
- `celeste_code_graph` — symbol callers, callees, references
- `celeste_code_symbols` — list symbols in a file or package

Indexing is **explicit**: query tools never auto-reindex. After code changes, the
caller invokes `celeste_index { operation: "update" }` to refresh the graph.

```bash
# Recommended: Celeste writes itself into your MCP client configs. It resolves
# its own absolute path (so GUI clients like Claude Desktop and Cursor, which
# don't inherit your shell PATH, can launch it), merges into each config without
# touching your other servers, and backs up to <file>.bak. The config it writes
# launches `celeste serve` for you; you don't start the server by hand.
celeste mcp install                          # every client that's installed
celeste mcp install --dry-run                # preview, write nothing
celeste mcp install --client claude-desktop  # one client
```

> `celeste mcp install` needs **v1.12.1+** — run `celeste version` to check. On
> older builds, use the manual `claude mcp add` form below, or the installer in
> [celeste-for-claude](https://github.com/whykusanagi/celeste-for-claude).

`--client` takes `claude-desktop`, `claude-code`, `cursor`, `celeste-cli`, or
`all` (the default; it wires only the clients you have installed). Codex stores
MCP servers in TOML, so `--client codex` prints the block to paste into
`~/.codex/config.toml`.

For **Antigravity**, run `celeste mcp install --client agy --workspace .`
from the project. Review the printed `agy mcp add` command and run it in
a POSIX shell or, on Windows, PowerShell. Check the registration with
`agy mcp list`. Celeste prints the stdio setup without changing your client
settings. The default `all` target skips Antigravity and Codex.

After installing for **Claude Desktop**, quit it (Cmd-Q on macOS) and reopen it
so it loads the new config; the `celeste_*` tools then appear in its tool list.
**Claude Code** picks up changes on its next launch, or wire it by hand since it
inherits your PATH: `claude mcp add celeste celeste serve`.

`celeste serve` works in one directory, its workspace: the file tools only
reach files under it. Set it with `--workspace <dir>` (or
`celeste mcp install --workspace <dir>`, which writes the flag into each
client's config). Without the flag it uses the directory the client starts it
in. Clients often start servers in your home directory or `/`, where an agent
could read `~/.ssh` or `~/.aws`, so when that directory is home, a filesystem
root, or holds `.ssh`, `.aws`, `.gnupg`, `.config/gcloud` or `.kube`, serve
works in `~/celeste-workspace` instead and says so. A `--workspace` you choose
is always honoured, with a warning if it is one of those: in a container,
`--workspace /opt/app` or `/home/agent` works as expected.

Inside the TUI, `/mcp` lists configured servers and lets you connect, disconnect,
reconnect, toggle or approve a server at runtime (`c` / `d` / `r` / `space` / `a`). Celeste also
merges MCP servers you've already defined for Claude Code or Cursor
(`~/.claude/mcp.json`, `~/.cursor/mcp.json`, project `.mcp.json`). A server starts
on its own only with `"enabled": true`. A project's `.mcp.json` or
`.celeste/mcp.json` can set that flag itself, so a project server also needs
your approval: at launch the chat shows its command and asks before starting
it, and records the answer in `~/.celeste/trusted.json` the same way it does
for repo hooks. A no is remembered too: a declined server does not start and
is not asked about again until its command, args, env or URL change. If those
change later, the chat asks again. Without a terminal to ask on, the server
is skipped with a warning; approve it with `celeste mcp trust <server>`, or
from `/mcp` (`a`, which shows the command and asks to confirm).

```bash
celeste mcp list                 # every server, and whether it is approved, declined or pending
celeste mcp trust <server>       # approve a project server, also a declined one (asks y/N)
celeste mcp trust --yes <server> # without asking (scripts; the server is still shown)
celeste mcp untrust <server>     # forget the approval or decline: the chat asks again
```

`celeste mcp list` shows the servers without starting them: each one's source
file, transport, whether it is enabled and trusted, whether a project server
is approved, declined, pending, or pending because it changed (since you
approved or declined it), and where it runs. A project's `.mcp.json` and `.celeste/mcp.json` start only
in the interactive chat; agent runs, `celeste acp` and MCP chat use your
home-level configs. Commands, arguments, URLs and env values are not shown.

A server's tools need your approval like any other non-read-only tool, even
when the server marks them `readOnlyHint: true`: that hint is the server's own
claim. For a server you control, add `"trusted": true` and celeste believes
its read-only hints (those tools run without asking in default
mode). Only your home-level configs (`~/.celeste/mcp.json`,
`~/.claude/mcp.json`, `~/.cursor/mcp.json`) can mark a server trusted; a
project's `.mcp.json` cannot.

```json
{
  "mcpServers": {
    "notes": { "command": "notes-mcp", "enabled": true, "trusted": true }
  }
}
```

MCP tools are named `mcp__<server>__<tool>` and never replace another tool:
if two servers' names sanitize to the same tool name, the server whose name
sorts first keeps it and celeste warns about the other.

Optionally, install the [celeste-for-claude](https://github.com/whykusanagi/celeste-for-claude)
companion for the persona-routed skill command wrappers (`/celeste-review`,
`/celeste-search`, `/celeste-graph`, `/celeste-context`):

```bash
git clone https://github.com/whykusanagi/celeste-for-claude.git
cp celeste-for-claude/skills/*.md ~/.claude/commands/
```

Claude Code stays in control, Celeste provides the graph intelligence. The
direct tools are preferred for tool-driven workflows; the persona-routed skills
are a convenience for natural-language interactions.

---

## 📊 How Celeste Compares

[docs/COMPARISON.md](docs/COMPARISON.md) compares celeste with Claude Code,
Codex CLI, opencode, Crush, Gemini CLI, oh-my-pi and pi, feature by feature.
What celeste keeps that none of these ship:

1. **A code graph with structural review.** `celeste index` builds a persistent
   index of symbols and call edges; `celeste_code_search` ranks code by concept
   (MinHash and BM25, fused), `celeste_code_graph` walks callers and callees, and
   `celeste_code_review` finds stubs, lazy redirects, placeholders, swallowed
   errors, TODOs and hardcoded values from the graph rather than by grep.
2. **MCP-server mode built around that graph.** `celeste serve` exposes
   celeste to Claude Code, Codex or any MCP client, including the code-graph
   tools as direct calls that return verbatim results without a model in the
   way.
3. **A character.** Celeste is a persona with its own voice, at four levels
   (full, spine, lite, off) that fit the context window; official builds carry
   it encrypted.

---

## 🌐 LLM Provider Compatibility

Celeste CLI requires **OpenAI-style function calling** for skills to work. Not all LLM providers support this feature.

### ⚠️ Chat model vs Agent model (read this — provider-agnostic gotcha)

Plain **chat** works with any model. But **tools/skills, subagents, and `/orchestrate`** need a model that supports **function calling** — and on *every* provider, some models do and some don't:

- **Venice.ai** — varies per model; Celeste checks the **live Venice catalog** (some `*-uncensored` models *do* support tools, some `e2ee-*` ones don't)
- **OpenRouter** — many models lack tool/function-calling support; Celeste checks the **live OpenRouter catalog**
- **OpenAI** — older/instruct models don't; `gpt-4.1*`/`gpt-4o*` do
- **Grok/xAI** — non-reasoning models can technically call tools but are weak at *driving* multi-step agent flows (they may flail and even fabricate a result, e.g. claim they spawned a subagent they didn't)

If your single model can't (or can't reliably) call tools, **chat looks fine but agent mode breaks** — confusingly, often by hallucinating success rather than erroring.

**Celeste splits the model in two so you don't get trapped:**

| Field | Used for | Requirement |
|-------|----------|-------------|
| `model` | chat, TTS | anything (a cheap or uncensored non-tool model is fine) |
| `agent_model` | agent / `/orchestrate` / subagents | **must support tool calling** (falls back to `model` if unset) |

```json
{
  "model": "venice-uncensored-1-2",
  "agent_model": "gpt-4.1-mini"
}
```

Celeste prints a **loud warning at agent start** if the resolved agent model doesn't support tool calling, so you catch it immediately instead of debugging a "hallucinated" agent. Leave `agent_model` unset and it just uses `model`.

### Quick Reference Matrix

| Provider | Function Calling | Status | Setup Difficulty |
|----------|------------------|---------|------------------|
| **Sakana AI** | ✅ OpenAI-Compatible | Fully Supported (the default) | Easy |
| **OpenAI** | ✅ Native | Fully Supported | Easy |
| **Grok (xAI)** | ✅ OpenAI-Compatible | Fully Supported | Easy |
| **DigitalOcean** | ⚠️ Cloud Functions Only | Limited | Advanced (requires cloud deployment) |
| **Venice.ai** | ⚠️ Model-dependent (catalog-checked) | per-model via live catalog; pick a tool-capable model for `agent_model` | Medium |
| **OpenRouter** | ⚠️ Model-dependent (catalog-checked) | per-model via live catalog; check before using as `agent_model` | Medium |
| **ElevenLabs** | ❓ Unknown | Needs Testing | Unknown |
| **Local (OpenAI-compat)** | ✅ Yes | Varies | Medium (model-dependent) |

### ✅ Fully Supported: Grok/xAI

**Setup:**
```bash
celeste -config grok config --set-url https://api.x.ai/v1
celeste -config grok config --set-model grok-4.20-0309-non-reasoning
celeste -config grok config --set-key-stdin
celeste -config grok chat
```

xAI's default model is `grok-4.20-0309-non-reasoning` — reliable tool calling with no reasoning-token burn, and it never routes to the cost-prohibitive grok-4.3. Avoid the `grok-4-1-*` models: xAI silently routes them to grok-4.3.

### ✅ Fully Supported: OpenAI

**Setup:**
```bash
celeste config --init openai
celeste -config openai config --set-key-stdin
celeste -config openai config --set-model gpt-4.1-mini
celeste -config openai chat
```

### ⚠️ Limited Support: DigitalOcean

**Limitation:** DigitalOcean AI Agent requires **cloud-hosted functions**. Skills cannot execute locally.

**Why skills won't work:**
- Celeste CLI executes skills locally (unit converter, QR generator, etc.)
- DigitalOcean expects HTTP endpoints in the cloud
- No way to bridge local execution with DigitalOcean's architecture

**Workarounds:**
1. Use OpenAI or Grok instead
2. Deploy skills as cloud functions (advanced)
3. Use Celeste CLI without skills (chat only)

### Testing Provider Compatibility

Run automated tests to verify function calling:

```bash
# Test OpenAI
OPENAI_API_KEY=your-key go test ./cmd/celeste/llm -run TestOpenAI_FunctionCalling -v

# Test Grok
GROK_API_KEY=your-key go test ./cmd/celeste/llm -run TestGrok_FunctionCalling -v

# Test Venice.ai
VENICE_API_KEY=your-key go test ./cmd/celeste/llm -run TestVeniceAI_FunctionCalling -v
```

**Expected output (working):**
```
=== RUN   TestOpenAI_FunctionCalling
✅ OpenAI function calling works! Called get_weather with location=new york
--- PASS: TestOpenAI_FunctionCalling (2.34s)
```

**Expected output (not working):**
```
=== RUN   TestVeniceAI_FunctionCalling
⚠️ Venice.ai function calling failed: tools not supported
--- SKIP: TestVeniceAI_FunctionCalling
```

📚 **See [docs/LLM_PROVIDERS.md](docs/LLM_PROVIDERS.md) for complete provider compatibility guide**

---

## 🎨 Function Calling Flow (Mermaid Diagram)

Here's how skills work under the hood:

```mermaid
%%{init: {'theme':'base', 'themeVariables': {'primaryColor':'#4a90e2','primaryTextColor':'#fff','primaryBorderColor':'#357abd','lineColor':'#6c757d','secondaryColor':'#7c3aed','tertiaryColor':'#10b981','noteBkgColor':'#fef3c7','noteTextColor':'#92400e'}}}%%
sequenceDiagram
    actor User
    participant CLI as Celeste CLI
    participant LLM as LLM Provider
    participant Skill as Skill Handler
    participant API as External API

    User->>+CLI: "What's the weather in NYC?"
    CLI->>+LLM: Send message + tools definition
    Note right of LLM: AI decides:<br/>need weather data
    LLM-->>-CLI: tool_call: get_weather(location="NYC")
    CLI->>+Skill: Execute get_weather handler
    Skill->>+API: Fetch weather data (wttr.in)
    API-->>-Skill: JSON weather response
    Skill-->>-CLI: Formatted weather data
    CLI->>+LLM: Send tool result back
    Note right of LLM: Generate natural<br/>response
    LLM-->>-CLI: "It's 45°F and cloudy in NYC..."
    CLI->>-User: Display response with typing animation
```

### Key Points:
1. **Tools sent with every request** - All available skills are listed in the API call
2. **LLM decides when to call** - You don't manually invoke skills, the AI does
3. **Local execution** - Skills run on your machine (unless they need external APIs)
4. **Result sent back to LLM** - Tool results are formatted and returned for interpretation
5. **Natural language output** - LLM converts structured data into conversational responses

**This requires OpenAI-style function calling support!** Providers without this feature will ignore tools and respond as if they don't have access to data.

---

## ⚙ Configuration

Before upgrading to 2.1, see [credential migration and rollback](docs/MIGRATING-2.1.md).
Use a disposable profile and isolated OS account for keychain tests.
Ordinary builds migrate recognized JSON credentials on first configuration
use. Set `"secret_store": "file"` in the main config before upgrading to opt
out. Private test builds default to the previous behavior unless enrolled.
New SSE servers can opt in with `celeste serve --sse --token-keychain`.
For an existing default bearer, follow the [client handover steps](docs/MIGRATING-2.1.md#hand-over-an-existing-default-bearer)
before retiring the original file.

### Configuration Files

Common files under `~/.celeste/` include the following.

| File | Purpose | Example |
|------|---------|---------|
| **config.json** | Main configuration | API endpoint, model, timeouts |
| **config.NAME.json** | Named profile | Separate endpoint, model and key reference |
| **secrets.json** | Legacy credentials | Backward-compatible key lookup |
| **skills.json** | Skill-specific configs | Venice.ai key, weather zip code |

### Main Config (`~/.celeste/config.json`)

This example uses Grok. A fresh install defaults to Sakana Fugu.

```json
{
  "api_key": "",
  "base_url": "https://api.x.ai/v1",
  "model": "grok-4.20-0309-non-reasoning",
  "timeout": 60,
  "simulate_typing": true,
  "typing_speed": 60
}
```

### Skills Config (`~/.celeste/skills.json`)

```json
{
  "venice_base_url": "https://api.venice.ai/api/v1",
  "venice_model": "venice-uncensored-1-2",
  "tarot_function_url": "https://your-tarot-api",
  "weather_default_zip_code": "10001",
  "twitch_client_id": "your-twitch-client-id",
  "twitch_default_streamer": "whykusanagi",
  "youtube_default_channel": "UC..."
}
```

### Environment Variables (Override Config)

```bash
export CELESTE_API_KEY="sk-your-key"
export CELESTE_API_ENDPOINT="https://api.openai.com/v1"
export TAROT_AUTH_TOKEN="Basic xxx"
```

Precedence is environment variable > config file. `CELESTE_API_KEY`,
`CELESTE_API_ENDPOINT` and `TAROT_AUTH_TOKEN` override `api_key`, `base_url`
and `tarot_auth_token` for the profile you start with (`chat`, `message`,
`agent`, `serve`). They apply to that run only: they are never written to a
config file, and `/endpoint` switches to the target profile's own settings.
A blank variable is ignored. `VENICE_API_KEY` is only a fallback for the
`venice` endpoint when `skills.json` has no Venice key.

### Typing animation

`simulate_typing` (default `true`) types replies out with the corruption
animation; `false` shows each reply at once. `typing_speed` is characters per
second, 1-1000 (default 60, about 3 characters per animation tick). The animation moves at least one character per 50ms tick, so speeds below 20 behave as 20. A saved `typing_speed` of 40 or 25 (old celeste defaults that were never read) is removed at startup so those configs keep the default pace.

Set `CELESTE_REDUCED_MOTION=1` to reveal replies immediately and use static
progress. `CELESTE_ASCII=1` simplifies interface markers and graph connectors
while preserving Unicode content. A nonempty `NO_COLOR` removes styling from
the final chat frame. Leave these unset for Celeste's usual Lip Gloss colors
and animation.

### Config Commands

```bash
# View current config
celeste config --show

# Main config settings
celeste config --set-key-stdin
celeste config --simulate-typing true
celeste config --typing-speed 60

# Named configs (multi-profile support)
celeste config --list                     # List all profiles
celeste config --init openai              # Create openai profile
celeste config --init grok                # Create grok profile
celeste -config grok chat                 # Use grok profile

# Skill configuration
celeste config --set-venice-key <key>
celeste config --set-weather-zip 10001
celeste config --set-twitch-client-id <id>
celeste config --set-youtube-key <key>
celeste config --set-tarot-token <token>
```

### Named Configs (Multi-Profile)

Create separate configs for different providers:

```bash
# Create OpenAI config. Every --set-* MUST carry -config <name>, or it writes
# to the DEFAULT config.json instead and silently builds a broken mix.
celeste config --init openai
celeste -config openai config --set-key-stdin
celeste -config openai config --set-model gpt-4o-mini

# Create Grok config
celeste config --init grok
celeste -config grok config --set-key-stdin
celeste -config grok config --show

# Use specific config
celeste -config grok chat
```

Available templates include `openai`, `grok`, `elevenlabs`, `venice`, `sakana` and `digitalocean`.

---

## 🎯 Usage

### Interactive TUI Mode

```bash
# Launch interactive TUI (default command)
celeste chat

# Use a specific named config
celeste -config grok chat
```

### Keyboard Shortcuts

| Key | Action |
|-----|--------|
| `Ctrl+C` | Cancel the running operation; press again within 3 seconds to exit |
| `PgUp/PgDown` | Scroll chat history (full page) |
| `Shift+↑/↓` | Scroll chat (3 lines at a time) |
| `↑/↓` | Navigate input history (previous messages) |
| `Enter` / `Shift+Enter` | Send a ready draft or insert a newline |
| `F2` / `F3` / `F4` | Saved checks, tracked diff or caller impact |
| `F6` / `Ctrl+R` | Capture a paste or review the captured draft |
| `F7` / `F8` | Preview images or remove the last one from the composer |
| `F9` | Inspect queued follow-ups |
| `Ctrl+G` | Accept a visible indexing offer |
| `Esc` | Back out of a panel or capture, cancel an image load or remove one attachment. Otherwise clear text. With an empty composer it interrupts the running turn |

### In-Chat Commands

#### Core Commands
| Command | Action |
|---------|--------|
| `/help` | Show available commands and keyboard shortcuts |
| `/menu` | Browse commands and press `/` to filter |
| `/shell`, `/shell refresh` | Inspect or recheck available interpreters |
| `/limits`, `/limits refresh` | Inspect or refresh model metadata |
| `/budget`, `/continue N` | Inspect the chat limit or continue after reaching it |
| `/split ID`, `/split off` | Pin or close a reference session |
| `/attach --clipboard`, `/detach N` | Stage a clipboard image or remove a staged image |
| `/links` | Inspect destinations from the last reply |
| `/clear` | Clear chat history (current session only) |
| `exit`, `quit`, `q` | Exit application (typed without a slash; or press `Ctrl+C` twice) |

#### Plan Mode
| Command | Action |
|---------|--------|
| `/plan [goal]` | Plan mode: read-only tools until you approve the plan Celeste submits (with a goal, also sends it as the prompt) |
| `/plan off` | Leave plan mode |
| `/plan show` | Show the approved plan (`.celeste/plan.json`) with each step's todo status; `celeste plan` does the same from the shell |

Approving a plan turns its steps into todo items and ends plan mode. See [docs/PLAN_MODE.md](docs/PLAN_MODE.md).

#### Provider & Model Management
| Command | Action |
|---------|--------|
| `/endpoint <provider>` | Switch to a different LLM provider (openai, grok, venice, gemini, openrouter, etc.) |
| `/set-model` | List available models for current provider with capability indicators |
| `/set-model <name>` | Switch to a specific model (validates function calling support) |
| `/set-model <name> --force` | Override model compatibility warnings |
| `/list-models` | Alias for `/set-model` |

**Examples:**
```bash
# Switch to Grok (auto-selects grok-4.20-0309-non-reasoning for tool calling)
/endpoint grok

# List Grok models with capability indicators
/set-model
# Output:
# ✓ grok-4.20-0309-non-reasoning - default (non-reasoning, no grok-4.3 routing)
# ✓ grok-4-1 - High-quality reasoning
#   grok-4-latest - Latest general model (no skills)

# Force use a non-tool model
/set-model grok-4-latest --force

# Switch to Gemini AI (AI Studio)
/endpoint gemini
```

#### Context Management & Analytics
| Command | Action |
|---------|--------|
| `/context` | Show current token usage, cost estimation, and context window status |
| `/stats` | Display usage analytics dashboard with provider/model breakdowns |
| `/export [format]` | Export current session (formats: json, md, csv) |

**Token Tracking Support by Provider:**

✅ **Full Support** (Returns usage data with automatic token tracking):
- OpenAI (gpt-4o, gpt-4o-mini, etc.)
- xAI/Grok (grok-4.20-0309-non-reasoning [xAI default], grok-build-0.1, etc.)
- Venice.ai (venice-uncensored-1-2, etc.)
- Google Gemini AI Studio (gemini-flash-latest — a Google-maintained alias; the 2.x line is retired)
- Google Vertex AI (gemini models via OpenAI endpoint)
- OpenRouter (all models)
- Anthropic Claude (native API; input, output and cache read/write tokens)
- **DigitalOcean Gradient** (Agent API with RAG - supports stream_options.include_usage)

❌ **No Support** (Uses estimation only):
- ElevenLabs (Voice-focused API)

**Examples:**
```bash
# Check current context usage
/context
# Shows: Token usage (12.5K/128K), cost ($0.034), warning level

# View analytics dashboard
/stats
# Shows: Lifetime usage, top models, provider breakdown, daily stats

# Export conversation to Markdown
/export md
# Saves to: ~/.celeste/exports/session_<id>_<timestamp>.md

# Export to JSON for programmatic access
/export json
```

**Note:** When using a provider without token tracking (ElevenLabs), Celeste CLI will estimate tokens based on character count (~4 chars = 1 token), but won't show exact API usage or costs. For accurate token tracking and context management features, use providers marked with ✅ above.

### Autonomous Agent Mode

```bash
celeste agent --goal "refactor the parser and keep the tests green"
```

Useful flags beyond `--goal`:

| Flag | Default | What it does |
|---|---|---|
| `-planner` | `true` | Run an explicit planning phase before executing. |
| `-require-verify` | `false` | Refuse to finish until the verification commands pass. |
| `-request-timeout` | `0` (30-minute cap) | Most seconds one model turn may take. A request that sends nothing for the profile's `timeout` fails sooner either way. |
| `-max-turns` | unset | Cap the number of agent turns. |
| `-no-checkpoint` | `false` | Disable checkpointing for this run. |
| `-auto-approve` | `false` | Approve every tool without prompting. **Required for unattended runs.** |

**Unattended runs need `-auto-approve`.** `celeste agent` has no interactive
approval prompt, in a terminal or otherwise. Under the default policy only
`read_file`, `list_files` and `search` are granted, so every other tool is
denied and the agent can read but never write. Rather than burning the whole turn
budget discovering that, the runner refuses to start and names the tools it cannot
execute. Pass `-auto-approve` (invoking the agent is the approval, the same
contract subagents already use), or grant specific tools in
`~/.celeste/permissions.json`.

**Passing one of the first three explicitly changes behaviour.** When the model
orchestrates server-side (see *Planning* below), celeste skips its own local
planner so the work is not planned twice. Type `-planner`, `-require-verify` or
`-request-timeout` on the command line and you override that skip and pin your
own value. That override is what lets you compare a local planner against a
server-side one. Leaving a flag off is *not* the same as passing its default.

### Checking what's actually configured

```bash
celeste config
```

Among the usual fields, the **`Planning:`** line tells you which planner is in
charge for your current model:

```
Planning:          fugu (server-side)     # the model's own conductor plans; local planner stands down
Planning:          local                  # Celeste plans locally
```

A server-side conductor leaves no local trace: celeste sees the reply and the
tool calls, not the conductor's plan or which models it consulted.

### Single Message Mode (Non-Interactive)

```bash
# Send a single message and exit
celeste message "What is the meaning of life?"

# Or use shorthand
celeste "Hello, Celeste!"
```

`celeste models`, `celeste model` and `celeste status` are not commands: on their
own they print a hint instead of reaching the model. Send one of those words with
`celeste message <word>`. Any other text, one word included, is a message.

### Session Management

```bash
# List saved sessions
celeste session --list

# Load a specific session
celeste session --load abc123def

# Clear all sessions
celeste session --clear
```

Sessions are auto-saved to `~/.celeste/sessions/` and can be resumed later. Each records the directory it ran in: `celeste resume` (and `/session list` in the chat) lists the current project's sessions first, marked `(this project)`; `celeste resume <id or name>` opens one.

In the chat:

```
/rewind [n]   Take back the last n prompts (default 1), restore the files
              those turns changed, and put the prompt back in the input box
/fork         Continue in a copy of this session; the original is kept
/undo         Undo the last file change (repeat to go back)
/diff         List the files this session changed
```

`/rewind` cannot go back past a `/compact` summary, and does not restore files changed by shell commands. A subagent's changes are restored only when the rewound turns changed a file themselves before it ran; `/diff` shows what is left.

File checkpoints (`/undo`, `/diff`, `/rewind`) stay with the session the chat started in: after `/fork`, `/session new` or `/session resume`, changes are still filed under that first session, so resuming the fork in a later run finds none of them, and resuming the original can undo the fork's changes. `/rewind` refuses to restore files when the provider reused a tool call ID from an earlier turn (Gemini sessions saved before 2.0, some local servers); use `/undo` there. With checkpoints off (no home directory) it rewinds the chat and leaves the files.

### Skills Management

```bash
# List available skills (with descriptions)
celeste skills --list

# Initialize default skill configuration files
celeste skills --init
```

### Version & Help

```bash
# Show version
celeste version
celeste --version

# Show help
celeste help
celeste --help
```

### 🔥 NSFW Mode (Venice.ai Integration)

NSFW mode provides uncensored chat and NSFW image generation via Venice.ai:

**Activating NSFW Mode:**
```bash
# In chat, type:
/nsfw

# Header will show: 🔥 NSFW • img:lustify-sdxl
```

**Image Generation Commands:**

```bash
# Generate with default model (lustify-sdxl)
image: cyberpunk cityscape at night

# Generate anime-style images
anime: magical girl with sword

# Generate dream-like images
dream: surreal cosmic landscape

# Use specific model for one generation
image[venice-sd35]: photorealistic portrait

# Upscale existing image
upscale: ~/path/to/image.jpg
```

**Model Management:**

```bash
# Set default image model
/set-model wai-Illustrious

# View available models
/set-model

# Models available:
# - lustify-sdxl (default NSFW)
# - wai-Illustrious (anime style)
# - hidream (dream-like quality)
# - nano-banana-pro
# - venice-sd35 (Stable Diffusion 3.5)
# - lustify-v7
# - qwen-image
```

**Image Quality Settings:**

All images generate with high-quality defaults:
- **Steps**: 40 (1-50, higher = more detail)
- **CFG Scale**: 12.0 (0-20, higher = stronger prompt adherence)
- **Size**: 1024x1024 (up to 1280x1280)
- **Format**: PNG (lossless)
- **Safe Mode**: Disabled (no NSFW blurring)

**Download Location:**

Images save to `~/Downloads` by default. Customize in `~/.celeste/skills.json`:

```json
{
  "downloads_dir": "~/Pictures"
}
```

**LLM Prompt Chaining:**

Ask the uncensored LLM to write prompts for you:

```
You: Write a detailed NSFW anime scene description
Celeste: [Generates detailed prompt]
You: image: [paste Celeste's prompt]
Celeste: *generates image from AI-written prompt*
```

**Returning to Safe Mode:**

```bash
/safe
# Returns to OpenAI endpoint with skills enabled
```

**Configuration:**

Add Venice.ai API key to `~/.celeste/skills.json`:

```json
{
  "venice_api_key": "your-venice-api-key",
  "venice_base_url": "https://api.venice.ai/api/v1",
  "venice_model": "venice-uncensored-1-2",
  "venice_image_model": "lustify-sdxl",
  "downloads_dir": "~/Downloads"
}
```

**Limitations:**

- Function calling disabled in NSFW mode (Venice uncensored doesn't support it)
- Skills are unavailable (use /safe to re-enable)
- Video generation not available (Venice API limitation)

---

## 🏗 Architecture

### Project Structure

```
celeste-cli/
├── cmd/celeste/               # Main application
│   ├── main.go               # CLI entry point
│   ├── tui/                  # Bubble Tea TUI components
│   │   ├── app.go           # Main TUI model & update loop
│   │   ├── chat.go          # Scrollable viewport (messages)
│   │   ├── input.go         # Text input + history
│   │   ├── skills.go        # Skills panel (execution status)
│   │   ├── styles.go        # Lip Gloss theme (corrupted aesthetic)
│   │   ├── streaming.go     # Simulated typing animation
│   │   └── messages.go      # Bubble Tea messages (events)
│   ├── tools/             # Unified tool system
│   │   ├── builtin/       # All built-in tool implementations
│   │   └── mcp/           # MCP client for external tools
│   ├── permissions/       # Tool permission system
│   ├── context/           # Token budget & context management
│   ├── llm/                 # LLM client
│   │   ├── client.go        # OpenAI-compatible client
│   │   ├── stream.go        # Streaming handler (SSE)
│   │   └── providers_test.go # Provider compatibility tests
│   ├── config/              # Configuration management
│   │   ├── config.go        # JSON config (load/save/named)
│   │   └── session.go       # Session persistence
│   └── prompts/             # System prompt and persona
│       ├── compose.go       # System prompt: persona first, then the per-request part
│       ├── profile.go       # Persona profiles: decrypt, or the public persona
│       ├── personacrypt/    # AES-256-GCM sealing for the persona
│       └── persona/         # Encrypted persona (all rights reserved; make sync-persona)
├── docs/                     # Documentation
│   ├── LLM_PROVIDERS.md     # Provider compatibility guide
│   ├── CAPABILITIES.md      # What Celeste can do (ecosystem)
│   ├── PERSONALITY.md       # Persona profiles, licensing, sliders
│   └── ROUTING.md           # Sub-agent routing (ecosystem)
├── LICENSE                   # MIT License
├── CHANGELOG.md             # Version history
├── CONTRIBUTING.md          # Contribution guidelines
├── SECURITY.md              # Security policy
└── README.md                # This file
```

### Component Flow Diagram

```mermaid
%%{init: {'theme':'base', 'themeVariables': {'primaryColor':'#4a90e2','secondaryColor':'#7c3aed','tertiaryColor':'#10b981','primaryTextColor':'#fff','lineColor':'#6c757d','fontSize':'14px'}}}%%
flowchart TB
    subgraph CLI["🖥️ CLI Entry (main.go)"]
        style CLI fill:#e8f4f8,stroke:#4a90e2,stroke-width:2px
        Main[Parse Args] --> |chat| TUI[Launch TUI]
        Main --> |config| Config[Config Manager]
        Main --> |session| Session[Session Manager]
        Main --> |skills| Skills[Skills Registry]
        Main --> |help| Help[Print Help]
    end

    subgraph TUI_Layer["🎨 TUI Layer (Bubble Tea)"]
        style TUI_Layer fill:#f3e8ff,stroke:#7c3aed,stroke-width:2px
        TUI --> Header[Header Bar]
        TUI --> Viewport[Chat Viewport]
        TUI --> Input[Text Input + History]
        TUI --> SkillsPanel[Skills Panel]
        TUI --> Status[Status Bar]
    end

    subgraph Backend["⚙️ Backend (Business Logic)"]
        style Backend fill:#fef3c7,stroke:#f59e0b,stroke-width:2px
        Input --> |user message| LLM[LLM Client]
        LLM --> |stream chunks| Stream[Streaming Handler]
        Stream --> |SSE parsing| SimType[Simulated Typing]
        SimType --> |char-by-char| Viewport
        LLM --> |tool_calls detected| Executor[Skill Executor]
        Executor --> |lookup| Registry[Skills Registry]
        Registry --> |execute| Handler[Skill Handler]
        Handler --> |result| Executor
        Executor --> |tool result| LLM
        LLM --> |final response| Stream
    end

    subgraph Storage["💾 Persistence Layer"]
        style Storage fill:#d1fae5,stroke:#10b981,stroke-width:2px
        Config --> ConfigFiles["~/.celeste/config.json"]
        Session --> SessionFiles["~/.celeste/sessions/*.json"]
        Handler --> |reminders/notes| LocalStorage["~/.celeste/reminders.json"]
    end

    subgraph External["🌐 External APIs"]
        style External fill:#fee2e2,stroke:#ef4444,stroke-width:2px
        Handler --> |weather| WttrIn[wttr.in API]
        Handler --> |tarot| TarotAPI[Tarot Function]
        Handler --> |nsfw/images| VeniceAI[Venice.ai]
        Handler --> |currency| ExchangeRate[ExchangeRate-API]
        Handler --> |twitch| TwitchAPI[Twitch API]
        Handler --> |youtube| YouTubeAPI[YouTube Data API]
    end

    classDef entryPoint fill:#4a90e2,stroke:#357abd,color:#fff
    classDef uiComponent fill:#7c3aed,stroke:#6b21a8,color:#fff
    classDef business fill:#f59e0b,stroke:#d97706,color:#fff
    classDef storage fill:#10b981,stroke:#059669,color:#fff
    classDef external fill:#ef4444,stroke:#dc2626,color:#fff

    class Main,TUI entryPoint
    class LLM,Stream,Executor business
    class ConfigFiles,SessionFiles,LocalStorage storage
    class WttrIn,TarotAPI,VeniceAI,ExchangeRate,TwitchAPI,YouTubeAPI external
```

### Data Flow: User Message → Response

1. **User Input** → Text input component (with history)
2. **TUI Update** → Bubble Tea update loop processes input
3. **LLM Request** → Client sends message + tools to OpenAI/Grok
4. **Stream Parse** → Parse SSE chunks (text or tool_calls)
5. **Tool Execution** (if tool_calls):
   - Executor receives tool call JSON
   - Registry looks up skill handler
   - Handler executes (local or API call)
   - Result sent back to LLM
6. **Response Stream** → LLM generates natural language response
7. **Simulated Typing** → Character-by-character rendering (if enabled)
8. **Viewport Update** → Chat history updates with new message
9. **Session Save** → Auto-save conversation to disk

---

## 🎨 Theming

The TUI uses the **corrupted-theme** color palette inspired by Celeste's abyss aesthetic:

| Color | Hex | RGB | Usage |
|-------|-----|-----|-------|
| **Accent** | `#d94f90` | `rgb(217, 79, 144)` | Headers, prompts, highlights, user messages |
| **Purple** | `#8b5cf6` | `rgb(139, 92, 246)` | Function calls, secondary elements, skill names |
| **Dark Purple** | `#6d28d9` | `rgb(109, 40, 217)` | Borders, subtle accents |
| **Background** | `#0a0a0a` | `rgb(10, 10, 10)` | Main background (terminal) |
| **Surface** | `#1a1a1a` | `rgb(26, 26, 26)` | Elevated surfaces, panels |
| **Text** | `#f5f1f8` | `rgb(245, 241, 248)` | Primary text, assistant messages |
| **Muted** | `#7a7085` | `rgb(122, 112, 133)` | Hints, timestamps, secondary text |
| **Success** | `#10b981` | `rgb(16, 185, 129)` | Skill success indicators |
| **Error** | `#ef4444` | `rgb(239, 68, 68)` | Errors, warnings |

### Demonic Eye Animation

When Celeste is thinking, a demonic eye animation plays:

```
👁️  → 👀 → ◉◉ → ●● (pulsing)
```

Colors pulse between magenta (`#d94f90`) and red (`#dc2626`) to show "corruption deepening."

---

## 🔧 Development

### Prerequisites

- **Go 1.26+** (matches the toolchain in `go.mod`)
- **Terminal** with 256-color support (iTerm2, Alacritty, Windows Terminal, etc.)
- **API Keys** (for testing skills):
  - Chat uses the provider you configure. Local endpoints can run without an OpenAI account.
  - Venice.ai API key (optional, for NSFW/image skills)
  - YouTube Data API key (optional, for YouTube skill)
  - Twitch Client ID (optional, for Twitch skill)

### Building from Source

```bash
cd celeste-cli
go mod tidy
go build -o celeste ./cmd/celeste
```

### Running Tests

```bash
# Run all tests
go test ./...

# Run with coverage
go test -cover ./...

# Run specific package
go test ./cmd/celeste/skills -v

# Run provider compatibility tests
OPENAI_API_KEY=sk-xxx go test ./cmd/Celeste/llm -run TestOpenAI_FunctionCalling -v
```

### Code Quality Checks

```bash
# Format code
gofmt -w ./cmd

# Run linter
go vet ./...

# Check for unused imports
goimports -w ./cmd
```

### Dependencies

| Package | Purpose | Version |
|---------|---------|---------|
| `github.com/charmbracelet/bubbletea` | TUI framework | v1.3.10 |
| `github.com/charmbracelet/bubbles` | TUI components (viewport, textinput) | v0.21.0 |
| `github.com/charmbracelet/lipgloss` | Styling engine | v1.1.0 |
| `github.com/sashabaranov/go-openai` | OpenAI client (streaming, function calling) | v1.20.4 |
| `github.com/google/uuid` | UUID generation | v1.6.0 |
| `github.com/skip2/go-qrcode` | QR code generation | v0.0.0-20200617195104 |
| `github.com/stretchr/testify` | Testing framework | v1.11.1 |

### Branch Strategy

- **main** - Stable releases only
- **feature/bubbletea-tui** - Current development branch (TUI implementation)
- Feature branches - Fork from `feature/bubbletea-tui`

---

## 🔍 Troubleshooting

### No API Key Configured

**Error:**
```
No API key configured.
Set CELESTE_API_KEY environment variable or run: celeste config --set-key-stdin
```

**Solution:**
```bash
celeste config --set-key-stdin
```

Or use environment variable:
```bash
export CELESTE_API_KEY="sk-your-key"
celeste chat
```

### Skills Not Working

**Symptom:** LLM says "I don't have access to real-time data" when asking for weather, etc.

**Possible Causes:**
1. **Provider doesn't support function calling** - See [LLM Provider Compatibility](#-llm-provider-compatibility)
2. **Skill config missing** - Check `~/.celeste/skills.json` for required API keys

**Solution:**
```bash
# Check tool support for a model on a configured profile
celeste -config openai config --limits gpt-4.1-mini
celeste -config openai chat
```

### Streaming Looks Choppy

**Symptom:** Text appears in large chunks instead of smooth typing

**Solution:** Enable simulated typing:
```bash
celeste config --simulate-typing true
celeste config --typing-speed 60  # Adjust speed (1-1000 chars per second)
```

### Session Not Saving

**Symptom:** Conversations don't persist between runs

**Cause:** Sessions directory not writable or doesn't exist

**Solution:**
```bash
# Check permissions
ls -la ~/.celeste/sessions/

# If missing, create it
mkdir -p ~/.celeste/sessions/
chmod 755 ~/.celeste/sessions/
```

### TUI Rendering Issues

**Symptom:** Screen flickering, garbled text, or broken layout

**Possible Causes:**
1. Terminal doesn't support 256 colors
2. Terminal size too small
3. Environment variable issues

**Solution:**
```bash
# Check terminal capabilities
echo $TERM        # Should be xterm-256color or similar
tput colors       # Should return 256

# Set TERM if needed
export TERM=xterm-256color

# Ensure minimum terminal size (80x24)
resize  # Check current size
```

### Build Errors

**Error:** `go: updates to go.mod needed; to update it: go mod tidy`

**Solution:**
```bash
go mod tidy
go build -o celeste ./cmd/celeste
```

**Error:** `package X is not in GOROOT`

**Solution:**
```bash
# Update dependencies
go get -u ./...
go mod tidy
```

---

## 📖 Documentation

Comprehensive documentation for developers and contributors:

### Core Documentation

- **[ARCHITECTURE.md](docs/ARCHITECTURE.md)** - System design, component relationships, and data flow diagrams
- **[TESTING.md](docs/TESTING.md)** - Testing guide with examples, coverage reports, and best practices
- **[CONTRIBUTING.md](docs/CONTRIBUTING.md)** - How to contribute: adding skills, providers, and commands
- **[LLM_PROVIDERS.md](docs/LLM_PROVIDERS.md)** - Provider compatibility matrix and setup guides
- **[ACP.md](docs/ACP.md)** - Using celeste in Zed and JetBrains (`celeste acp`)
- **[STYLE_GUIDE.md](docs/STYLE_GUIDE.md)** - Code formatting standards and conventions

### Upgrading and Features

- **[MIGRATING-2.0.md](MIGRATING-2.0.md)** - Upgrading from 1.x: every change that can affect an existing setup
- **[HOOKS.md](docs/HOOKS.md)** - `hooks.json`, grimoire hooks, approving a repository's hooks (`celeste hooks`)
- **[PERMISSIONS.md](docs/PERMISSIONS.md)** - `permissions.json`: the rule order, argument-scoped rules and the permission prompt
- **[SANDBOX.md](docs/SANDBOX.md)** - The optional OS sandbox for `bash`
- **[SUBAGENTS.md](docs/SUBAGENTS.md)** - Typed subagents (`explore`, `review`, `general`)
- **[PLAN_MODE.md](docs/PLAN_MODE.md)** - `/plan` and `celeste plan`
- **[STEERING.md](docs/STEERING.md)** - Stream rules, the watchdog and the completion gate
- **[PERSONALITY.md](docs/PERSONALITY.md)** - Persona profiles, the public persona, `celeste persona verify`
- **[2.1 test builds](docs/TEST-BUILDS.md)** and [edit format evaluation](docs/EDIT-EVALUATION.md)
- **[ROADMAP.md](docs/ROADMAP.md)** - 2.1 implementation and remaining validation
- **[COMPARISON.md](docs/COMPARISON.md)** - Feature comparison with other coding agents

### Validate a build

Run `celeste tui selfcheck --json`, `celeste shell --json` and `celeste index selfcheck`.
For test commands and coverage reports see [TESTING.md](docs/TESTING.md).
For native testing see the [Windows guide](docs/WINDOWS-2.1-TEST.md).

---

## 🤝 Contributing

We welcome contributions! Please see [CONTRIBUTING.md](docs/CONTRIBUTING.md) for detailed guidelines.

### Quick Start for Contributors

1. **Fork the repository**
2. **Create a feature branch** from `feature/bubbletea-tui`:
   ```bash
   git checkout feature/bubbletea-tui
   git checkout -b feature/your-feature-name
   ```
3. **Make your changes**
4. **Test thoroughly**:
   ```bash
   go test ./...
   go vet ./...
   gofmt -l ./cmd  # Should return nothing
   ```
5. **Submit a pull request** to `feature/bubbletea-tui`

### Areas for Contribution

- 🧪 **Testing** - Provider compatibility tests, skill unit tests, integration tests
- 📚 **Documentation** - Improve guides, add examples, translate to other languages
- 🎨 **Themes** - Alternative color schemes, terminal themes
- 🔮 **Skills** - New skill implementations (requires function calling support)
- 🐛 **Bug Fixes** - See [GitHub Issues](https://github.com/whykusanagi/celeste-cli/issues)
- ⚡ **Performance** - Optimize streaming, reduce memory usage

### Testing Your Changes

Before submitting a PR:

```bash
# Build succeeds
go build -o celeste ./cmd/celeste

# All tests pass
go test ./...

# No vet warnings
go vet ./...

# Code is formatted
gofmt -w ./cmd
git diff  # Should show no changes

# TUI works
./celeste chat
```

---

## 📄 License

This project is licensed under the **MIT License** - see the [LICENSE](LICENSE) file for details.

**Except Celeste's persona.** The encrypted persona profiles in `cmd/celeste/prompts/persona/`,
and the persona they contain, are © whyKusanagi, all rights reserved, and are not covered by the
MIT License (see [cmd/celeste/prompts/persona/LICENSE](cmd/celeste/prompts/persona/LICENSE)).
Official release binaries carry the full persona; builds from source run a minimal public
persona. See [docs/PERSONALITY.md](docs/PERSONALITY.md).

---

## 🔗 Links

- [Documentation](docs/)
- [Contributing](CONTRIBUTING.md)
- [Security Policy](SECURITY.md)
- [Changelog](CHANGELOG.md)

---

## 🙏 Acknowledgments

- **[Charm](https://charm.sh/)** - Bubble Tea, Bubbles, and Lip Gloss TUI frameworks
- **[sashabaranov/go-openai](https://github.com/sashabaranov/go-openai)** - OpenAI Go client
- **OpenAI** - Function calling API
- **xAI** - Grok API
- **Venice.ai** - Uncensored AI models
- **wttr.in** - Free weather API

---

## 📞 Support

- **Issues:** [GitHub Issues](https://github.com/whykusanagi/celeste-cli/issues)
- **Security:** See [SECURITY.md](SECURITY.md)
- **Documentation:** [docs/](docs/)
- **Community:** [Discord](https://discord.gg/whykusanagi) (coming soon)

---

<div align="center">

**Built with 💜 by [@whykusanagi](https://github.com/whykusanagi)**

</div>
