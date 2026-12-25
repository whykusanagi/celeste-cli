# Celeste CLI 2.1

Before upgrading a 2.0 profile, read [the migration guide](MIGRATING-2.1.md).
Ordinary builds can move credentials into the OS store the first time they
load configuration, including when you run `celeste config --show`.
Back up your configuration first. The 2.0 CLI cannot read OS keychain
references. Restoring the backup is part of a downgrade.

If a profile switch fails, chat keeps the previous provider and holds the
routed message. [Check the queue and recover the draft](MIGRATING-2.1.md#recover-from-a-failed-profile-switch).

## GPT-6 Astra in 2.1.1

Version 2.1.0 could show a reasoning level in chat while omitting it from
the Astra request. Version 2.1.1 sends the selected level, including
`xhigh` and `max`, and preserves encrypted reasoning across tool calls.
Use `/effort off` to return to the provider default.

On the OpenAI endpoint, `/limits` fills gaps in Astra's catalog entry
with model defaults. You can attach a screenshot when image input is
available. Use `/costs` to see the session estimate, including cache
reads and the higher rate for long prompts.

[Check an existing profile](MIGRATING-2.1.md#from-210) or
[set up Astra](LLM_PROVIDERS.md#gpt-6-astra).

## Start in the right workspace

For a new installation, [configure your provider](../README.md#first-run)
before starting chat. With a named profile use `celeste -config NAME chat`.
Run the following from the repository you want Celeste to work on.

```sh
celeste shell --json
celeste tui selfcheck --json
celeste chat
```

The first command reports the interpreter and sandbox. The second exercises
the TUI offline. In chat, use `/shell` to inspect or change the session shell.
Windows checks PowerShell 7, Windows PowerShell 5.1 and Bash in the background.
Git Bash is optional. macOS and Linux try a supported login shell, then prefer
zsh and Bash respectively. Use `/shell refresh` after installing a shell.
`celeste --shell none chat` disables shell-backed tools and checks.

Small projects still index automatically. Celeste skips automatic indexing at
filesystem roots and recognized homes and their ancestors. An unusable home disables the session graph.
Other directories undergo a bounded scan, even for root or an unknown account. If indexing is deferred,
continue chatting, press **Esc** to dismiss the offer or **Ctrl+G** to proceed.
**Enter** sends your message. Run `/index update` later to refresh deliberately.
See [scan limits and recovery](CODEGRAPH.md).

## Review a change in chat

The TUI uses Corrupted Theme 0.4.0 with the existing Lip Gloss styling and
reply animations. Open `/menu` and press **/** to filter commands.

| Task | How to do it |
| --- | --- |
| Paste a long request | Press **F6** before pasting, **Ctrl+R** to review and **Enter** once to submit. **Esc** cancels capture. |
| Include a screenshot | Use `/attach --clipboard` or `/attach "screenshots/error.png"`. **Ctrl+V** prefers text when both formats exist. A single absolute PNG or JPEG path can be staged with **Enter**. |
| Recover a held draft | Check `/limits`. **F7** previews the staged copies. From the composer **Esc** or **F8** cancels loading or removes one image and keeps your text. Repeat to send text alone. |
| Compare a prior session | `/split <session-id>` pins a read-only reference at 110 columns or wider. Only the active chat goes to the model. Close with `/split off`. |
| Inspect references | Use `/links` to review destinations from the last reply and `/links copy 2` to copy the second one. |
| Inspect a saved run | Use `/run <review-id>`, then **F2** for checks and **m** for task memory. **F3** shows tracked changes and **F4** traces callers in the current workspace. **Tab** changes focus at 120×28 or larger. |
| Steer a running turn | Use **Enter** to steer, **Tab** for a follow-up and **F9** to inspect the queue. **Esc** interrupts with an empty composer. |
| Give a longer task room | `/budget 40` affects the next request. `/budget session 60` survives resume. `/budget reset` restores startup settings. After a limit stop, `/continue 40` starts another bounded turn. |

The default chat budget is 25 model turns. Overrides accept 1–200. Cost,
permission and stall checks still apply. When asked for approval, review the
action, workspace, arguments and file fingerprints before saving a rule.

## Check what the model can do

`/limits` shows context size, output ceiling and capabilities for the active
model. Use `/limits refresh` to query the provider again. For automation,
substitute a model ID from your own profile in this example.

```sh
celeste -config venice config --limits deepseek-v4-1-flash
```

Check the source of each value. Some catalogs return only identifiers.
An unknown response limit leaves the provider in control. Unconfirmed image
support can hold a draft. See [model discovery](LLM_PROVIDERS.md) and the
[provider matrix](PROVIDER_AUDIT_MATRIX.md).

## Follow code and verify edits

Use `/index` to check the indexed path and source changes. Open `/graph` to
explore symbols, callers and source. Search now uses smoothed BM25 weighting.
Impact follows symbol IDs across multiple hops. A stale graph or missing edge
can hide a caller. Run tests for the changed behavior even when the graph is quiet.

- [Optional diagnostics](DIAGNOSTICS.md) add bounded Go and TypeScript feedback
  to successful writes. A timeout leaves the edit intact.
- [Commands and skills](COMMANDS.md) separate executable JSON commands from
  on-demand `SKILL.md` instructions. [Project memory](MEMORY.md) follows the
  Git worktree and supports `recall_memory`.
- [Persona profiles](PERSONALITY.md) adapt to the available window.
  [Local lore retrieval](LORE.md) and native chat compaction are opt-in.
- If a provider says the conversation is too long, chat tries to free
  space and retries once if it succeeds. Older messages stay in scrollback.
  If the current message alone exceeds the limit, shorten it before retrying.
- [Managed runs](MANAGED-RUNS.md) let another agent request a JSONL review,
  inspect evidence and resume a budget stop. Checked edits require a macOS
  sandbox and one existing target file. Inspect an interrupted write before retrying.
- [ACP editor sessions](ACP.md) start MCP servers on demand. In chat, use
  `/mcp` to manage startup choices.

See the [changelog](../CHANGELOG.md), [test guide](TEST-BUILDS.md) and
[remaining validation](ROADMAP.md) for release scope.
