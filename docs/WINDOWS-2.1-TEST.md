# Windows x64 test guide

Extract the whole private ZIP in a folder you control. Keep the files together. This unsigned build includes private persona material. Use a disposable Windows account and a scratch project. Do not redistribute it.

## 1. Check the build offline

From the extracted folder in PowerShell, run the automated checks before changing PATH or entering a key.

```powershell
powershell.exe -NoProfile -NonInteractive -File .\smoke-windows.ps1 -Json -RequirePersona
```

Use `-ExpectedSHA256 <digest>` with the EXE hash from the developer's handoff to ensure the exact build. The script also verifies the local `SHA256SUMS`. This handoff is `2.1.0-test.79-index-preflight`. Never substitute an older installation on PATH.

For automation, require exit code 0, one JSON document, `passed: true` and the expected `version` and `sha256`. On failure stop before installing. Retain `failed_check` and `error` with the report. A missing report, malformed JSON or timeout also means the run failed. Allow up to 15 minutes for this suite on a slow PC. Each invocation starts a separate process. Keep endpoint protection enabled. Respect local execution policy. The script does not change it.

The script checks the persona, exercises the TUI model, verifies tree-sitter, indexes a small Go project and checks native shell selection with restricted and normal PATH. It uses a temporary home and a Unicode workspace. It checks progress suppression, readable errors, exact output and native exit codes. Optional PowerShell 7 and Bash may report `unavailable`. Review those results if either is installed. Run once from PowerShell 5.1 and again using `pwsh` instead of `powershell.exe` when available.

For an optional live image check with an authorized Sakana profile, run `.\celeste.exe -config sakana chat` with `fugu` selected. Check that `/limits` shows image support. Copy a synthetic screenshot and run `/attach --clipboard`. Confirm the image is ready, type a question and press Enter once. Expect one response. Use F8 to remove the last attachment without sending.

For the automatic index guard, use a disposable Windows profile with a small
project under its home directory. In that profile, launch chat from home.
Expect an automatic graph notice and no new home graph database. Restart in
the project and verify the project graph with `/index`. Do not run explicit
index commands at a home or drive root. Keep existing caches intact.

For the large project prompt, create 8,193 empty Python files in a fresh
scratch project. Launch chat there. Expect the 8,192-file warning and no
new project database under `$env:USERPROFILE\.celeste\projects`. On a
slow filesystem, a one-second scan warning may appear first. Also try
a fresh directory containing a single 9 MiB Python file. Expect a first
index time warning and no database. Remove the large file before testing
manual approval. Return to the 8,193-file project. Check that typing works normally. Press Esc with an
empty composer to defer and use `/index` to confirm. Run `/index update`
and watch progress. Esc stops the job and the same command resumes it.
Confirm a final count of 8,193. In a second fresh scratch project, check
Ctrl+G at the prompt. Do not submit any provider messages for these checks.

For an optional MCP check with an authorized test server, select two disposable tasks with a shared repo and tag, different statuses and no due dates. Ask Celeste to list them by repo and tag. Inspect the approval details. Expect only those two filters and both tasks. Request the same lookup with one status and expect only its match. Decline unrelated calls. A server without trusted read-only metadata may prompt for approval even for a lookup.

Retest slow shell startup. Keep Malwarebytes and other protection enabled. Run with the default settings first. Record the total smoke time, both automatic selections and the `tui.shell_timeout_draft` result. Include the first diagnostic if a command fails. Use `.\celeste.exe shell --json` to inspect the selection. A timeout returns exit 1 with `state` set to `timeout`, the executable path, a hint, elapsed time and probe limit in milliseconds. It is different from a missing interpreter.

The default Windows probe limit is 20 seconds per interpreter. The environment variable `CELESTE_SHELL_PROBE_TIMEOUT` accepts a duration from `100ms` through `2m`, including `2s` and `30s`. Invalid values generate a warning in `shell` and use the default. The overall discovery budget is twice the limit plus one second. `timeout_source` is `default`, `env` or `default_invalid_env`. `timeout_ms` shows the effective limit. `ready` and `disabled` normally return 0. Both `timeout` and `unavailable` return 1. Only `timeout` identifies an interpreter that ran out of time.

Windows stores one five-minute JSON record per validated interpreter under `%LOCALAPPDATA%\celeste\shell-probes-v1\`. The file name hashes the dialect and absolute path. Each entry contains the version, size, modification time, expiration and executable digest. It has no commands or credentials. `cached` indicates reuse. The script uses a fresh temporary profile and checks `shell.cache` across two processes. For manual tests use an isolated profile. Clear that profile's cache by deleting just the JSON entries in this directory or use `/shell refresh` in chat. Always clear the test cache before a forced slow probe. With a restricted PATH, Git Bash requires a Git bin or cmd directory on PATH or an explicit absolute interpreter path. Auto mode stops on a Windows timeout so a slow interpreter cannot silently change the command language.

Use the default 20-second limit on the first run. If a startup exceeds this limit, keep the original failure report and repeat in a fresh PowerShell session with `$env:CELESTE_SHELL_PROBE_TIMEOUT = '30s'`. Close that session to discard the override. Leave the machine's security settings unchanged.

Look for `powershell.error_stream` in `checks` and, if installed, `pwsh.error_stream`. These require a readable diagnostic and exit 1 for `Write-Error`, a thrown exception, a missing command and a syntax error. XML, blank diagnostics and wrong exit codes fail the run. Keep the report with the exact version and SHA-256. Do not replace a previous report.

For build 75, also check `python_accessors` and `powershell.active_build` in the JSON. The first indexes a getter and a setter with separate read and write edges. The second runs `celeste version` through the shell tool while PATH is restricted and CELESTE points to a stale build. The version and build stamp should match the executable under test. Check `pwsh.active_build` too when PowerShell 7 is installed.

To repeat just the TUI diagnostics, use `.\celeste.exe tui selfcheck --json`. These drive simulated input through the shipped models. During interactive startup, type a draft as soon as the TUI opens. Verify the draft survives detection and check `/shell` after the probe completes. Actual Windows Terminal key delivery, clipboard images and provider behavior still require the interaction checks below.

## 2. Select Venice

An existing test profile named `venice` can go straight to chat. To create a **new** one, run

```powershell
.\celeste.exe config --init venice
.\celeste.exe -config venice config --set-key-stdin
```

The second command prompts without echoing the key. Preview builds can store credentials in a file. Read `MIGRATING-2.1.md` before entering one. For a new disposable Windows account, set `$env:CELESTE_TEST_KEYCHAIN = '1'` before configuration to exercise Credential Manager. This opts the account into migration across profiles. Keep production credentials separate.

Check the live model fields without sending a prompt. For Venice this also works after creating the profile, before entering a key, when public discovery is available.

```powershell
.\celeste.exe -config venice config --limits deepseek-v4-1-flash
.\celeste.exe -config venice config --limits deepseek-v4-pro
```

Look for `"catalog":"live"`. An explicit ID inspects a model without selecting it. A missing field appears as `null`. If the provider fails, check the exit code and catalog status before using any cached data.

Start chat from the project you want to test, using the full path to the extracted executable if necessary. Model discovery contacts the provider. Sending prompts and images can incur charges.

```powershell
.\celeste.exe -config venice chat
```

Enter each command separately in chat.

```text
/limits refresh
/list-models
/model deepseek-v4-1-flash
/limits
```

Use the model IDs in your account's current list. On December 18 the public Venice catalog reported 1,000,000 context tokens and up to 262,144 completion tokens for both `deepseek-v4-1-flash` and `deepseek-v4-pro`. Both reported tools. Only Flash reported image input. Treat these values as a snapshot. The current catalog may differ. An explicit `context_limit` takes precedence in the tracker. A response ceiling is a maximum. A long prompt reduces the space available to generate a reply.

## 3. Exercise the interaction

| Try | Expected behavior |
| --- | --- |
| Open `/persona` at 48 columns by 16 rows | The selected setting, value and keyboard controls stay visible. Resize the terminal and check that focus stays on the same row. |
| Open `/menu`, press `/` and type `graph` | Both `/graph` and `/index` appear. Esc clears the search. |
| Open `/session` with a disposable saved chat | Select the saved chat, press D and cancel with Backspace. Repeat with Esc. Reopen the list and verify the chat remains. |
| Open `/memories` with a disposable memory | Press D, then Esc. Press P, then Esc. The memory remains after reopening. |
| Scroll to the last server in `/mcp` | Its name, startup state and available controls stay visible. Resize the terminal and confirm the same server remains selected. |
| `/shell`, then `r` | See the actual shell, executable and available alternatives. Select PowerShell. If Git Bash is installed, switch to it and back. Shell approvals should reflect the new selection. |
| Paste a long CRLF sample with blank lines | The draft stays together and sends nothing during paste. Use F6 for explicit capture, Ctrl+R or F6 to review, then Enter once. Check for one user turn. Esc cancels capture. |
| Paste a synthetic screenshot or a local PNG path | If the console passes Ctrl+V through, the clipboard image should stage. Try a quoted absolute path with spaces too. A plain path delivered as keystrokes needs Enter once to stage. Expect a filename and dimensions with no user turn. Esc removes it. Record the terminal, shortcut and whether the host intercepted it. |
| `/attach` or `/attach --clipboard` with a synthetic PNG | F7 previews the selected image. Backspace removes the selected copy. Esc returns from preview. With an unsupported model and a typed question, press Enter. The image and question should stay local. Esc in the composer or F8 removes the last image and preserves the text. Confirm no submission until a separate Enter. Check `/limits` again after changing model. |
| Ask Flash to read one disposable project file | Check that a real read tool call and its result appear. A plausible answer alone does not verify a tool call. |
| F9 during a long reply | Inspect queued entries and remove one before dispatch. Esc returns to chat. |
| `/links`, then `/links open 1` | Check the listed destination first. Local text opens read-only. An HTTP link opens your browser. |
| `/split <session-id>` | Compare both sessions at 110 columns. Narrow the terminal and press F5 to see the pin. Esc returns to the same draft. |
| An approval for a disposable file change | Check the workspace, actor, current file fingerprint and arguments. Use PgDn to reach the end. Tab selects a decision, Enter confirms and Esc denies. A resize clears the selection. Try changing the target from a second terminal before allowing. Celeste should stop a stale write. |
| F2 after `/run <review-id>` | Use `m` for task memory. Check the source and attempt of each note. In a session with typed dependencies try `/agents` and `/agents check <task_id>`. Inspection runs no commands. |
| F2 through F4 at 120×28 or larger | Tab switches between the conversation and inspector. Scroll each side, shrink below the threshold, then press Esc. Check that your draft and pin survived. |
| F3 and F4 after editing a tracked file | Compare hunks and affected callers. Press `r` to refresh. Check stale-index warnings before trusting the map. |
| `/index` and `/graph` in the validation project | Check the workspace and 3 files. From a second terminal add a temporary Python file. Run `index status --json` with the same EXE. Expect `stale`, one addition and `needs_update: true`. Run `/index update`, remove the temporary file and update again. Check that the original counts return. |
| `/mcp` with a disposable test server | Disconnect with `d`. Press Space once to disable startup, then again to enable it. Check the panel and the file after each change. Confirm custom fields survive. Press Esc and type in chat. |
| Quit and reopen the Venice profile | Verify the model selection persisted and the default profile stayed unchanged. |

To check the terminal options, start a separate PowerShell session and run

```powershell
$env:CELESTE_REDUCED_MOTION = '1'
$env:CELESTE_ASCII = '1'
$env:NO_COLOR = '1'
.\celeste.exe -config venice chat
```

Look for static progress, simpler interface symbols and an uncolored frame. Unicode filenames and draft content should stay intact. Close this PowerShell session to return to the defaults.

Use `agent --access review` for managed Windows reviews. Checked single-file edits and `--verify-assembly` require the macOS sandbox. Ordinary chat can still use approved Windows tools. Record the build number, terminal, shell, model ID, `/limits`, actual behavior and any error. Redact keys, private filenames, prompts and screenshots before sharing.

## Build 79 results

Two offline runs on Windows 11 with Windows PowerShell 5.1 passed on
December 22, 2026. Both passed all ten TUI checks and four graph startup
cases. Both selected PowerShell with normal and restricted PATH. Bash,
error output, cached discovery and the persona check also passed.

A separate check indexed 8,192 empty Python files automatically. At 8,193
files it deferred before creating the database. An explicit update succeeded.
This test covers the file-count boundary. Real projects can defer earlier
because of file size, directory entries or time.

PowerShell 7, interactive key delivery, live provider calls, Credential
Manager migration and rollback, and the signed installer were outside these runs.

## Windows release check

Build 81 passed the offline Windows checks on Windows 11 Pro with PowerShell 5.1.
The existing account contained a Celeste profile, so the tester skipped the
credential test. The offline script also lacked recovery tests.

Use **Actions → CI → Run workflow** on the candidate branch, or add
`full-ci` to the pull request. The release-please PR also runs the Windows
matrix. Before tagging, run **Actions → Release → Run workflow** on the
commit you intend to release. Check **Build windows-amd64 → Windows credentials,
rollback and recovery**. The signed tag build repeats the check against its
own executable before upload.

On a GitHub-hosted Windows runner, the CLI migrates random test values to
Credential Manager. The tests verify readback, reload, rotation, deletion,
retention after a rejected write and cleanup. A public CLI built from the
pinned 2.0.0 commit reads a separate copy of the original synthetic backup.
This exercises profile rollback. Test installer rollback separately.

The same step runs nine Go regressions covering context overflow, compaction,
cache reuse, tool history, merge, restart and handoff. They use simulated
providers. Run `bash scripts/ci-recovery.sh` locally for this portion.
The hosted check requires no provider account. A missing or skipped check
blocks the build. Keep the workflow run URL and the candidate SHA-256.

## Credential Manager test

Run this separate opt-in check only from a **fresh disposable Windows
account**. A temporary HOME alone shares the normal user's credential store.
Use a private local copy of the credential test kit, separate from the PATH
installation. Review `scripts/smoke-credentials.ps1` and the supplied hashes.

The kit contains `celeste.exe`, `credential-smoke.exe`, `rollback-2.0.0.exe`
and `smoke-credentials.ps1`. Use the expected SHA-256 values from a trusted
build handoff. The script refuses an existing Celeste profile and verifies
all three binaries before writing any credentials.

```powershell
powershell.exe -NoProfile -NonInteractive -File .\smoke-credentials.ps1 `
  -DisposableAccount -ExpectedSHA256 $CandidateHash `
  -ExpectedHarnessSHA256 $HarnessHash -ExpectedRollbackSHA256 $RollbackHash
```

Require exit 0, a single JSON report, `passed: true`, the expected hashes
and every named check marked `pass`. Save only the report. Discard the
account after the test, including on timeout or failure.

The harness uses generated test credentials to check migration, direct
OS-store readback, reload, rotation, deletion, retention on a rejected
oversized write, and cleanup. It restores a synthetic backup for a 2.0.0
binary in a separate directory. This tests profile rollback. Signed
installer behavior, live provider calls, SSE clients and the maintainer's
build key require separate checks.
