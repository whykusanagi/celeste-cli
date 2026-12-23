# Migrating custom commands

Create the new directory with `celeste skills --init`. Copy your trusted JSON
command files from `~/.celeste/skills/` to `~/.celeste/commands/`. Keep
`~/.celeste/skills.json` where it is. That file stores provider settings.

Check the result with `celeste skills --list` and `celeste skills --info NAME`.
Built-ins take precedence. Next come the new commands, then legacy JSON files.
Files are processed in filename order within each directory. A duplicate tool
name triggers a warning and keeps the first definition. Invalid JSON triggers a
warning and other files continue loading. Only trusted home directories supply
command definitions, never a project's `.celeste/commands/`.

When the new command works, archive its legacy copy outside either directory.
To roll back, restore your archived copy and move the new file out of
`commands/`. Restart Celeste after either change. Existing scripts can still
use `celeste skill NAME` or `celeste skills --exec NAME`.

## Agent Skills

Save a user skill at `~/.celeste/skills/review/SKILL.md` or a project skill at
`.celeste/skills/review/SKILL.md` in the current workspace. For example,

```markdown
---
name: review
description: Review local Go edits for missing error handling.
---
Check the current diff for ignored errors. Cite each file and line.
```

Use lowercase letters, digits and single hyphens for names up to 64 characters.
The name must match the directory. The description is limited to 256 bytes.
Celeste advertises up to 32 entries, taking user entries first, in filename
order. A user entry wins if a project entry has the same name. Chat, agent,
MCP chat and ACP use this catalog. Only the name, description and origin
enter the prompt. `load_skill` reads the body when asked. The body limit is
32 KiB. Symlinked files and directories are ignored. Neither metadata nor
instructions can change permissions, execute commands or register hooks.
Treat project skills as untrusted material. Restart after adding a skill or
changing a skill's metadata.
