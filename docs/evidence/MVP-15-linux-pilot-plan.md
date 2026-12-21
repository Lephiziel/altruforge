# MVP-15 Linux contribution-quality pilot plan

## Status

The public upstream `SkinyFlash/altruforge-mvp15-quality-pilot` and
contributor-owned fork `Lephiziel/altruforge-mvp15-quality-pilot` are set up.
Setup PR #1 was merged as `aee47db067da3115c939805d9478fb94dbd43640` with
`enabled: false`; enablement PR #6 was merged as
`5d5d1abb01bab572684279f6c3b3a403dd5ff2c7` after unit, oracle-selection, and
vet passed in CI run `50872583364`. Bootstrap PR #5 was merged as
`d024f198cf0455ae6066413d5da7be7f5d925392`. CI run `50825363954` passed unit,
oracle-selection, and vet on setup head `6323c83f6105fb1b02e9d1cec00df1b584816efa`.
Altruforge PR #69 was merged as `926c072ab8160dd7f9b0aa5563e51291fca007be`;
its four ruleset-required checks passed. The separate
`executor-integration-windows` WSL check failed on PR #67's final head and is
recorded as a non-required integration limitation, not hidden. Public task
issues #2–#4 are the prepared task set. At this freeze point, no task has been
claimed, no Codex model turn has started, no coordinator lease has been created,
and no contribution PR has been published. The public README-marker fixture is
not a source-quality target.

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
the allowed write paths. The merged runtime fix uses the finalized candidate's
first-parent diff and trusted `ALTRUFORGE_TASK_ID` injected from the selected
task checkpoint. PR #69 tests all three correct implementations, all three
wrong implementations, and a cross-task source edit through the real
`verify.GitWorkspace.FinalizeCandidate` path; each case checks candidate and
protected oracle files remain unchanged. Its required CI checks passed on
Windows, macOS, and Linux. The WSL executor integration remains a separately
tracked failure, not a pilot result.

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
global CLI is `0.178.0`, but the exact package was checked without a model turn
using `npm exec --yes --package=@openai/codex@0.171.0 -- codex --version` and
`... codex login status`; it reported `codex-cli 0.171.0` and `Logged in using
ChatGPT`. The pilot must invoke that exact package version rather than the
unqualified global binary. No credentials were copied. The fixture manifest
pins public image
`docker.io/library/golang:1.27.3-bookworm@sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871`
for `linux/amd64`. Docker pulled that exact registry digest; a network-disabled,
read-only worker probe observed Go `1.27.3` and Git `2.39.5`, and the fixture's
tests passed in that image. No pilot model turn or task worker has run for this
plan.

The merged enabled manifest pins the project repository, task labels, task/PR
capacity, allowed paths, independent oracle command, image, and 300-second
single-attempt limit. Exact issue identities and acceptance criteria are
recorded below. Recheck issue eligibility and protocol lease/capacity state
immediately before each branch.

MVP-15 remains incomplete until the three-task paired pilot, required artifact
redaction, actual maintainer review, and remaining acceptance evidence are
recorded.

## Pre-run freeze record

This freeze was recorded after the separately reviewed manifest-enable PR #6
merged and before any model turn or pilot run. All six branches must use the
same immutable public `main` base:

| Item | Frozen identity |
| --- | --- |
| Public repository | `SkinyFlash/altruforge-mvp15-quality-pilot` |
| Common execution base | `5d5d1abb01bab572684279f6c3b3a403dd5ff2c7` |
| Runtime integration | Altruforge PR #69 merge `926c072ab8160dd7f9b0aa5563e51291fca007be` |
| CI bootstrap | Public PR #5 merge `d024f198cf0455ae6066413d5da7be7f5d925392` |
| Manifest enablement | Public PR #6 merge `5d5d1abb01bab572684279f6c3b3a403dd5ff2c7`, one-line `enabled: true` change |
| Effective policy digest | `sha256:651ddc1e6f2420e06fecd8fc252ff83610a782331f8ced112cd784061d7c4604` |
| Setup CI evidence | Run `50825363954`, setup head `6323c83f6105fb1b02e9d1cec00df1b584816efa`, passed |
| Enablement CI evidence | Run `50872583364`, unit, protected oracle-selection, and vet passed |
| Worker image | `docker.io/library/golang:1.27.3-bookworm@sha256:025eefc1e8dbe63201734a72aaa0a55d7a077f2d8410432f8ae2f3e939f32871`, `linux/amd64` |
| Agent CLI | Codex CLI `0.171.0`, exact pinned executable at `$HOME/.local/share/altruforge/codex-0.171.0/node_modules/.bin/codex`; authenticated with supported ChatGPT sign-in |
| Model/config | `gpt-6-luna`, `model_reasoning_effort = "medium"`; config SHA-256 `233d44fceec9a494ec3759c1072ac88df41b1da0632d2692eab5b73e9ff1eea0`; no model turn has validated provider support |
| API-key billing | `OPENAI_API_KEY` absent; no API-key billing or credential override configured |
| Preparation host | Linux/x86_64, kernel `7.3.9-arch1-1`, Go `go1.27.5-X:nodwarf5`, Docker client/server `29.10.2` / `29.10.2`; recheck at launch |
| Issue snapshot | On 2026-12-21, #2–#4 were open and `pilot-ready`, unassigned, and had no comments; recheck each before use |
| Coordinator workflow warning | PR-close events `50864606326` and `50872798016` ended `startup_failure` with no jobs. The `issue_comment` claim path remains unverified; do not treat these runs as leases or manually create lease state. |

### Frozen tasks and branch order

Each treatment starts from the same base commit in a clean, separate worktree.
Pair order is public issue #2, then #3, then #4. Treatment order is balanced
across pairs:

| Execution order | Pair | Public issue | Task | Treatment |
| ---: | ---: | ---: | --- | --- |
| 1 | 1 | #2 | Unicode-safe rune truncation | Altruforge-assisted |
| 2 | 1 | #2 | Unicode-safe rune truncation | Direct Codex |
| 3 | 2 | #3 | Unicode whitespace normalization | Direct Codex |
| 4 | 2 | #3 | Unicode whitespace normalization | Altruforge-assisted |
| 5 | 3 | #4 | Bounded page-range parsing | Altruforge-assisted |
| 6 | 3 | #4 | Bounded page-range parsing | Direct Codex |

The task-to-source mapping is fixed as follows:

| Issue | Allowed production source file | Required behavior |
| --- | --- | --- |
| #2 | `pilot/src/truncate_runes.go` | Implement Unicode-code-point-safe `TruncateRunes` |
| #3 | `pilot/src/normalize_whitespace.go` | Implement Unicode-aware whitespace normalization |
| #4 | `pilot/src/parse_page_range.go` | Implement ordered bounded page-range parsing |

Before each branch, recheck that its issue is still open and
`pilot-ready`, has no active lease/run marker or existing harness PR, and still
matches its frozen acceptance criteria. If any identity or eligibility changed,
stop and revise this record before either treatment. The final model name and
Codex configuration are frozen from the local configuration without a smoke
turn. If this configuration is unsupported or fails authentication on a real
branch, record that branch as failed within its budget, do not change settings,
and do not retry that branch. Use the same CLI, model, and configuration for
both treatments.

### Frozen budget

Each of the six branches has one inclusive 300-second budget for implementation,
acceptance checks, and review. The series ceiling is exactly `6 × 300 = 1,800`
seconds. No retry, extra implementation attempt, or review-time extension is
allowed. Setup time is measured separately. Orchestration overhead is reported
separately but remains inside each branch's 300-second wall-clock budget. An
infrastructure failure is recorded as a failed/blocked branch; do not rerun
outside the six-branch ceiling.

The reviewed manifest-enable PR has merged. Each Altruforge-assisted run must
obtain authoritative lease state through the coordinator protocol; never create
or edit lease state manually. Record protocol-issued run IDs, leases, immutable
branch revisions, and actual task start/end timestamps in the results addendum
after (not before) each real run.
