# Celeste command reference

[First run](../README.md#first-run) · [Profiles](#named-profiles) · [Shells](#shells) · [Chat commands](#chat-commands) · [Sessions](#sessions) · [Automation](#automation)

## Named profiles

The main profile lives in `~/.celeste/config.json`. A named profile uses
`~/.celeste/config.NAME.json`. Initialize it once, then keep `-config NAME`
before the subcommand. Omitting it changes the default profile instead.

```sh
celeste config --init openai
celeste -config openai config --set-key-stdin
celeste -config openai config --show
celeste -config openai chat
```

Replace `openai` with `grok`, `sakana` or `venice` to start from that template.
See [provider configuration](LLM_PROVIDERS.md) for other services and
[Collections](COLLECTIONS.md) for xAI document search. Before loading a
2.0 profile, read [credential migration and rollback](MIGRATING-2.1.md).

`celeste providers` lists 11 registered providers. Celeste supports **9 chat providers**.
DigitalOcean runs its own tools and ElevenLabs provides voice. The shipped
**Google Vertex AI** (gemini-2.0-flash, unverified) default needs confirmation
against your project. Venice tool support depends on the model.

Use `/limits` to see which capabilities come from the provider and which
come from defaults. `/limits refresh` requests new metadata. To check from
another process, replace `MODEL_ID` with the ID reported by your provider.

```sh
celeste -config venice config --limits MODEL_ID
```

To preserve a configured model, set `"pin_model": true` in its profile or
`CELESTE_PIN_MODEL=1` for that run. In chat, `/set-model NAME --force` pins
a selection until you change endpoints. After a failed switch, check F9
before choosing another profile. A successful switch can resume queued work.

### Environment and display

Environment variables take precedence over saved settings. `CELESTE_API_KEY`,
`CELESTE_API_ENDPOINT` and `TAROT_AUTH_TOKEN` override `api_key`, `base_url`
and `tarot_auth_token` for the profile you start with (`chat`, `message`,
`agent`, `serve`). They apply to that run only. They are never written to a
config file, and `/endpoint` switches to the target profile's own settings.
A blank variable is ignored. `VENICE_API_KEY` is only a fallback for the
`venice` endpoint when `skills.json` has no Venice key.

Set `simulate_typing` to `false` for instant replies. With typing enabled,
`typing_speed` defaults to 60 characters per second. A 50 ms tick sets an
effective floor of 20 characters per second.

| Setting | Effect |
| --- | --- |
| `CELESTE_REDUCED_MOTION=1` | Show replies immediately and use static progress |
| `CELESTE_ASCII=1` | Simplify interface markers and graph connectors |
| `NO_COLOR=1` | Remove styling from the final chat frame |

## Shells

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

## Chat commands

Start `celeste chat` in the project root. Celeste reads `.grimoire`, `AGENTS.md`
and `CLAUDE.md` from the workspace up to the Git root. Run `celeste init` to
create a project file or `celeste init --agents` to include `AGENTS.md`.
Existing files are preserved.

### Core commands
| Command | Action |
|---------|--------|
| `/help` | Show available commands and keyboard shortcuts |
| `/menu` | Browse commands and press `/` to filter |
| `/shell`, `/shell refresh` | Inspect or recheck available interpreters |
| `/effort LEVEL` | Choose `low`, `medium`, `high` or `max`. [Astra](LLM_PROVIDERS.md#gpt-6-astra) also accepts `xhigh`. Use `off` to clear the override. |
| `/limits`, `/limits refresh` | Inspect or refresh model metadata |
| `/budget`, `/continue N` | Inspect the chat limit or continue after reaching it |
| `/split ID`, `/split off` | Pin or close a reference session |
| `/attach --clipboard`, `/detach N` | Stage a clipboard image or remove a staged image |
| `/links` | Inspect destinations from the last reply |
| `/clear` | Clear chat history (current session only) |
| `exit`, `quit`, `q` | Exit application (typed without a slash, or press `Ctrl+C` twice) |

### Plan mode
| Command | Action |
|---------|--------|
| `/plan [goal]` | Start read-only planning with an optional goal |
| `/plan off` | Leave plan mode |
| `/plan show` | Show the approved plan (`.celeste/plan.json`) with each step's todo status; `celeste plan` does the same from the shell |

Approving a plan turns its steps into todo items and ends plan mode. See [plan mode](PLAN_MODE.md).

### Providers and models
| Command | Action |
|---------|--------|
| `/endpoint <provider>` | Switch to a different LLM provider (openai, grok, venice, gemini, openrouter, etc.) |
| `/set-model` | List available models for current provider with capability indicators |
| `/set-model <name>` | Switch to a specific model (validates function calling support) |
| `/set-model <name> --force` | Override model compatibility warnings |
| `/list-models` | Alias for `/set-model` |

### Context and usage
| Command | Action |
|---------|--------|
| `/context` | Show current token usage, cost estimation, and context window status |
| `/costs` | Show the session's request count, token usage and estimated cost. Check provider billing for actual charges. |
| `/stats` | Display usage analytics dashboard with provider/model breakdowns |
| `/export [format]` | Export current session (formats: json, md, csv) |

Chat defaults to 25 model turns per request. Use `/budget 40` for the next
request or `/budget session 60` for the session. A one-time limit takes
precedence. `/budget reset` clears both overrides. After a limit stop,
`/continue 40` allows another bounded attempt. These limits accept 1–200
turns. Permission checks and spending limits still apply.

### Token tracking

Anthropic Claude reports input, output, cache reads and cache writes.
OpenAI, Grok, Venice, Gemini, Vertex, OpenRouter and DigitalOcean can also
return usage. When usage is missing, Celeste estimates the count.
ElevenLabs voice has no chat token report.

### Images and clipboard

Use `/attach --clipboard` or `/attach PATH` for an image you want the model
to inspect. F7 reviews the staged image. F8 removes it without sending the
draft. If reading the Windows clipboard times out, retry or use
a file path. See [the attachment checks](WINDOWS-2.1-TEST.md).

Image generation is separate from image input. With a configured Venice
account, `/nsfw` switches modes and `/safe` restores the previous selection.
Review the provider and model before sending. See [media tools](TOOLS.md#media).

## Sessions

`celeste resume` lists sessions with the current project first.
`celeste resume ID` opens a saved session from `~/.celeste/sessions/`.

| Chat command | Effect |
| --- | --- |
| `/diff` | Inspect files changed this session |
| `/undo` | Restore the last checkpointed file change |
| `/rewind N` | Take back N prompts and put the prompt back in the composer |
| `/fork` | Continue in a copy of the session |
| `/compact` | Summarize earlier context |
| `/handoff` | Prepare editable notes for a new session |

Rewind stops at a compaction summary. It cannot undo arbitrary shell
commands. Review `/diff` for any remaining work, including subagent edits.

## Automation

`celeste message "Explain a Go interface"` sends one prompt without tools.
Use [managed review](MANAGED-RUNS.md) for a bounded, read-only task with
machine-readable results. For a standard agent run, first configure the
[permissions](PERMISSIONS.md) needed for the task.

```bash
celeste agent --goal "refactor the parser and keep the tests green"
```

### Flags for standard agent runs

| Flag | Default | What it does |
|---|---|---|
| `-planner` | `true` | Run an explicit planning phase before executing. |
| `-require-verify` | `false` | Refuse to finish until the verification commands pass. |
| `-request-timeout` | `0` (30-minute cap) | Most seconds one model turn may take. A request that sends nothing for the profile's `timeout` fails sooner either way. |
| `-max-turns` | unset | Cap the number of agent turns. |
| `-no-checkpoint` | `false` | Disable checkpointing for this run. |
| `-auto-approve` | `false` | Approve every tool without prompting. |

The standard agent cannot prompt for approval. Use narrow permission rules.
`--auto-approve` grants every tool request. Explicit planner, verification
or request-timeout flags override the default behavior for models that
orchestrate their own work.

## Troubleshooting

| Symptom | Check |
| --- | --- |
| Wrong model or key | Run `celeste -config NAME config --show` and inspect any environment overrides. |
| No shell tools | Check `celeste shell --json`, then `/shell refresh` in chat. |
| Incomplete graph | Use `/index` to confirm scope and freshness, then `/index update`. |
| Lost paste or held image | Run `celeste tui selfcheck --json` for offline checks, then try the [terminal tests](WINDOWS-2.1-TEST.md). |
| Missing tool | Check `/limits` and [tool availability](TOOLS.md). |
| Wrong executable | Compare `celeste version` with `command -v celeste` or PowerShell's `Get-Command celeste`. |
