# Local test builds for 2.1

Run `scripts/test-build.sh 01-topic` from the checkout on macOS or Linux.
Choose a fresh, short task name each time. It snapshots the current Go source
including new files, generates a source manifest and builds the entire CLI with
CGO and tree-sitter. Find the binaries, build stamp, checksums and smoke log
under `dist/smoke-2.1/01-topic/`. A completed directory has `SHA256SUMS`.
Verify retained binaries with `shasum -a 256 -c SHA256SUMS` from that directory.

After verification, a Python 3 helper keeps the three most recently completed
local builds by checksum file timestamp. It also protects the current and
previous Windows builds listed in `CURRENT-WINDOWS.json`. Older executables
and ZIPs are removed only when they match the recorded checksums. Build
directories, logs, manifests and test evidence remain available. Cleanup
is confined to the local `dist/smoke-2.1/` directory.

**Keep this build private.** The script uses the same local persona key as
`make build` when present. A [build key reference](MIGRATING-2.1.md#optional-build-key-migration)
needs access to the originating OS store. A missing entry stops the build.
Set `PERSONA_KEY_FILE=/dev/null/missing` to test
the public persona. These binaries are unsigned. Running tests leaves your
installed CLI and normal home directory alone. Starting chat yourself uses
your usual account and settings.

For a Windows x64 build, supply a CGO cross-compiler. The local builds used
Zig 0.14.1. With Zig on PATH, run

```sh
WINDOWS_CC="zig cc -target x86_64-windows-gnu" \
WINDOWS_CXX="zig c++ -target x86_64-windows-gnu" \
scripts/test-build.sh 02-windows
```

Copy `celeste.exe`, `SHA256SUMS` and `smoke-windows.ps1` together. Run
`.\smoke-windows.ps1` in PowerShell. It uses a disposable home, verifies the
binary hash, exercises tree-sitter, runs commands from a Unicode path, and
checks PowerShell with Git omitted from PATH. PowerShell 7 and Bash are
checked when available. The script restores the process environment on exit.
Use `-Json` for one structured report and `-ExpectedSHA256` to pin the exact
executable. Add `-RequirePersona` when testing an official persona build.
Gate automation on an exit code of zero and a matching report with `passed`
set to true. See the [Windows test guide](WINDOWS-2.1-TEST.md).
The native build also runs `celeste tui selfcheck --json` and records `tui.json`.

For manual review, open `.\celeste.exe chat` on Windows or `./celeste chat` on
macOS. Check `/shell`, a long CRLF paste, F6 review, and Esc cancellation. Check
that Enter sends one prompt. Try `/attach "screen.png"`, `/attach --clipboard`, F8 removal, and
`/split <session-id>` at 109 and 110 columns. Use non-sensitive fixtures.
The automated smoke does not call a model or write an editor configuration.

### Inspect live model limits

For a fresh profile see the [Windows Venice walkthrough](WINDOWS-2.1-TEST.md). In chat, use `/limits` for the active endpoint and `/limits refresh` to query it again. `/list-models` shows choices. Select a model with `/model <id>`. Refresh failure leaves the selected model in place.

For a script, use `celeste -config venice config --limits deepseek-v4-1-flash`. Omit the final ID to inspect the saved model. JSON includes `context_tokens`, `context_source`, `reported_context_tokens`, `max_output_tokens` and nullable capability flags. A failed hosted refresh or an unlisted model exits nonzero. Inspect `catalog` before relying on the result. The command sends no chat message. `config --show` can use the fresh cached window offline.

Hosted catalog preparation refreshes the first time an endpoint is prepared in the process. It shares concurrent requests and keeps a 24-hour cache scoped to provider, base URL and credential. Rendering and sending read memory. Missing fields can produce a configured limit, a local probe, a model default, or an explicit unknown. A model listing that supplies only IDs cannot establish an output ceiling. On compatible chat routes the requested response fits the reported maximum and estimated remaining window. An endpoint may impose smaller limits. Configured context overrides affect the tracker.

Venice reports model-specific capabilities. OpenRouter also provides routing constraints. Anthropic and Gemini expose input and output limits. xAI exposes model context and a separate language-model listing. OpenAI and Sakana support varies by returned fields. Vertex, DigitalOcean and ElevenLabs have no new hosted catalog integration here. Local model window probes include vLLM.

### Check Astra in chat

Use the binary under test in a disposable workspace. Start with a configured
[OpenAI profile](LLM_PROVIDERS.md#gpt-6-astra) and a non-sensitive screenshot
named `sample.png` containing a distinctive label. The catalog lookup sends
no chat message. The three prompts below use paid API calls.

```sh
./celeste version
./celeste -config openai config --limits
./celeste -config openai chat
```

1. Confirm the model and field sources with `/limits`. Set `/effort max`.
   Paste the following block into an empty composer. Press **Enter** once.

   ```text
   Add these two integers. Reply with digits only.
   1357
   2468
   ```

2. Expect `3825` in one turn. Switch to `/effort xhigh` and ask
   “Subtract 3000 from the previous result. Reply with digits only.”
   Expect `825` without resending the first message.
3. Run `/attach sample.png`. Press **Esc** to remove the image, then attach it
   again. Ask for the visible label without naming it in the prompt.
   Confirm the answer matches the screenshot and the composer returns to ready.

Use `/costs` to inspect the request count and estimate. With no retries or
tool calls, expect three requests. If rapid input enters paste capture,
**Ctrl+R** opens review and **Esc** cancels capture. Use **F6** before
pasting in terminals that lack bracketed paste.

### Stage a screenshot

Copy a non-sensitive screenshot. In chat, submit `/attach --clipboard`.
Review the staged dimensions and model before you send. F8 cancels a pending
read or removes the last image. Type the question and press Enter to send.
Ctrl+V prefers clipboard text and tries an image when text is empty.
Esc in the composer cancels the load or removes one image, preserving the text.
If the current model has no confirmed image support, the draft stays local.

Use `/attach` to browse workspace files, F7 to inspect a thumbnail, `/preview N` to select an image or `/detach N` to remove it. F9 lets you inspect and remove a waiting follow-up. `/shell` changes the shell for this session only. The active shell and staged actions determine whether switching is available.

Windows uses the built-in Windows PowerShell in STA mode. macOS uses AppKit.
On Linux the command needs `/usr/bin/wl-paste` on Wayland or `/usr/bin/xclip`
on X11 and a PNG clipboard target. File attachments remain available without
these helpers. Images share the file attachment limits of 12 megapixels,
12 MiB input per image, four images and 8 MiB total after resizing.

## Exercise the harness

Follow [managed reviews and checked edits](MANAGED-RUNS.md) using the full path
to the test binary in place of `celeste`. Capture the run ID from the stream,
read status and compare the result with the saved checks in F2.

## Optional previews

- Set `"native_compaction": true` in your chat profile to try [Anthropic
  on-demand compaction](https://platform.claude.com/docs/en/build-with-claude/compaction-on-demand).
  A supported model can sign the summary. The same endpoint and model replay
  its block after resume. Unsupported endpoints, focused summaries and custom
  pre-compact instructions use the client summary path. A malformed signed
  response or an ambiguous failure preserves history. After a restart, try
  `/compact`, continue the conversation and use `/handoff`. Check that the
  first real assistant reply survives and outdated todo state stays out.
- The same profile setting enables [OpenAI standalone compaction](https://developers.openai.com/api/docs/guides/compaction)
  for a Responses chat. Run `/compact` on a long conversation, then resume it
  with the same profile, endpoint and model. The request can incur provider
  charges. Celeste keeps the newest turns locally and saves the complete
  returned window for the older conversation. Retained messages may still
  contain plaintext. Treat session files as private. Switching profiles,
  models or endpoints, turning off the setting or encountering a rejected
  replay uses a partial local transcript excerpt. Review the original
  scrollback before relying on details the excerpt may omit.
- Use [diagnostics](DIAGNOSTICS.md) only with a trusted language server.
- [Keychain migration and SSE credentials](MIGRATING-2.1.md) can be tested
  with a disposable OS account. For automatic migration, opt the test process
  in with `CELESTE_TEST_KEYCHAIN=1`. Ordinary builds enable this by default.
  A profile already set to auto remains active in test builds.
  Back up the isolated account's configuration before starting.

## Compaction and session checks

Run the same nine recovery tests as the [Windows release check](WINDOWS-2.1-TEST.md#windows-release-check) with `bash scripts/ci-recovery.sh`. For focused checks without a hosted account, use these commands.

```sh
go test ./cmd/celeste/agent -run '^TestAgentCacheSurvivesCompaction$' -count=1 -v
go test ./cmd/celeste ./cmd/celeste/llm -run 'TestChatTextOverflow|TestAnthropicCompactionAcrossChatResume|TestAnthropicSavedCompactionFallback|TestNativeCompactionSignedReplay' -count=1
go test ./cmd/celeste/config ./cmd/celeste/tui ./cmd/celeste/loop ./cmd/celeste/compact -run 'TestMergeSessions|TestSessionCodec|TestLoopOverflow|TestPruneSpillsAndRecalls|TestPlanSupersession' -count=1
```

The simulated cache awards reads only when the marked tools and static
system prefix match. Pruning and summary each process twelve 40,000-byte
file results within a 64,000-token window. The signed replay test restarts
the chat from disk and checks that a threshold crossing produces one
summary. Turning off native compaction resumes from the text summary.
A rejected signature can retry once without signed blocks.

The text overflow regression starts with a saved chat below the configured
threshold. The server rejects the first request. The test checks the summary
request, the single retry and the saved messages for both a successful retry
and a second rejection.

The private macOS build `2.1.0-test.81-recovery` also passed terminal checks
against a loopback provider. Twelve file reads triggered pruning mid-turn.
A separate run restored a superseded result through `recall_tool_result`.
The tests covered owner-only spill files, an interrupted exchange with a
reused call ID, merging, a restart, focused `/compact`, an edited `/handoff`
and retention of the original session. These checks use simulated replies.
A separate local Qwen3 14B run exercised summary, restart and handoff.

## Issue coverage in this preview

These results include build 79 and subsequent local regression checks. See the [roadmap](ROADMAP.md)
for the remaining acceptance work and the [Windows report summary](WINDOWS-2.1-TEST.md#build-79-results).

| Issues | Local behavior | Remaining acceptance |
| --- | --- | --- |
| #435, #445 | Failed model changes preserve the current selection. Graph search uses smoothed IDF and impact follows symbol IDs. | Review on the integration branch. The graph and spill portion of #435 previously landed in #446. |
| #448, #307, #308 | Next-turn and session caps, guarded continuation, shared token policy and extracted TUI handlers | PTY tests exercised limits above 25 turns, cancellation and restart with a scripted provider. Verify long tasks with a live provider. |
| #306, #303, #302 | [Worktree memory](MEMORY.md), [legacy commands](COMMANDS.md), on-demand skill bodies | Synthetic legacy profile and worktree cases passed. Check representative user profiles before release. |
| #311 | Editor sessions discover servers and use `open_mcp` on demand. | Two protocol sessions with 4,096 tools per server passed. Check graphical editors and native Windows cleanup. |
| #437 | [First-use migration, rotation and opt-in SSE storage](MIGRATING-2.1.md). macOS login Keychain, Linux with and without GNOME Keyring, and a macOS 2.0.0 profile backup and restore exercised. TypeSafe keys migrate with the profile. The maintainer build key has a separate opt-in import. | [Native Windows credential check](WINDOWS-2.1-TEST.md#windows-release-check), signed installer rollback and client-specific SSE cutover |
| #304, #305 | [Diagnostics](DIAGNOSTICS.md) and [edit evaluation](EDIT-EVALUATION.md) | Real gopls and TypeScript servers exercised. Keep the existing edit format. |
| #198, #199, #174 | Local compaction, restart, tool history, handoff and optional Anthropic and OpenAI Responses chat replay | The fake cache gate passed. Hosted provider behavior and independent server-side context editing remain outside these tests. |
| #173 | [Opt-in chat lore](LORE.md) and retrieval metrics | Synthetic budget checks and [private retrieval regression cases](LORE.md#private-corpus-check) passed. |
