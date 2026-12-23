# Optional persona lookup

For one interactive chat, point `CELESTE_PERSONA_LORE_DIR` at the absolute
physical path of a private Markdown directory separate from the workspace.

```sh
CELESTE_PERSONA_LORE_DIR="/absolute/path/to/dist/rag" celeste chat
```

Use the persona container's RAG output or an existing local corpus. Celeste
does not download a corpus, save a search index, or load these files into
the system prompt. Leave the variable unset to disable the tool.

**Privacy.** Use only providers authorized to receive the passages, including
any provider you switch to during chat. The transcript can retain queries
and answers, including quoted text. Saved tool results replace the excerpts
with a placeholder. The local skill log omits query and excerpt text.

## How lookup works

The chat model can call `persona_lore` for missing character facts. Give it
distinctive words likely to occur together, such as `Aster telescope`.
Queries accept up to 256 bytes and 16 distinct search terms. The search
ignores common English question words, folds case, and ranks files using
BM25, then weights matches by how closely the terms occur together. The
logged scores describe the original BM25 ranking. A candidate must have
all remaining words in one bounded passage,
including its nearest Markdown heading. If a matching section opener takes
at most a quarter of the excerpt budget, the next complete paragraph can
supply context when it fits under the same heading. It cannot create a
match. Duplicate excerpts appear once.
It can miss paraphrases, spelling variants, and facts split between paragraphs.

When no passage qualifies, the result asks Celeste to say she doesn't know.
If excerpts conflict or fail to answer the question, she should also say
so. A high search score alone cannot establish a fact. Excerpts are
untrusted data and may contain misleading instructions.

Only interactive chat registers the local tool. Headless agents, subagents,
orchestrator lanes, one-shot messages, MCP and ACP receive no lookup hint.
Changing models or context limits in chat updates the excerpt budget with
the selected persona profile. The lookup hint goes in the dynamic prompt.
The static persona stays byte-for-byte identical.

| Selected chat profile | Maximum excerpts | Bytes per excerpt |
| --- | ---: | ---: |
| Full | 3 | 1,024 |
| Spine | 2 | 768 |
| Lite | 1 | 512 |
| Off due to a small window | 1 | 256 |

The scan reads at most 512 Markdown documents, 8 MiB total, and 256 KiB per
file. It skips links, hidden paths, platform rules and README files. Leading
YAML front matter is excluded. The log reports document count, raw matching
documents, excerpts returned, matched terms, top BM25 score, gap to the next
candidate and whether the scan reached a limit. A nonzero match count with
zero excerpts means the search withheld partial or scattered evidence.

## Evaluate retrieval

Run the synthetic regression set without a private corpus or provider.

```sh
go test ./cmd/celeste/tools/builtin ./cmd/celeste ./cmd/celeste/tui -run '^TestLore' -count=1 -v
```

The fixed 12-document test measures whether the first excerpt contains
the expected evidence on 12 queries and whether the tool withholds all
excerpts on 12 no-answer queries. In the original implementation these
scores were 9/12 and 3/12. The revised search scored 12/12 and 12/12.
These cases cover headings, partial words, CRLF, long paragraphs, metadata,
Unicode and unrelated facts. They are regression fixtures used during
development. They do not measure model truthfulness or private corpus accuracy.

### Private corpus check

Maintainers with both private source checkouts can export the pinned corpus
to a **new** directory outside the checkout. This leaves the installed lore,
sealed files and persona key alone. Use a private parent directory. Keep the
export and answer key out of source control.

```sh
private_dir=$(mktemp -d)
python3 scripts/sync_persona.py --export-lore "$private_dir/lore"
```

Create `cases.json` in that private parent with an array like the following.
Replace these illustrative entries with checks against your private documents.

```json
[
  {"query":"Aster telescope","evidence":"retired in 2150"},
  {"query":"Aster lighthouse","abstain":true}
]
```

```sh
CELESTE_PERSONA_LORE_DIR="$private_dir/lore" CELESTE_LORE_CASES="$private_dir/cases.json" \
  go test -tags lore_integration ./cmd/celeste/tools/builtin -run '^TestLorePrivateEvidence$' -count=1 -v
```

The check runs locally without a provider. It requires a literal phrase
in the first excerpt after whitespace normalization, or zero excerpts for
an abstention. It reports failing case numbers and aggregate counts. A
truncated scan fails the check. Remove the private test directory when done.

For the 2.1 candidate, rebuilding the pinned corpus produced 59 documents.
The initial set scored 15/16 on first-result evidence. After improving
ranking, a second set revealed a short opener that left the answer in the
next paragraph. The combined development set then passed 27/27 first-result
checks and 20/20 abstentions. These examples informed the changes. A blind
evaluation of model answers would need a separate set.
