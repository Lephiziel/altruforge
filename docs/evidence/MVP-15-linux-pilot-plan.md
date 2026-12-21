# MVP-15 Linux contribution-quality pilot plan

## Status

Preparation only. A separate owner-controlled private Go fixture now has a
Draft setup PR, a disabled project manifest, three fresh labeled code-task
issues, and pre-authored independent acceptance oracles. No task was claimed,
no Codex turn was started, and no contribution PR was published. The maintainer
must review and merge/enable the fixture before any run; the disabled manifest
currently prevents work from starting. The earlier opt-in fixture with several
open Draft outputs and previously assigned helper tasks was not reused. The
public README-marker fixture is not a source-quality target.

## Prospective task requirements

Freeze three issue IDs and the same immutable base before either treatment.
Each task must:

1. require a small change to production source code, not only documentation or
   a marker;
2. have one observable behavior and bounded allowed paths;
3. have deterministic independent tests already present or authored/reviewed
   by the maintainer before the run;
4. not overlap another selected task's files or depend on its result; and
5. have no active lease, existing run marker, or open PR for the same task.

The three prepared task scopes are:

| Task | Source change | Independent acceptance coverage |
| --- | --- | --- |
| Unicode rune truncation | Implement `TruncateRunes(text, maxRunes)` in one source file | ASCII and multibyte boundaries; empty, zero, and negative limits |
| Unicode whitespace normalization | Implement `NormalizeWhitespace(text)` in one source file | ASCII/Unicode whitespace, trimming, collapse, and empty input |
| Bounded page-range parsing | Implement `ParsePageRange(input)` in one source file | Single pages, inclusive ranges, whitespace, malformed/descending/duplicate/overlap cases, and numeric bounds |

The three issue bodies and task IDs are frozen in the private fixture, while
the disabled manifest and oracle files are in its setup PR for maintainer
review. Each oracle is stored outside the allowed write paths and was
smoke-tested against a temporary implementation in an isolated worktree. These
smoke tests validate the oracle wiring only; they are not pilot results.

## Comparison and budgets

Use paired runs from the same immutable base: each of the three tasks gets one
harness-assisted attempt and one direct Codex attempt in a separate clean
worktree. Randomize which treatment runs first per task. Keep the Codex CLI,
model selection, sign-in mode, host, toolchain, acceptance commands, and
time budget identical. Record exact versions and base/tool configuration.

| Budget | Per execution | Series ceiling |
| --- | ---: | ---: |
| Implementation wall time | 300 seconds, one attempt, no automatic retry | 6 executions / 1,800 seconds |
| Independent Codex review | 180 seconds, one fresh reviewer session per result | 6 reviews / 1,080 seconds |
| Maintainer review | 15 minutes per result | 6 results / 90 minutes |
| Setup | 30 minutes before freezing the base | 30 minutes |

These are caps, not targets. Do not fall back to API-key billing. If the
subscriber provider reports quota/auth interruption, capture the real
observation and stop within the frozen budget; do not fabricate or induce
quota exhaustion. A failed implementation remains a result and is not
silently retried. Any infrastructure rerun must be separately recorded and
must not exceed the same series ceiling.

## Measurements

For each paired result record implementation elapsed time, acceptance-test
status, criterion-by-criterion result, changed paths, retries or interruption,
manual edits/fixes, independent-review findings, maintainer review time and
disposition, and regressions observed in the predeclared follow-up window.
Keep results attributed to harness versus direct Codex during analysis, but
blind the reviewer to treatment where practical. The maintainer makes the
final disposition. Report descriptive outcomes only; three pairs do not
support statistical claims.

## Readiness and validation

Linux amd64 readiness probes previously observed Go `1.27.5-X:nodwarf5`,
Docker `29.10.2`, Codex CLI `0.178.0`, and ChatGPT sign-in. These are
availability observations only; no model turn or Docker worker has run for
this plan.

Before enabling the manifest, recheck the selected repository's protected
base, allowed paths, independent test command, task/PR capacity, active leases,
and provider sign-in. Record exact issue and PR identities privately before
starting. If any identity or capacity changes, stop and reselect before a run.

MVP-15 remains incomplete until the three-task paired pilot, required artifact
redaction, actual maintainer review, and remaining acceptance evidence are
recorded.
