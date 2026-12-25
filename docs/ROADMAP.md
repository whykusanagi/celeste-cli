# Celeste CLI Roadmap

## Celeste CLI 2.1

See [what changed](WHATS-NEW-2.1.md), [upgrade instructions](MIGRATING-2.1.md)
and [test coverage](TEST-BUILDS.md). The 2.1.1 patch fixes
[GPT-6 Astra reasoning and model defaults](WHATS-NEW-2.1.md#gpt-6-astra-in-211).
The tables below track the 2.1 feature work separately from GitHub issue status.

### Implemented in 2.1.0

| Issues | How to verify |
| --- | --- |
| [#302](https://github.com/whykusanagi/celeste-cli/issues/302), [#303](https://github.com/whykusanagi/celeste-cli/issues/303) | [Discover Agent Skills, load a body on demand and check JSON command precedence](COMMANDS.md). |
| [#304](https://github.com/whykusanagi/celeste-cli/issues/304) | [Enable Go or TypeScript diagnostics](DIAGNOSTICS.md). A slow server leaves a successful edit intact. |
| [#305](https://github.com/whykusanagi/celeste-cli/issues/305) | [Review the three-model edit trial](EDIT-EVALUATION.md). Keep `patch_file`. Both formats passed all six examples on each model. |
| [#306](https://github.com/whykusanagi/celeste-cli/issues/306) | [Import old notes](MEMORY.md) and recall them from another directory in the same worktree. |
| [#307](https://github.com/whykusanagi/celeste-cli/issues/307), [#308](https://github.com/whykusanagi/celeste-cli/issues/308) | Run the shared token-policy and Bubble Tea handler tests. Check the [runtime architecture](ARCHITECTURE.md#21-runtime). |
| [#311](https://github.com/whykusanagi/celeste-cli/issues/311) | [Open an editor session](ACP.md) and connect an MCP server on demand. Permissions remain scoped to the session. |
| [#435](https://github.com/whykusanagi/celeste-cli/issues/435) | Check graph exclusion rules, spill cleanup, reserved session names and preservation of a resumed session on failed model changes. |
| [#445](https://github.com/whykusanagi/celeste-cli/issues/445) | Check smoothed BM25 ranking and [impact traversal](CODEGRAPH.md) through a three-hop caller chain. |
| [#448](https://github.com/whykusanagi/celeste-cli/issues/448) | [Set a one-request budget](WHATS-NEW-2.1.md#review-a-change-in-chat), exceed 25 turns and continue after a limit stop. |
| [#173](https://github.com/whykusanagi/celeste-cli/issues/173) | Rebuild the sealed profiles with `make persona-check` and run the [private retrieval check](LORE.md#private-corpus-check). The pinned 59-document corpus passed 27 evidence and 20 no-answer cases. |

### Remaining acceptance work

| Issues | Evidence still needed |
| --- | --- |
| [#174](https://github.com/whykusanagi/celeste-cli/issues/174) | The [cache regression](TEST-BUILDS.md#compaction-and-session-checks) exercises pruning and summaries across a 64k window. Both runs finish with simulated cache reads after compaction. Verify hosted cache reads after compaction before closing the epic. |
| [#198](https://github.com/whykusanagi/celeste-cli/issues/198) | [Terminal checks](TEST-BUILDS.md#compaction-and-session-checks) passed for automatic pruning, recall, overflow, merge, resume and handoff. Hosted cache reads remain unverified. |
| [#199](https://github.com/whykusanagi/celeste-cli/issues/199) | The Anthropic simulation covers signed replay across a disk restart, fallback and single compaction. Real hosted beta behavior remains unverified. |
| [#437](https://github.com/whykusanagi/celeste-cli/issues/437) | Confirm the [Windows release check](WINDOWS-2.1-TEST.md#windows-release-check) passed for the candidate. Keep installer rollback and SSE client cutover separate from the profile test. |

## 2.0 (shipped)

The following features shipped in 2.0.

- **One loop.** The chat, `celeste agent`, MCP chat and subagents run on the same
  tool loop, with the same caps, permissions, hooks, MCP servers and memories in
  every mode; concurrency-safe tools run in parallel.
- **Hooks v2 and trust.** JSON over stdin/stdout with `additionalContext`;
  `PreToolUse`, `PostToolUse`, `SessionStart`, `UserPromptSubmit`, `PreCompact`,
  `PostCompact`, `Stop` and `SubagentStop`; a repository's hooks run only after
  `celeste hooks trust`. See [HOOKS.md](HOOKS.md).
- **Provider blocks.** Where a backend returns its own reply format (Anthropic
  thinking blocks, OpenAI Responses reasoning items), it is kept byte for byte in
  history, session files and agent checkpoints.
- **Checkpoints, `/undo`, `/rewind`, `revert`.** File checkpoints on disk per
  session; `/undo`, `/diff`, `/rewind [n]`, `/fork` and `celeste revert`.
- **Compaction.** A ladder that scales with the context window: prune old tool
  results (never one the model has not seen), optional Jev pruning, then a
  summary that carries an authoritative state block (todos, changed files, the
  voice rule) ([#174](https://github.com/whykusanagi/celeste-cli/issues/174),
  [#234](https://github.com/whykusanagi/celeste-cli/issues/234),
  [#200](https://github.com/whykusanagi/celeste-cli/issues/200)). The OpenAI
  backend probes for server compaction. See the [2.1 replay checks](TEST-BUILDS.md#optional-previews).
- **Thinking replay.** Anthropic thinking blocks and OpenAI reasoning items are
  sent back on later turns, also after `celeste resume`
  ([#192](https://github.com/whykusanagi/celeste-cli/issues/192)).
- **Steering and stream rules.** Regex rules on the streaming reply and on tool
  arguments, a watchdog ballot, a completion gate, and opt-in Jev pruning,
  gating and routing ([#175](https://github.com/whykusanagi/celeste-cli/issues/175)).
  See [STEERING.md](STEERING.md).
- **Persona profiles.** The persona ships encrypted in official builds, at four
  levels (full, spine, lite, off); the persona steps down to fit the context
  window, and on a small window so do the tool definitions: a core set with
  short descriptions ([#310](https://github.com/whykusanagi/celeste-cli/issues/310)); explore and review
  subagents run with it off; the blind persona back-test passed;
  `celeste persona verify` ([#173](https://github.com/whykusanagi/celeste-cli/issues/173)).
  On Anthropic the persona is its own cached system block, so `/user` and
  the rest of the dynamic prompt re-write only what follows it
  ([#309](https://github.com/whykusanagi/celeste-cli/issues/309)).
- **Responses API.** The `openai` provider uses OpenAI's Responses API, with a
  Chat Completions fallback for endpoints that lack it.
- **AGENTS.md and context files.** `AGENTS.md` and `CLAUDE.md` are read up to the
  git root in every mode, under the grimoire; celeste no longer writes
  `.grimoire` into a project; `/init` and `celeste init --agents` write them on
  request.
- **Edits.** `patch_file` takes several edits per call, all or nothing; a
  whitespace-tolerant fallback returns a diff; writes are atomic; an existing file
  must be read before it is edited.
- **Shell and sandbox.** One shell runner with process-tree kill and an output
  cap for `bash`, custom tools and `--verify-cmd`. Sandbox, opt-in for 2.0:
  seatbelt on macOS and bubblewrap on Linux, with `"network": false`. See
  [SANDBOX.md](SANDBOX.md).
- **MCP client hardening.** External tools never replace a registered one;
  `readOnlyHint` is honoured only from servers marked trusted in a home-level
  config.
- **Sessions.** Sessions record their workspace and list this project's first;
  tool calls are persisted.
- **Typed subagents.** `spawn_agent` takes `explore`, `general` or `review`, each
  with its own tool set, model and persona level, and returns a validated
  `{summary, findings, files}` result. See [SUBAGENTS.md](SUBAGENTS.md).
- **Plan mode.** `/plan` restricts the chat to read-only tools until the model
  submits a plan with `submit_plan`; approving it saves the plan, adds a todo per
  step and continues with every tool; `celeste plan` shows it. See
  [PLAN_MODE.md](PLAN_MODE.md).
- **ACP.** `celeste acp` is an Agent Client Protocol agent for Zed and JetBrains:
  prompts, streamed replies, tool calls, the editor's permission prompt and
  cancel; editor threads reopen with `session/load`, and an untrusted
  repository hook file is approved through the editor's permission prompt.
- **Images.** `read_file` fits images to each provider's limits or refuses them
  with the limit named ([#239](https://github.com/whykusanagi/celeste-cli/issues/239)).
- **Surface cleanup.** The classic/claw runtime mode and `skip_persona_prompt`
  are gone; local endpoints need no key; `celeste update` fetches the official
  signed release.

## Next

Checked items include candidate work. Unchecked items remain open.

Each item names where it was deferred from. "The 2.0 design" means the 2.0
release design's out-of-scope list; "the 2.0 plans" means the "Not in" section
of the workstream plan named.

### Compaction

- [x] Add opt-in chat server compaction for Anthropic and OpenAI Responses
      with local replay and fallback tests ([#199](https://github.com/whykusanagi/celeste-cli/issues/199),
      rung 2 of [#174](https://github.com/whykusanagi/celeste-cli/issues/174)).
- [ ] Verify both native compaction paths with live providers, including
      restart, cache accounting and rejected replay.
- [x] Run threshold-based pruning and background summaries in chat.
      [Replay and recovery checks](TEST-BUILDS.md#compaction-and-session-checks) cover local behavior.
- [x] Tool definitions that fit small context windows: a core set with short
      descriptions when the full set would crowd out the history, and a local
      server's reported window instead of the 8,192 guess ([#310](https://github.com/whykusanagi/celeste-cli/issues/310)).

### Context, skills and commands

- [x] Agent Skills discovery with on-demand `load_skill` ([#302](https://github.com/whykusanagi/celeste-cli/issues/302)).
- [x] [Custom command migration](COMMANDS.md) with legacy loading ([#303](https://github.com/whykusanagi/celeste-cli/issues/303)).
- [ ] Repository-local commands (the 2.0 plans: context and skills).

### Edits and diagnostics

- [x] [LSP diagnostics](DIAGNOSTICS.md) after Go and TypeScript edits
      ([#304](https://github.com/whykusanagi/celeste-cli/issues/304)).
- [x] [Evaluate hashline edits](EDIT-EVALUATION.md) and retain `patch_file`
      ([#305](https://github.com/whykusanagi/celeste-cli/issues/305)).

### Sandbox

- [ ] Windows sandbox (the 2.0 plans: sandbox). Windows supports PowerShell and optional Bash.
      Managed edits require a working sandbox and remain disabled on Windows.
- [ ] Sandbox on by default. Turning it on is a breaking change, so it waits for
      a major version.
- [ ] Per-command network allowlists; sandboxing hooks and MCP servers (the 2.0
      plans: sandbox).

### Sessions and memory

- [x] Worktree-scoped memory, legacy import and bounded `recall_memory`
      ([#306](https://github.com/whykusanagi/celeste-cli/issues/306)).

### ACP

- [ ] The editor's `fs/*` and `terminal/*` methods, session modes, and `http`/`sse`
      MCP servers passed by the editor (the 2.0 plans: ACP).
- [x] [Start MCP servers on demand per editor session](ACP.md) ([#311](https://github.com/whykusanagi/celeste-cli/issues/311)).

### Persona

- [x] [Optional chat-only `persona_lore(query)`](LORE.md) with BM25 and local hit metrics
      ([#173](https://github.com/whykusanagi/celeste-cli/issues/173)).

### Providers

- [ ] OpenAI `previous_response_id` server-side state (the 2.0 design).
- [ ] Gemini `ThoughtSignature` folded into provider blocks (the 2.0 design).
- [x] Anthropic cache tokens shown in `/costs` and the logs, and priced at their
      own rates in the session cost ([#312](https://github.com/whykusanagi/celeste-cli/issues/312)).

### Cleanup

- [x] One token estimator and one set of context thresholds
      ([#307](https://github.com/whykusanagi/celeste-cli/issues/307)).
- [x] Extract message and slash command handlers from `tui/app.go` ([#308](https://github.com/whykusanagi/celeste-cli/issues/308)).

### Code graph

- [ ] Offer a rebuild for stale graph data. Workspace status already reports source changes.
- [ ] A pluggable local reranker (llama.cpp bridge or ONNX) behind the existing
      `Reranker` interface, with no cloud dependency.

### Not planned

- A plugin marketplace or a web UI (the 2.0 design).
