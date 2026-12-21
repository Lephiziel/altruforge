# MVP-15 Linux contribution-quality pilot plan

## Status

Preparation only. The private fixture remains private and is not the pilot
target. A separate public upstream
`SkinyFlash/altruforge-mvp15-quality-pilot` and contributor-owned fork
`Lephiziel/altruforge-mvp15-quality-pilot` now exist. Draft setup PR #1 in the
upstream proposes the disabled project manifest, independent oracles, and
trusted coordinator workflow. Public task issues #2–#4 are labeled
`pilot-ready`. Altruforge PR #69 proposes trusted task-ID injection and real
finalization/oracle integration regressions; its CI and review are pending. No
task was claimed, no Codex turn was started, no coordinator lease was created,
and no contribution PR was published. Keep the manifest disabled until
maintainers review the setup and runtime fix. The public README-marker fixture
is not a source-quality target.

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

The current issue-criterion-to-oracle mapping is:

| Issue criterion | Independent oracle evidence |
| --- | --- |
| Truncate by Unicode code point without splitting UTF-8 | ASCII prefix and multibyte boundary cases |
| Non-positive limit returns empty; short input stays intact | Negative, zero, empty, and limit-beyond-length cases |
| Collapse Unicode whitespace to one ASCII space; trim edges | ASCII trim/collapse, Unicode whitespace, whitespace-only, and empty cases |
| Preserve non-whitespace runes and order | Mixed ASCII/emoji preservation case |
| Parse positive ASCII pages and inclusive ranges; preserve listed order | Single/range and `5,2-3,1` cases |
| Trim Unicode whitespace around entries and endpoints | ASCII and Unicode whitespace cases |
| Reject malformed/empty/zero/descending/duplicate/overlapping input | Empty, empty item/endpoint, malformed, signed, zero, descending, duplicate, overlap, and non-ASCII digit cases |
| Enforce the page bound and bounded expansion | `10000`, rejected `10001`, and maximum valid `1-10000` expansion |
| Return an error for invalid input | Every negative parser case asserts a non-nil error |
| Modify only the assigned source file | Real-finalize integration rejects cross-task file changes and checks immutable candidate paths |

The replacement issue mapping is private #2 → public #2 (rune truncation),
private #3 → public #3 (whitespace normalization), and private #4 → public #4
(page-range parsing). The matching numbers do not make the issues identical;
the public issue bodies are frozen independently. Each oracle is stored outside
the allowed write paths. The current fix uses the finalized candidate's
first-parent diff and a trusted `ALTRUFORGE_TASK_ID` injected from the selected
task checkpoint. PR #69 tests all three correct implementations, all three
wrong implementations, and a cross-task source edit through the real
`verify.GitWorkspace.FinalizeCandidate` path; each case checks that candidate
and protected oracle files remain unchanged. The tests passed locally on Linux
amd64, but PR checks and independent review remain pending. These are regression
tests, not pilot results.

## Comparison and budgets

Use paired runs from the same immutable base: each of the three tasks gets one
harness-assisted attempt and one direct Codex attempt in a separate clean
worktree. Freeze pair order before execution. Keep the Codex CLI, model,
configuration, supported sign-in mode, host, toolchain, base, and acceptance
commands identical. Record exact versions and revisions. Measure orchestration
overhead separately; do not extend a task's budget to hide it.

| Budget | Per execution | Series ceiling |
| --- | ---: | ---: |
| Complete task/branch budget, including checks and review | 300 seconds, one implementation attempt, no retry | 6 branches / 1,800 seconds |
| Setup | Separate, recorded before freezing the base | Not part of execution cap |

The 300-second cap is inclusive: implementation, acceptance checks, and review
must all fit within it. These are caps, not targets. Do not add hidden retries
or separate review time/budget. Do not fall back to API-key billing. If the
subscriber provider reports quota/auth interruption, capture the real
observation and stop within the frozen budget; do not fabricate or induce
quota exhaustion. A failed implementation remains a result and is not
silently retried. Infrastructure failure is reported as a failed/blocked branch,
not rerun outside the six-branch, 1,800-second ceiling.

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

The required pinned Codex CLI is `0.171.0` with supported ChatGPT sign-in. The
currently observed CLI `0.178.0` does not satisfy that requirement. Verify
readiness without a model turn and without copying credentials. The fixture
manifest now pins public image
`docker.io/library/golang:1.27.3-bookworm@sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871`
for `linux/amd64`. Docker pulled that exact registry digest; a network-disabled,
read-only worker probe observed Go `1.27.3` and Git `2.39.5`, and the fixture's
Go tests passed in that image. No pilot model turn or task worker has run for
this plan.

Before enabling the manifest, recheck the selected repository's protected
base, allowed paths, independent test command, task/PR capacity, active leases,
and provider sign-in. Record exact issue and PR identities privately before
starting. If any identity or capacity changes, stop and reselect before a run.

MVP-15 remains incomplete until the three-task paired pilot, required artifact
redaction, actual maintainer review, and remaining acceptance evidence are
recorded.
