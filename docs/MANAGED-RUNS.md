# Managed reviews and checked edits

## Calling the review harness

Run the first command in the target workspace. Save the returned run ID as
`RUN_ID` for the status lookup. Use the last command only if the review
stopped at a lower turn budget.

```sh
printf '%s' 'Review the error path in main.go.' |
  celeste agent --access review --goal-file - --output jsonl
celeste agent --status "$RUN_ID" --output json
celeste agent --resume "$RUN_ID" --max-turns 80 --output jsonl
```

Consume stdout as JSON Lines and check the final outcome and exit code.
A finished review returns `completed_unverified` (0). Inspect findings before
acting on them. `blocked` (3) requires a decision, `budget` (4) means the
limit was reached and `stalled` (5) calls for a different approach. Treat a
missing final result as incomplete and inspect status before retrying.

The review command uses a provider. It exposes a bounded text snapshot to
read-only tools, without starting shells, repository hooks or MCP servers.
The final event distinguishes a review from independent verification.
Inspect the reported exclusions. Status is a local lookup. Only a budget stop
can resume with a larger cumulative turn count, unchanged inputs, configuration
and endpoint. Keep the working directory unchanged between these commands.
For editors see [Agent Client Protocol](ACP.md). MCP callers can request
`access: "review"` in agent mode and retain the durable agent run ID.

## Review a saved result in chat

Use `/run review-…` with a complete ID from JSONL in the same workspace.
F2 reopens that result. Press **r** to check it against the current files,
**Enter** for a check's details and **Esc** to return. This lookup does not
put the result in the conversation. The command-line status lookup works
without credentials.

At 120 columns and 28 rows or more, F2 through F4 share the screen with the conversation. Tab changes focus. A smaller terminal uses the full frame. Press `m` in F2 for the saved `task_memory` record. Each run keeps up to eight entries per category for confirmed facts, rejected hypotheses, next steps and unresolved questions. Check the attempt and evidence. Worker notes are untrusted. Stale observations cannot authorize work.

Tool requests with an action digest show the actor, workspace, arguments and available file fingerprints. Scroll through long requests before choosing a decision. Tab changes the selection, Enter confirms and Esc denies. A resize clears the selection. Review the scope before saving a rule. Forced prompts offer only a one-time choice. Built-in write, patch and splice operations recheck the reviewed input and target before dispatch. This cannot prevent a separate process from racing a later write.

F3 or `/run diff` previews tracked changes against HEAD, including staged
edits. F4 or `/run impact` shows changed symbols, callers up to three hops
away and possible test gaps. These two views follow the working tree.
They can differ from the artifact in F2. Untracked files, stale indexes
and incomplete call edges can hide changes. Refresh with `/index update`.
A filename match identifies a test candidate. Only a test run can provide
a verdict. Press Enter on a file and use `[` and `]` to navigate hunks. Press `r` to refresh. In F2 check detail, `d` opens the saved diagnostic when available. Logs can contain sensitive test output and stay in the private run record. Use `/menu` and press **/** to filter commands.

## Try a checked edit on macOS

A checked edit can change one existing file. Use a disposable project and a
provider authorized to read it. In a project containing `src.go` with
`const label = "bad"` and a separate `src_test.go`, put the following in
`../task.json` outside the project.

```json
{
  "version": 1,
  "objective": "Replace the bad label with good",
  "write_paths": ["src.go"],
  "protected_paths": ["src_test.go"],
  "criteria": [{"id": "label", "required": true}]
}
```

Run the following from that project.

```sh
celeste agent --access edit --sandbox required --contract ../task.json \
  --check 'label=grep -Fxq "const label = \"good\"" src.go' --output jsonl
```

The caller provides the check. The model can propose one exact replacement.
Checks run on a read-only copy of permitted text files, with private scratch
space and networking disabled. A zero exit here proves the text check only.
A missing binding, failed required check, changed input or unavailable
sandbox prevents normal application. Linux and Windows currently block
this edit mode. Use read-only review there.

### Recover an interrupted edit

In the original workspace, inspect a pending operation with
`celeste agent --status "$RUN_ID" --output json`. To record an observation
after the writer exits, run

```sh
celeste agent --reconcile "$RUN_ID" --output json
```

The command locks the workspace and the run, then compares the file hash
and the complete permitted snapshot against the saved evidence. It never
calls a provider, executes a check or writes a project file. A matching
observation updates the local run record once. Read it again with `--status`.

| Observation | What to do |
| --- | --- |
| `postimage_observed` with `reverify` | The proposed content is present. Check the current artifact before accepting it. Authorship remains unknown. |
| `preimage_observed` with `fresh_authorization` | The original snapshot is present. A new edit requires fresh authorization. |
| `inspect` | A file diverged, is unavailable or another input changed. Check the project diff. The pending record stays intact and the reported checks become stale. |
| `workspace_busy` or `run_busy` | Wait for the active operation to stop and inspect status again. |

Reconciliation returns exit 3 (`blocked`) even on a matching observation.
For `postimage_observed` you can check the exact candidate again on macOS.
Supply the original contract and all the same command bindings yourself.

```sh
celeste agent --reverify "$RUN_ID" --sandbox required --contract ../task.json \
  --check 'label=grep -Fxq "const label = \"good\"" src.go' --output jsonl
```

A changed binding, changed file or changed policy prevents acceptance.
The new attempt runs on a read-only copy without a provider call. It
replaces old check results and reports `observed_candidate_verified` on
success. It makes no claim about who wrote the bytes. If interrupted, check
status first and explicitly repeat the command to rerun all checks.
Unrelated editors do not honor Celeste's locks. Edits never replay automatically.

### Bounded repairs and review dependencies

For a Go project use a criterion such as `{"id":"suite","required":true,"adapter":"go-test"}` with `--check 'suite=go test -json ./...'`. A successful process with no executed tests cannot satisfy this adapter. It counts top-level test outcomes. Other commands report exit status without an inferred count.

Add `--repair-attempts 1` to a checked edit to authorize one correction after a definitive failure. The default is zero and the maximum is two. A repeated proposal stalls. A budget-stopped edit can use `--access edit --resume "$RUN_ID"` with a larger `--max-turns`, the same profile, sandbox, contract and check bindings. A new proposal must pass the complete check set. Use reconciliation for an uncertain write.

For an in-session `spawn_agent` review, supply a `managed_run` and fresh `task_id` with type `review` or `explore`. Required `depends_on` tasks must have matching evidence. `optional_depends_on` includes completed observations when available. Use `return_to` with an earlier task ID, a new ID and rejection details in the goal for a targeted return. The owner and role stay fixed. Superseded results and required descendants cannot satisfy new work. Typed submission is required. Verify the final assembled artifact independently.

Use `/agents check <task_id>` to inspect a completed review in the current session. The inspector checks required dependencies and lists optional results. It never dispatches the saved checks. To recheck an accepted edit on macOS, use the current run ID and artifact digest and the original caller-supplied contract and command from the example above.

```sh
celeste agent --verify-assembly "$RUN_ID" --artifact "$ARTIFACT_DIGEST" \
  --sandbox required --contract ../task.json \
  --check 'label=grep -Fxq "const label = \"good\"" src.go' --output jsonl
```

This operation reruns the bound checks on a copy without calling the provider or applying the edit again. `assembly_verified` applies to the artifact and these checks. It does not certify the reviewers' judgments or the in-session dependency graph. A different digest, contract or command blocks the run.
