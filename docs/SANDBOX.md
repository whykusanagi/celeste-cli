# Sandbox

Celeste can run the model's `bash` commands inside the operating system's sandbox, so a command can write only to the workspace, the temp directories and your build caches, and optionally cannot reach the network. Reads are not restricted.

| OS | Sandbox |
|---|---|
| macOS | A seatbelt profile, run with `/usr/bin/sandbox-exec`. |
| Linux | [bubblewrap](https://github.com/containers/bubblewrap) (`bwrap`), when it is installed and can create user namespaces. |
| Windows | None. Commands run with the command denylist only. |

The sandbox is **off by default in 2.1**. Turn it on in `~/.celeste/config.json`:

```json
{
  "sandbox": { "enabled": true }
}
```

This holds whichever profile is active: a named profile (`-config <name>`, or a `config.<name>.json` with `"default": true`) inherits the `sandbox` settings of `~/.celeste/config.json`. A profile can set its own `sandbox` object; each key it sets (`enabled`, `network`, `writable`) replaces config.json's, and the keys it leaves out still come from config.json.

In 2.1 the same shell policy applies to chat, agents and subagents, direct
`celeste skill bash`, custom JSON commands, agent `--verify-cmd` checks
and bash tools exposed through MCP and ACP. The command denylist checks
the built-in bash tool first. User-authored verification and custom commands
bypass that denylist. Hooks and external MCP server processes have their own
trust settings and remain outside this policy.

Use `celeste shell --json` in a project to see the selected interpreter,
`sandbox` backend, `sandbox_network` and `sandbox_required`. A local status
lookup does not start an agent or create mount points. A required sandbox
that cannot start returns a nonzero status. This reports shell confinement.
It does not describe every process or prevent reads of all private files.

To require OS protection in a profile, set

```json
{"sandbox":{"required":true,"network":false}}
```

The effective `network: false` setting requires OS protection even when
`enabled` is false. A project may require protection. It cannot unset a
user requirement. Existing configurations that specify only `enabled: true`
retain the warning and fallback behavior described below.

Every `bash` command runs in its own process group, and a timeout or cancel kills the whole group, with or without the sandbox. A sandboxed command also runs in its own session, without celeste's terminal, so it cannot type into celeste's prompts.

## Managed edits

`celeste agent --access edit` requires `--sandbox required` and a working
macOS sandbox. Its checks use a read-only snapshot with networking disabled.
Linux and Windows support managed read-only review. See
[checked edits and recovery](MANAGED-RUNS.md#try-a-checked-edit-on-macos).
Inspect shell capabilities independently with `celeste shell --json`.

## What is writable

- the workspace;
- the git directories of the repository the workspace is in, when they are outside it: a linked worktree's (`git worktree add`, which is also how isolated subagents run) git dir and the repository's shared `.git`, a submodule's git dir, or the `.git` above a workspace that is a subdirectory of a repository. Without them `git add` and `git commit` fail. Celeste reads them from `.git` itself and believes only what git would have laid out: a symlinked `.git` is ignored, and a `.git` file counts only when it names a linked worktree's admin directory (whose `gitdir` file points back to this `.git` and whose `commondir` is the repository's `.git`) or a submodule's git dir (whose `core.worktree` points back). A git directory that is `/` or contains the workspace or your home directory is never made writable;
- the temp directories: `$TMPDIR` (or the system default), `/tmp` and, on macOS, `/private/tmp`;
- your user cache directory (`~/Library/Caches` on macOS, `$XDG_CACHE_HOME` or `~/.cache` on Linux), which holds Go's build cache;
- these build caches, when they exist: `~/go/pkg` (for each `$GOPATH` entry when it is set: its `pkg`; plus `$GOMODCACHE` when set), `~/.cargo` (or `$CARGO_HOME`), `~/.gradle` (or `$GRADLE_USER_HOME`), `~/.npm` and `~/.m2/repository`. The Cargo and Gradle homes are writable whole, since Cargo takes its lock there and the Gradle wrapper and daemon live beside the caches; that includes `~/.cargo/bin` and Gradle's init scripts. These locations are read from celeste's environment, not from `go env`'s config file;
- on macOS, `/dev/null`, `/dev/tty` and `/dev/fd/*`. On Linux the sandbox has its own `/dev`, and `/run` is an empty temporary directory (the directory `/etc/resolv.conf` points into there, systemd's, NetworkManager's or resolvconf's, stays visible read-only, so DNS keeps working).

Everything else is read-only to the command. Paths are compared after resolving symlinks.

### Git config and hooks stay read-only

Inside those writable directories, each git directory's `config`, `config.worktree` and `hooks` stay read-only, the workspace's own `.git` included (on macOS a deny rule after the allow rules; on Linux a read-only bind over the writable ones, and celeste creates a missing `hooks` directory and an empty `config.worktree`, as git would, so they can be bound). So do the files that tell git where a git directory is: each git directory's `commondir` (git takes its config from the directory a `commondir` names, in any git directory, a plain `.git` included) and `gitdir`, a linked worktree's or submodule's `.git` file, and, for a workspace below the repository's root, a `.git` in the workspace (git would find it first). On macOS the deny rule covers them whether or not they exist. bubblewrap can bind only over a path that exists, so on Linux celeste also checks them after every sandboxed command, outside the sandbox: one that appeared is removed, one that changed is restored, and the command's result reports it. The git directories that exist and the directories above them cannot be renamed aside either. Git run outside the sandbox, by you or by celeste, would otherwise run what a sandboxed command wrote there or pointed it at: a hook, `core.fsmonitor`, a merge or filter driver. So under the sandbox `git commit`, `git add` and `git merge` work, but commands that change the repository's config (`git config`, `git remote add`, `git push -u`, `git branch --set-upstream-to`) fail; run those yourself.

Celeste's own git commands (`git_status`, `git_log`, `git_diff`, the status line, the project snapshot and the merge of a subagent's lane) also run with `core.fsmonitor` off and hooks pointed at the null device, sandbox or not, and the lane merge replaces every merge driver the config defines with git's own text merge. They name the git directory celeste verified (`GIT_DIR`, `GIT_COMMON_DIR` and `GIT_WORK_TREE`, unless your environment sets `GIT_DIR`), so they never follow a planted `commondir`; they turn off every filter driver the repository's own config defines (a sandboxed command can make a repository of its own in the workspace; filters from your global and system config, such as git-lfs's, still run), do not check signatures, do not look inside submodules, and show diffs without textconv or an external diff.

## Settings

The `sandbox` object takes three keys, in `~/.celeste/config.json` (yours, also for named profiles, which can override it key by key in their own `config.<name>.json`) and in a workspace's `.celeste/config.json` (the repository's):

| Key | Meaning |
|---|---|
| `"required"` | `true` requires a working OS backend. If it is missing, Celeste blocks shell execution. |
| `"enabled"` | `true` runs `bash` in the sandbox, `false` without it. |
| `"writable"` | More writable directories. A relative path is relative to the workspace; `~/` is your home directory. |
| `"network"` | `false` cuts the network (local unix sockets still work on macOS). Default `true`. |

### Adding a cache directory

When a build writes somewhere else, the failed command's error says so:

```
blocked by celeste's sandbox (seatbelt): writes are limited to the workspace, temp and cache directories; add the directory to "sandbox.writable" in .celeste/config.json, or set "sandbox.enabled": false there (that file must be trusted: celeste hooks trust)
```

Add the directory, for every project in `~/.celeste/config.json`:

```json
{
  "sandbox": { "enabled": true, "writable": ["~/.cache/my-tool", "/opt/build-cache"] }
}
```

or for one project in its `.celeste/config.json`:

```json
{
  "sandbox": { "writable": ["../shared-out"] }
}
```

### Turning it off for one workspace

```json
{
  "sandbox": { "enabled": false }
}
```

in the workspace's `.celeste/config.json`.

### Cutting the network

```json
{
  "sandbox": { "network": false }
}
```

A command that fails to resolve or reach a host then gets a hint that the network is off.

## A repository's settings need your trust to loosen

A cloned repository could ship a `.celeste/config.json` that turns the sandbox off. So a repository's file applies like this:

- **Tightening applies always:** `"required": true`, `"enabled": true` and `"network": false`.
- **Loosening applies only once you trust the file:** `"enabled": false`, `"network": true` and `"writable"`.

Trust works as it does for repo hooks (see [HOOKS.md](HOOKS.md)): the approval is the file's path plus a hash of its `sandbox` object, stored in `~/.celeste/trusted.json`, and any edit to the object asks again. The chat asks on the terminal when it starts. `celeste agent`, subagents and MCP chat never ask: they skip an untrusted loosening with a warning that names `celeste hooks trust`. Approve it ahead of time:

```bash
celeste hooks list                              # shows .celeste/config.json#sandbox and its status
celeste hooks trust                             # approve this directory's sources (asks y/N)
celeste hooks trust --yes .celeste/config.json  # just the sandbox settings, without asking
```

An isolated subagent's worktree lane sits under the workspace and has its own copy of `.celeste/config.json`. When its `sandbox` object is the same as the one the parent run trusted, the lane reuses that trust; when it differs (the lane's branch changed it), it needs its own and is skipped with a warning like any other. A workspace outside the parent's never inherits trust.

A `.celeste/config.json` that is a symlink (or a FIFO or device) is not read at all: celeste warns that it is ignoring the workspace's sandbox settings, so none of them apply, the tightening ones included. One in a symlinked `.celeste` directory is read, so its tightening settings apply, but it is never trusted. Your own `~/.celeste/config.json` needs no trust.

## When no sandbox is available

With `"required": true` or an effective network cut, shell commands are blocked when the backend is unavailable. With only `"enabled": true` and no sandbox, `bash` commands still run, with the denylist only:

- **Linux without a usable bubblewrap** (not installed, or unprivileged user namespaces are disabled, as in many containers and CI runners): one warning per process, `bash runs without a sandbox: install bubblewrap (bwrap) to limit writes to the workspace; the command denylist still applies.` Install it with your package manager (`apt install bubblewrap`, `dnf install bubblewrap`, `pacman -S bubblewrap`).
- **macOS where `sandbox-exec` cannot apply a profile** (celeste itself running inside another sandbox): one warning per process.
- **Windows:** one log line; Windows has no sandbox in celeste.

## Limits

- Reads are not restricted: a command can read any file you can.
- On macOS, unix sockets are not restricted, and on Linux neither are sockets outside `/run`; a command that can reach a privileged daemon's socket (Docker's, for example) can act through it.
- Running celeste with your home directory as the workspace makes all of it writable, `~/.celeste` included.
- The shell sandbox covers the commands listed above. Celeste's own file tools (`write_file`, `patch_file`, `splice_file`) already write only inside the workspace.
