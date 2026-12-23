# Edit format evaluation for #305

**Decision for 2.1.0** — Keep `patch_file`. All three models made every requested edit with its current matcher. Hashline added a new addressing scheme without improving first-attempt correctness. Revisit the decision if a larger trial shows a reproducible benefit on repeated or heavily indented lines.

## First-attempt results

On December 18, 2026, each format received one separate batch of six synthetic files. A correct edit had to produce the expected file byte for byte. A wrong edit changed the file to anything else. A rejected edit changed nothing. There were no corrective retries. The Claude CLI required a launch configuration correction before its first successful request.

| Requested model | Format | Correct | Wrong | Rejected | Input tokens | Output tokens | Total tokens | Batch seconds |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Sakana Fugu | Current matcher | 6/6 | 0 | 0 | 551 | 409 | 960 | 4.53 |
| Sakana Fugu | Hashline | 6/6 | 0 | 0 | 493 | 315 | 808 | 3.09 |
| Claude Haiku (`claude-haiku-5-5`) | Current matcher | 6/6 | 0 | 0 | 984 | 663 | 1,647 | 4.00 |
| Claude Haiku (`claude-haiku-5-5`) | Hashline | 6/6 | 0 | 0 | 1,151 | 940 | 2,091 | 5.12 |
| Local Qwen 27B (4-bit MLX) | Current matcher | 6/6 | 0 | 0 | 272 | 243 | 515 | 83.88 |
| Local Qwen 27B (4-bit MLX) | Hashline | 6/6 | 0 | 0 | 435 | 222 | 657 | 99.03 |

Hashline used 152 fewer reported tokens for Fugu (15.8%), 444 more for Haiku (27.0%) and 142 more for Qwen (27.6%). Claude input includes cache creation plus uncached input. Timings include transport and, for Claude, CLI startup. Individual provider usage counts are appropriate for comparing the two batches on the same service. They do not predict a per-edit bill.

**Local Qwen** ran offline in a single MLX process with locally installed 4-bit Qwen 27B weights (architecture qwen3_5), deterministic decoding and thinking disabled. Timing excludes loading the weights. Neither configured local HTTP endpoint responded, so this measures generation and edit quality independently of serving integration.

## Method and limits

The six tasks changed a number, the second of two repeated returns, a Unicode label, only one of two repeated settings, a path with backslashes and a prefix within a long indented string. Each format received the same bodies, target instructions and ordering. No project content or user files appeared in the prompts. Model tools were disabled. The existing format requested a unique `old_string` and a `new_string`. The Go scorer used Celeste's actual `parseEdits` and `applyEdits` helpers including whitespace fallback. The candidate format identified a single line by its one-based number and the first eight hexadecimal digits of SHA-256 over that line without its newline. A replacement had to contain the whole new line and match its anchor.

Both matchers operated on in-memory fixtures. The experiment did not measure filesystem permissions, stale-read protections, multi-line hashline edits, or retries after a failed edit. All six results for each format came from one prompt, so the outcomes are correlated. No pass-rate advantage was demonstrated for the extra format.
