# LLM Providers

Celeste supports **9 chat providers**. The full registry contains Celeste's 49 tools. `celeste providers` also lists
DigitalOcean and ElevenLabs. Tool and image support vary by model and endpoint.

## Model discovery

Use `/limits` in chat to inspect the current model and `/limits refresh` to
request updated metadata. For JSON, run
`celeste -config venice config --limits deepseek-v4-1-flash` with your own
profile and model ID. Check the context window, maximum response size, tool
and image support separately. A provider may publish only some of these.

Capability lookups share in-flight requests and a 24-hour in-process cache
scoped by provider, base URL and credential. Check each value's source.
Configured context, server probes and model defaults can fill gaps. If neither
the catalog nor a model default gives an output limit, the value stays unknown.
A reported ceiling can still be reduced by the
remaining context or endpoint policy. See the [provider matrix](PROVIDER_AUDIT_MATRIX.md).

## Optional native compaction

Set `"native_compaction": true` in the active chat profile to enable supported
Anthropic or OpenAI Responses compaction. Use `/compact`, then resume with the
same profile, endpoint and model to preserve replay. Changing them can leave
only a partial local excerpt. Treat saved sessions as private. See the
[replay and fallback checks](TEST-BUILDS.md#optional-previews).

## Chat providers

| Provider | Tools | Collections | Notes |
|----------|-------|-------------|-------|
| **Grok/xAI** | ✅ | ✅ Native | Collections search
| **OpenAI** | ✅ | ❌ | Responses API and Chat Completions fallback
| **Anthropic** | ✅ Native | ❌ | Native Messages API
| **Gemini (Google)** | ✅ | ❌ | Multi-modal; needs v1.15.0+ for agent mode (see below)
| **Venice.ai** | ⚠️ Per model | ❌ | Tool calling depends on the model
| **Vertex AI** | ✅ | ❌ | GCP enterprise; default `gemini-2.0-flash` unverified
| **OpenRouter** | ✅ Model-dep | ❌ | Model and route restrictions apply
| **Sakana AI** | ✅ | ❌ | Fugu/Fugu Ultra, 1M ctx (the default)
| **Local** | ✅ | ❌ | mlx-vlm, Ollama, LM Studio, llama.cpp (see below)

**Which model runs:** celeste uses the model the provider serves now. It reads the provider's `/models` list at startup (OpenAI, Grok, Anthropic, OpenRouter, Sakana, Venice), caches it for 24 hours in `~/.celeste/cache/models`, and if your configured model has been retired it falls back to the provider's current default and says so (in the chat, or on stderr for `celeste agent`, `celeste message` and the `serve` log). The config file is not rewritten. A model is replaced only when celeste is sure it's gone: IDs match case-insensitively; OpenRouter presets (`@...`), fine-tunes (`ft:...`) and path-like IDs are never replaced; and for Anthropic, OpenAI and xAI a model missing from the list is checked with `GET /models/{id}` first (200 keeps it, 404 replaces it, anything else keeps it). A Grok fallback never picks grok-4.3 or the grok-4-1-* family. Turn resolution off with `"pin_model": true` or `CELESTE_PIN_MODEL=1`; `/set-model <name> --force` pins a model for the session until the next endpoint switch. Right after switching endpoints with no cached list, the first message may still go to the old profile's model until the list loads (a few seconds at most). Orchestrator lanes resolve on their own endpoints. Providers without a list (Gemini, Vertex, DigitalOcean, local) use the configured model as is. Registry defaults are offline fallbacks only.

**Grok:** `celeste config --init grok` then `celeste -config grok config --set-key-stdin` and `celeste -config grok chat`.

**Sakana/Fugu:** `celeste config --init sakana` then `celeste -config sakana config --set-url https://api.sakana.ai/v1 --set-key-stdin --set-model fugu` (or `fugu-ultra`), then `celeste -config sakana chat`. OpenAI-compatible chat completions; reasoning effort is fixed server-side (default high).

**Anthropic:** `celeste -config anthropic config --set-url https://api.anthropic.com --set-key-stdin`. Use the host without `/v1`: celeste adds `/v1/messages` for chat and `/v1/models` for the model list. A base URL that already ends in `/v1` (what earlier versions printed) still works.

**Anthropic prompt caching and `/effort`:** celeste caches the tools, the persona (the first system block, with its own breakpoint, so `/user` or a new day re-writes only the system prompt's dynamic part) and the conversation, and a toggle of `/effort` changes nothing in them: celeste sends the same bytes, and only the request's thinking settings change. Anthropic keeps a separate prompt cache for each effort setting, though (thinking on or off counts too), so the first request after you change `/effort` finds nothing cached for the new setting and writes the whole prefix again: the tools, the system prompt and the conversation (about 23K tokens in one measured chat). That is one full re-write per change, then caching resumes. If you switch back to an earlier setting while its entry is still cached (Anthropic keeps an entry for 5 minutes after its last use), that request reads the earlier entry and writes only what the conversation gained since. celeste itself never changes the thinking setting within a tool turn: on budget-thinking models (Sonnet 4.5, Opus 4.5, Haiku 4.5) a turn that started with thinking keeps it until the turn ends, and a turn that started without it stays without it. If you run `/effort` while a tool loop is running, turning thinking off (or, on adaptive models, changing the effort) applies to the next request in that turn; turning it on for a budget-thinking model waits for the next turn. To avoid the re-writes, pick an effort for the session rather than switching back and forth.

**Collections (Grok only):** Management key + `celeste collections create/upload/enable`.

Use `celeste providers --tools` to check tool support.

### GPT-6 Astra

For a new OpenAI profile, run `celeste config --init openai` and then
`celeste -config openai config --set-key-stdin`. Enter your API key at the
hidden prompt. Skip those steps if your profile already has a key.

```sh
celeste -config openai config --set-model gpt-6-astra
celeste -config openai config --limits
celeste -config openai chat
```

Use `/limits` to check the active model. A live catalog can return only a
model ID. On `https://api.openai.com/v1`, Celeste 2.1.1 fills in missing
Astra fields as follows.

| Field | Default when omitted |
| --- | --- |
| Context window | 1,050,000 tokens |
| Maximum output | 128,000 tokens |
| Tools, reasoning and single-image input | Supported |
| Multiple images | Unknown |

Explicit catalog values, including `false`, take precedence over these
defaults. Other endpoints can differ even when they use the same model ID.
An explicit profile window takes priority. To remove an old override, run
`celeste -config openai config --set-context-limit 0`. Chat reserves room
for your prompt, tool definitions and images when setting the output budget.

Try `/effort xhigh` in chat. Astra accepts `low`, `medium`, `high`, `xhigh` and
`max`. On Astra, `/effort off` leaves the choice to OpenAI. A request can
still use reasoning tokens. Switching to a model that lacks `xhigh` clears
that override. [Test chat and a screenshot](TEST-BUILDS.md#check-astra-in-chat).

[OpenAI's standard Astra rates](https://developers.openai.com/api/docs/models/gpt-6-astra)
increase above 272,000 input tokens, including cache hits. Celeste estimates
the full request at twice the input and cache rates and 1.5 times the
output rate once you cross that threshold. Use `/costs` for a session estimate.

## Local models (mlx-vlm, Ollama, LM Studio, llama.cpp)

Any OpenAI-compatible server on this machine or the local network detects as
the **local** provider and is treated as tool-capable, on any port: a host of
`localhost` or a `.localhost` name, a loopback, private, link-local or
unspecified address (`127.0.0.1`, `[::1]`, `192.168.x.x`, `10.x.x.x`,
`172.16-31.x.x`, `0.0.0.0`), a single-label name (`gpu-box`) or a `.local`,
`.lan`, `.internal` or `.home.arpa` name. The host
decides, not the rest of the URL: `https://proxy.example.com/localhost/v1` is
not local. The same rule picks the local timeouts, asks the server for its
window and applies the 8192 fallback below.

### Connect a local server

Start your server first. Replace the example address and `"local-qwen"`
with its OpenAI-compatible base URL and the exact model ID it serves.

```sh
celeste -config local config --set-url http://127.0.0.1:8080/v1
celeste -config local config --set-model "local-qwen"
celeste -config local config --show
```

The first command creates the `local` profile. Set the model explicitly.
Celeste skips model discovery for local servers because some list only
embeddings. A mismatched model ID can cause a 404. For mlx-vlm, use the
full path to the weights if the server expects a path.

**Only if your server requires a key**, run
`celeste -config local config --set-key-stdin` and enter it at the prompt.
Skip this command for a server without authentication.

```sh
celeste -config local chat
```

Keep `-config local` before the subcommand for later calls, including
`celeste -config local agent`. Without it, Celeste selects the default profile.

A gateway on a LAN or an internal hostname also counts as local, even
when it forwards requests to a hosted model. If it needs authentication,
use the key prompt above. If the gateway does not report its context
window, set the model's actual limit. For a 128,000-token model, run
`celeste -config local config --set-context-limit 128000`.

**Reasoning models.** A model that reasons before it answers (qwen3,
deepseek-r1) shows a thinking count in the status bar while it reasons. A
`<think>…</think>` block at the start of the reply, as servers without a
reasoning parser send it, is kept out of the reply and the history.

### Set the context window

A local server's model name is an arbitrary string, so the model table cannot
tell its context window. With no `context_limit`, celeste asks the server and
uses the window it reports:

| Server | Where the window comes from |
|---|---|
| Ollama | the loaded model's `context_length` in `/api/ps`, else `num_ctx` in the model's parameters (`/api/show`) |
| llama.cpp | `n_ctx` in `/props` |
| LM Studio | the loaded model's `loaded_context_length` in `/api/v0/models/<model>` |

A model's trained maximum is never used: the server runs it with what it was
started with, often far less. The endpoint's API key, if it has one, is sent
as a Bearer token, so a llama.cpp or LM Studio server started with a key
answers too (the probe only ever goes to a host on this machine or the local
network). The answer is asked again in the background after a minute, so a
model that loads with its first request is picked up on a later one, and the
chat never waits on the server while you type. Once a server has reported a
window, it is kept until the server reports a different one: an Ollama model
unloaded after its idle `keep_alive` reports nothing, and the window does not
drop back to the fallback. When the server has never reported a window
(Ollama with the model not loaded and no `num_ctx`, mlx-vlm, other servers),
the fallback is a conservative 8192 tokens. Left alone that
truncates a model with a 128k window long before it needs to be, so set it to
whatever you started the server with:

```bash
celeste -config local config --set-context-limit 32768
celeste -config local config            # Context Limit: 32768 tokens (configured)
```

`config` reports where the number came from: `configured`,
`reported by the server`, `model default`, or
`fallback, model unknown, set --set-context-limit`.
That last one means celeste is guessing, so set it. The guess is 8192 on a local
endpoint and 128k for a hosted model missing from the table.

On a small window the persona steps down (see `MIGRATING-2.0.md`) and the tool
definitions are fitted too. When the system prompt and every tool schema would
leave less than a quarter of the window for history, celeste sends a
core set of tools (`read_file`, `write_file`, `patch_file`, `list_files`, `search`, `bash`,
`todo`, plan mode's `submit_plan` and `find_tools`) with short descriptions, then
the other tools while they fit, MCP tools last, and says so once, naming
`context_limit`. `find_tools` activates any tool that was left out. The tools it
activated are sent next, newest first: the most recent always, older ones while
they fit, so repeated searches cannot push the request past the window (the
notice says when older activations were dropped; `find_tools` activates them
again). At 8,192 tokens the chat's first
request goes from ~13.9k tokens to under 5.2k; at 32K and above every tool is
sent as before.

`--set-context-limit 0` clears the setting and returns to the model default.

### Which commands can use tools

| | tools |
|---|---|
| `celeste chat` (TUI) | 49 built-in, plus `spawn_agent` and `post_message` |
| `celeste agent` | 25 built-in (dev, git, web, code graph, memory, todo) |
| `celeste message`, and the `celeste "..."` shorthand | none |

Tools from MCP servers and custom skills come on top of the built-in counts.

`celeste message` sends no tools for **any** provider, local or hosted. It is a
one-shot chat command with no tool-execution loop. For non-interactive tool use,
`celeste agent` is that loop:

```bash
celeste -config local agent -auto-approve --goal "read README.md and summarise it"
```

Expect local inference to be slow enough that a turn feels stalled. A 27B model
at ~6 tok/s takes roughly half a minute per turn.

### Timeouts

The profile's `timeout` is a **stall timeout**: a request fails only when
nothing arrives from the server for that many seconds. A reply that keeps
streaming, including reasoning the model sends but celeste does not show
(qwen3's thinking on Ollama), can take as long as it needs. No single request
runs longer than 30 minutes, or three times the timeout if that is longer.

A local server sends nothing while it reads the prompt, and the first turn of
a chat is long: on a 14B model at a 32K window, ~16K prompt tokens plus
thinking took more than 300 s before the first byte. So a local endpoint
(`localhost` or a `.localhost` name, a loopback, private, link-local or
unspecified address such as `127.0.0.1` or `0.0.0.0`, a single-label name, or a
`.local`/`.lan`/`.internal`/`.home.arpa` host: the same rule as the **local**
provider) whose timeout is unset or still the 60 s default gets
**600 s**. `config` shows the value in use:

```bash
celeste -config local config                       # Request Timeout: 600s without data (local default), 1800s for the first byte
celeste -config local config --set-timeout 1200    # a slower machine or a bigger model
celeste -config local config --set-timeout 0       # back to the default
```

The first byte of a reply gets a separate, longer budget on a local server:
**30 minutes**, or the `timeout` when that is longer, and never more than the
request cap; time spent waiting for the first byte counts toward the request
cap. Reading a long prompt can take that long on a loaded machine: a
32K-window qwen3:14b on Ollama took ~563 s to its first byte, and the first
request after leaving plan mode, which re-reads the whole prompt, 11.5
minutes. Response headers alone do not end that wait. Once the reply starts,
the `timeout` applies again between chunks, so a server that goes silent
mid-reply still fails after it. A request that gets nothing at all fails with
"while waiting for the first byte".

Hosted providers keep 60 s by default, for the first byte as for the rest of
the reply, so a dead connection still fails after a minute of silence.

`celeste agent` uses the same timeout. `-request-timeout <seconds>` bounds each
whole model turn (without it, the 30-minute cap does); a request that goes
silent for the profile's `timeout` mid-reply, or (on a local server) gets no
first byte within its first-byte budget, still fails first.

If a turn fails before any reply, its message stays in the chat. Send the same
text again to retry it: the request carries it once, not twice.

## Google (Gemini AI Studio + Vertex)

Google behaves differently from the other providers here in three ways. Each one
cost a debugging session.

### Configuring it

There is no `--init gemini` template, so build the profile by hand. Get a key
from https://aistudio.google.com/apikey (free tier is enough):

```bash
celeste -config gemini config --set-url https://generativelanguage.googleapis.com/v1beta
celeste -config gemini config --set-key-stdin
celeste -config gemini config --set-model gemini-flash-latest
celeste -config gemini chat
```

Vertex is a different service: it authenticates with ADC or a service account
rather than a key, and needs a GCP project with billing.

```bash
gcloud auth application-default login
celeste -config vertex config --set-url https://aiplatform.googleapis.com/v1/projects/PROJECT_ID/locations/LOCATION
```

`celeste providers info gemini` prints the base URL and default model for any
provider if you need to check what is shipped.

**Use the `-latest` alias, not a pinned version.** The default is
`gemini-flash-latest`, which Google maintains. Google retired the whole Gemini
2.x line: `gemini-2.0-flash`, `gemini-2.0-flash-001`, `gemini-2.5-flash` and
`gemini-2.5-flash-lite` all answer *"This model is no longer available."* Pin a
version and you inherit Google's retirement schedule.

That note covers AI Studio. Vertex still ships `gemini-2.0-flash` as its default,
unverified: Vertex runs its own model lifecycle, and checking it needs a billed
GCP project. `celeste providers` marks it `(unverified)`. If Vertex answers
`NOT_FOUND`, set `--set-model` to a current Gemini model.

**The model listing is wrong.** `/v1/models` still returns `gemini-2.0-flash`
with `generateContent` in its `supportedGenerationMethods`. Call that model and
it fails. Resolving your default from the live listing buys you no more safety
than hardcoding it, so check that before you build on `ListModels`.

**AI Studio needs `v1beta`.** Google stopped serving current models on `v1`:

| API version | Model | Result |
|---|---|---|
| `v1` | `gemini-3.6-flash` | HTTP 404 |
| `v1beta` | `gemini-3.6-flash` | HTTP 200 |
| `v1beta` | `gemini-flash-latest` | HTTP 200 |

Celeste reads the version off the base URL: `v1beta` for AI Studio, `v1` for
Vertex. Vertex is a separate service and keeps its own convention.

### Agent mode and `thought_signature`

Gemini 3.x attaches an opaque `thoughtSignature` to the part carrying a function
call. Echo it back verbatim on the next turn or the request fails:

```
Error 400: Function call is missing a thought_signature
```

Celeste stores the signature on the message, so it survives checkpointing and
history replay. This landed in **v1.15.0**. On earlier versions your chat
sessions work and your agent runs die on the second turn, the moment the model
calls a tool.
