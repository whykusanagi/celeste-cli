# Upgrading to Celeste CLI 2.1.1

## From 2.1.0

Keep your existing profiles and credentials. This patch adds no migration.
After installing the [verified binary](../VERIFY.md), run `celeste version`
and confirm it reports 2.1.1. If you already use Astra, check your saved
profile without sending a chat message.

```sh
celeste -config openai config --limits
```

Substitute your profile name for `openai`. Check that `model` is
`gpt-6-astra`. If `context_source` is `configured`, your previous override
still applies. [Review the defaults](LLM_PROVIDERS.md#gpt-6-astra) before
changing it. A keychain reference needs access to the original OS store.
Copying the profile alone does not transfer the key.

To roll back this patch, reinstall the verified 2.1.0 binary. That version
can read the same profiles but may omit the Astra effort setting.

## From 2.0

Stop running clients and back up `~/.celeste/` in a private location. Keep the
previous binary until you have verified your profiles. Decide how to store
credentials **before** launching 2.1. Even displaying a profile can migrate it.

## First session after upgrading

1. After choosing the [credential policy](#choose-how-to-store-credentials),
   run `celeste config --show` and check the endpoint and model. Use
   `celeste -config NAME config --set-key-stdin` to rotate a key privately.
2. Run `celeste shell --json`. Windows can use PowerShell without Git. Use
   `celeste --shell bash chat` for a Bash-dependent project or `--shell none`
   to disable shell-backed tools. Review [sandbox support](SANDBOX.md).
3. Copy trusted custom command JSON into `~/.celeste/commands/`. Legacy
   files still load. Keep `skills.json` and `SKILL.md` in place. Verify
   precedence with [the command guide](COMMANDS.md).
4. Run `celeste memories` in the original project directories to import older
   notes that lack a recorded directory. Subdirectories now share a store
   within each worktree. [Original notes are retained](MEMORY.md).
5. Open `celeste chat` in the intended repository. Inspect `/limits` and
   `/index`. When automatic indexing is deferred, use `/index update` to opt
   in after checking the path. [See the new controls](WHATS-NEW-2.1.md).

The default chat budget stays at 25 turns. Native compaction, local lore
and language-server diagnostics require explicit configuration. Checked
edits from a parent agent require the macOS sandbox.

## Testing credential storage

Use a disposable OS account and synthetic credentials for testing. A temporary
home directory can isolate Celeste's files while sharing the OS credential
store. Keep an owner-only backup of that account's Celeste files before
migrating them. Older clients cannot resolve keychain references.

## Choose how to store credentials

- **Private test builds** with `-test.` in the version preserve the previous
  default until you opt in. To exercise automatic migration in a disposable
  account, set `CELESTE_TEST_KEYCHAIN=1` for the test process. A profile that
  already selects `"secret_store": "auto"` uses the OS store even in a preview.
- **Ordinary builds** enable automatic migration on first configuration use.
  The same process checks only once. This includes commands that load provider
  configuration, even `config --show`. Version and managed status lookups
  require no credential load.
- **File mode** is an explicit opt-out. Before first use, set
  `"secret_store": "file"` in the main `~/.celeste/config.json`. Existing
  references still require store access. This option cannot export them.
- **Headless Linux** without a session bus or an installed Secret Service
  retains private files and warns once when the default policy encounters
  a plaintext credential. Environment-only use skips that service probe.
  A broken connection, locked collection, explicitly selected OS store
  or missing referenced credential can still require operator intervention.
  Restore store access before trying again.

Use the exact lowercase field name `secret_store` only in the main config.
Automatic migration skips malformed named profiles with a warning. Repair
the JSON before selecting the affected profile or running explicit migration.
An invalid main policy, unsafe path or failed keychain write still stops
migration.

### Recover from a failed profile switch

If chat reports `Endpoint unchanged`, the previous provider is still active.
Unlock the credential store or repair the profile, then run `/endpoint NAME`.
A prompt that requested the failed route stays in the composer or queue.
Check F9 **before** selecting a working profile. A successful switch can
resume queued work. Confirm the provider in the header before sending a draft.

## Test migration, rotation and removal

1. To migrate explicitly, run `celeste config --migrate-keychain` without
   a profile flag. This command overrides file mode and enables OS storage
   for all profiles. Celeste processes recognized credentials in the main,
   named, secrets and skills JSON files, including orchestrator lane keys.
   It also migrates the shared `typesafe.key` file.
2. Inspect `celeste config --show` for the active profile or use
   `celeste -config example config --show`. The API key status should say
   `set (keychain)`. The service name is `celeste-cli`. Accounts have opaque
   identifiers scoped to their owning file, lane, field and generation.
3. Set or rotate a test key with `celeste -config example config --set-key-stdin`.
   A terminal prompts without echo. Avoid keys in arguments or shell history.
4. Run `celeste -config example config --delete-key` to remove that profile's
   provider key. Other credentials and shell environment variables remain.

Celeste verifies new credentials by reading them back before publishing
references. Each file commits separately. A later failure can leave some files
already converted. Retry after restoring access. Failed writes trigger
best-effort cleanup of uncommitted accounts. A process crash or a native
operation completing after a timeout may leave an unreferenced account.
A rotation can also report that the old entry needs manual removal. Never
delete all entries for the service.

## TypeSafe and Jev

Jev reads `TYPESAFE_API_KEY` first. Runtime use of this environment variable
does not save it. The explicit `celeste config --init jev` command saves that
value or a key supplied at the hidden prompt and enables shadow mode. Use it
again to rotate. With OS storage active, the file `~/.celeste/typesafe.key`
contains an account reference only. Keep the reference for all profiles.

Use `celeste config --delete-typesafe-key` to remove the shared entry and
its file. Unset `TYPESAFE_API_KEY` separately. This leaves provider keys
alone. A 2.0 client cannot interpret the reference. Restore the original
backup before starting an older client.

## SSE servers

`celeste serve --sse --token-keychain` generates a bearer in the OS store for
a new default server. Use the same flag on every start. The private
`server.token.keychain` file contains a reference and a fingerprint. Preserve
it. A missing or replaced entry blocks startup. Profile migration leaves
SSE tokens alone. Custom token paths always stay file-based.

A trusted local client can launch `celeste serve --token-stdout` with a pipe
and consume its output privately. This command transfers the actual bearer.
Do not log it, forward it to a model or pipe it to a terminal. The command
refuses a terminal or regular file as its direct output. Downstream programs
are responsible for protecting the value.

### Hand over an existing default bearer

1. Stop the server, back up the private default token and plan the change
   with clients. The original `~/.celeste/server.token` must be a private
   regular file owned by the current user, without symbolic or hard links.
   Only Celeste's 64-character hex bearer format is supported.
2. Run `celeste serve --token-import` alone. This preserves the bearer,
   verifies it in the OS store and publishes `server.token.keychain`.
   The original plaintext file stays in place for clients that read it.
   The command does not start a server. Retrying with matching sources
   verifies the same record. If publication fails, check whether the
   marker exists and retry after restoring access. Never discard a marker
   to work around a missing, locked or mismatched credential.
3. Start with `celeste serve --sse --token-keychain` and keep your usual
   port and TLS flags. File-only startup now refuses the marker. While
   both sources exist, a mismatch blocks startup and discovery. Restore
   the matching original before retrying.
4. Verify each client uses secure discovery or has the unchanged bearer
   in a trusted store. Only then retire the old file manually. Keep the
   marker. Celeste never deletes the client file during import.

## Downgrade

Stop clients and restore the complete matching backup before starting 2.0.
Keep the backup private. Restoring old files does not roll back provider
rotations, clean the OS store or make old SSE clients understand OS references.
Check current credentials with the provider if they have changed.

### Optional build key migration

The CLI never migrates the maintainer's `~/.celeste/persona.key` on startup.
To migrate it, keep an encrypted backup of the original file, then run
`make persona-keychain` in a trusted checkout. On Unix the file must be
private (mode 600). The helper checks the sealed persona's key ID, verifies
the OS store write and replaces the file with a reference and fingerprint.
Running it again checks the same entry. Run `make persona-check` with the
private checkouts to verify the result.

Keep the reference and backup. The reference alone cannot restore the key
on a different machine. Restore the original private file for older build
tools. Changing the file leaves the OS entry intact. During a keyed build
the linker arguments and resulting binary still contain the key.

### Other files

Google credential file paths remain paths. Upgrading does not guarantee
that all sensitive data has disappeared from local files or backups.
