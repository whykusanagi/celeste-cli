# Command Routing

How user input is routed through the TUI to modes, tools, and LLM providers.

## Slash Commands

`tui/app.go` dispatches Bubble Tea events to focused handlers in `tui/update_*.go`.
`update_keys.go` handles input and `update_commands.go` handles slash commands.
A captured multiline paste remains literal text, including lines starting with `/`.
See the [chat controls](WHATS-NEW-2.1.md#review-a-change-in-chat).

```mermaid
flowchart TD
    Input["User Input"] --> Parse{"Slash command?"}
    Parse -->|No| LLM["Send to LLM"]
    Parse -->|Yes| Dispatch["Command Dispatch"]

    Dispatch --> Agent["/agent → agent/runtime.go"]
    Dispatch --> Orch["/orchestrate → orchestrator/"]
    Dispatch --> Plan["/plan → plan mode (approved plan in .celeste/plan.json)"]
    Dispatch --> Graph["/graph → graph browser view"]
    Dispatch --> Index["/index → dependency tree"]
    Dispatch --> Grim["/grimoire → read .grimoire"]
    Dispatch --> Mem["/memories → memory manager"]
    Dispatch --> Coll["/collections → collections view"]
    Dispatch --> Settings["/endpoint /model /effort /nsfw /safe"]
    Dispatch --> Info["/costs /context /help /clear"]
```

## Chat Message Flow

Non-command messages go through the LLM streaming pipeline:

```mermaid
sequenceDiagram
    participant User
    participant TUI as TUI (app.go)
    participant Adapter as TUIClientAdapter
    participant Loop as loop.Loop
    participant LLM as LLM Backend
    participant Tools as Tool Registry

    User->>TUI: Send message
    TUI->>TUI: AddUserMessage
    TUI->>Adapter: RunTurn()
    Adapter->>Loop: Run() on its own goroutine
    Loop->>LLM: SendMessageStreamEvents()

    loop Real-time streaming
        Loop-->>TUI: StreamChunkMsg (content delta, in a TurnEventMsg)
        TUI->>TUI: Typing animation + corruption at cursor
    end

    alt Has tool_calls
        Loop-->>TUI: ToolTurnMsg, ToolStartMsg
        Loop->>Tools: Registry.Execute() per tool (parallel when safe)
        Tools-->>Loop: Tool results
        Loop-->>TUI: ToolResultMsg, HistoryMsg
        Loop->>LLM: Re-send with results (auto-loop)
    else No tool_calls
        Loop-->>TUI: StreamDoneMsg, then TurnDoneMsg
        TUI->>TUI: Final content + session persist
    end
```

## Tool Execution Loop

Tools auto-loop on `loop.Loop` with a turn cap (`max_tool_iterations`,
default 25) and the identical-call (3) and no-progress (6) guards:

```mermaid
flowchart TD
    Response["LLM Response"] --> HasTools{"Has tool_calls?"}
    HasTools -->|No| Display["Display response"]
    HasTools -->|Yes| Execute["loop.Loop: Registry.Execute() per tool"]
    Execute --> Results["Add tool results to the history"]
    Results --> Cap{"Turn < cap?"}
    Cap -->|Yes| Resend["Re-send to LLM"]
    Resend --> Response
    Cap -->|No| Stop["Safety cap reached"]
```

## Provider Detection

Provider is auto-detected from the `base_url` in config:

| URL Pattern | Provider | Features |
|---|---|---|
| `api.x.ai` | Grok/xAI | Collections, 2M context |
| `api.openai.com` | OpenAI | Full function calling |
| `api.anthropic.com` | Anthropic | Native SDK, prompt caching |
| `api.venice.ai` | Venice | NSFW, image generation |
| `generativelanguage.googleapis.com` | Gemini | Free tier |
| `openrouter.ai` | OpenRouter | Multi-model |

## Model Routing (chat vs agent model)

Celeste resolves the LLM model per **mode**, because chat and agent work have
different requirements:

| Mode | Model used | Why |
|---|---|---|
| chat, TTS | `config.model` | no tool calling required |
| agent, `/orchestrate`, subagents | `config.ResolveAgentModel()` → `config.agent_model` if set, else `config.model` | **requires function calling** |

```mermaid
flowchart TD
    Enter{"Entering a mode"} -->|chat / TTS| ChatM["use config.model"]
    Enter -->|agent / orchestrate / subagent| Resolve["ResolveAgentModel()"]
    Resolve -->|agent_model set| AgentM["use config.agent_model"]
    Resolve -->|unset| Fallback["fall back to config.model"]
    AgentM --> Guard{"SupportsTools?"}
    Fallback --> Guard
    Guard -->|no| Warn["⚠️ warn: model can't call tools — agent work may flail/hallucinate"]
    Guard -->|yes| Run["run"]
```

- The seam is `agent.Options.Model` (per-run override). The subagent manager
  (`buildAgentOptions`) and MCP `runAgentMode` set it to `ResolveAgentModel()`.
- **Capability guardrail** (`agent/runtime.go`): on runner start, if the resolved
  model fails `providers.NewModelDetection(provider).SupportsTools(model)`, a loud
  warning is printed. This is **provider-agnostic** — it catches tool-less Venice
  models (e.g. `e2ee-venice-uncensored-24b-p`), tool-less OpenRouter models, older OpenAI/instruct models,
  etc., not just grok.
- **Live catalogs are authoritative** for providers that publish capability:
  - **OpenRouter** — `https://openrouter.ai/api/v1/models`, per-model
    `supported_parameters` includes `"tools"`.
  - **Venice** — `https://api.venice.ai/api/v1/models`, per-model
    `model_spec.capabilities.supportsFunctionCalling`.
  Both come from the one per-provider model catalog (`providers/catalog.go`,
  cached in memory and on disk for 24h), and `SupportsTools` falls back to a name
  heuristic only when no catalog is loaded. The same catalog decides which model
  runs: a retired configured model is replaced by the provider's current one
  (`providers.ResolveModel`). This is far more accurate than
  guessing from the name (e.g. Venice `venice-uncensored-1-2` *does* support tools
  while some `e2ee-*-uncensored` models don't). A future task adds an interactive
  picker that surfaces capability + cost from these same catalogs.
- `reconcileModel` applies the same deprecated-model migration (the grok-4-1-*
  trap) to `agent_model` as to `model`.

## /orchestrate lanes

`/orchestrate` first sorts a goal into a lane (code, content, media,
review, research) by keywords; the lane picks the models.
Keywords match whole words (a plural or `-ed`/`-ing` form counts; `.go`,
`.py` and the like match file extensions), so "trust" no longer counts as
"rust". With `jev_route: on`, a Jev choice question picks the lane and the
keywords are the fallback; `shadow` shows Jev's pick as an orchestrator
event. See [STEERING.md](STEERING.md).

## MCP Routing

When running as an MCP server (`celeste serve`), requests route through:

```mermaid
flowchart LR
    Client["MCP Client"] -->|stdio/SSE| Server["Server.dispatch()"]
    Server --> Celeste["celeste tool"]
    Server --> Content["celeste_content"]
    Server --> Status["celeste_status"]

    Celeste -->|chat| Chat["runChatMode\n(tools auto-loop)"]
    Celeste -->|agent| Agent["runAgentMode\n(autonomous)"]
```

Built with [Celeste CLI](https://github.com/whykusanagi/celeste-cli)
