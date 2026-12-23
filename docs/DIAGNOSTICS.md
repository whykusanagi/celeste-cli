# Optional diagnostics after edits

To use a language server for a trusted project, start Celeste with
`CELESTE_LSP` set to a JSON object. The workspace and server executables must
be absolute paths. Omit a language to leave it off. For example, in a POSIX
shell with gopls installed at the indicated location, run

```sh
CELESTE_LSP='{"workspace":"/Users/me/app","go":["/Users/me/go/bin/gopls"],"typescript":["/usr/local/bin/typescript-language-server","--stdio"]}' celeste chat
```

The server is user-selected code. Choose a trusted binary outside the
workspace. Only enable it for projects you trust, because language servers
can load project configuration and start other tools. Celeste uses the
configured shell sandbox when enabled and skips diagnostics if it cannot
start that sandbox. Disabling the session shell also disables these checks.

After a successful `write_file`, `patch_file` or `splice_file`, Celeste can
append `lsp_diagnostics` to the tool result. A move checks both affected files.
It starts a fresh stdio server for each file, opens the edited content, and
checks the exact URI and any reported document version. TypeScript and TSX
also accept reports without a version because typescript-language-server
omits it and each process sees only one document revision. Go requires a
version. Files over 256 KiB, unsupported extensions and files changed during
the check are skipped. At most five messages of 400 bytes each are included.
All observations for one edit share a two-second deadline by default.
A slow server can miss a finding during startup. To allow four seconds,
add `"timeout_ms": 4000` to the same `CELESTE_LSP` object. Positive values
are capped at 5,000 ms. Zero or negative values use the default. A shorter
caller deadline takes precedence.

A language server still waiting for findings when the deadline expires
adds `"lsp_status":"timeout"` to the successful edit result. TypeScript can
publish an empty syntax report before a semantic error. Celeste keeps
listening in this case, so a clean file can also reach the deadline.
Treat a timeout as incomplete, even when an earlier file produced findings.

A missing or crashed server leaves the edit intact. Empty output does not
prove correctness. Run your usual build and tests separately.
