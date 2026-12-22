# MVP-15 Linux contribution-quality pilot plan

> **Final disposition (2026-12-22):** The maintainer accepted MVP-15 with
> modified scope as a bounded Linux amd64 evidence pilot. This file remains the
> historical plan/results record; its six slots and elapsed values are
> unchanged. Strict pairing, separate historical setup/review timings, and a
> later-regression observation remain unknown/not established. See the
> [maintainer acceptance record](MVP-15-maintainer-acceptance.md). No slot was
> repeated, and no new run is authorized.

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
issues #2–#4 are the prepared task set. At the freeze point below, no task had
been claimed, no Codex model turn had started, no coordinator lease had been
created, and no contribution PR had been published. The first scheduled harness
branch was then attempted and failed before a model turn because the coordinator
workflow could not resolve its pinned `setup-go` action. The remaining five
branches had not started at that time. The failed slot 1 will not be retried;
continuation preserves the already planned slot 2 Direct Codex baseline and
conditions slots 2–6 on the reviewed coordinator/fixture pin updates. The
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

At the time this prospective plan was frozen, MVP-15 remained incomplete pending
the pilot and maintainer assessment. That historical status is superseded by
the maintainer's modified-scope acceptance recorded in
[MVP-15-maintainer-acceptance.md](MVP-15-maintainer-acceptance.md).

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

## Results addendum

The original series stopped after slot 1 because the trusted coordinator could
not resolve its pinned action. That was an infrastructure failure, not a
model-quality result. After the coordinator and fixture pins were reviewed and
merged, continuation slot 2 was attempted once as planned; its independent
oracle could not start because the direct-run wrapper did not provide the
trusted selected task identity or an immutable candidate commit. This is a
failed branch and was not retried. Slot 3 was then attempted once; Codex's
sandbox could not execute its configured internal binary, so no source file
was inspected or changed. This branch also remains failed and was not retried.
Slot 4 then completed and published verified issue #3 as Draft PR #8. Slot 5
selected issue #4, obtained the trusted lease, but failed because the agent
made no source change; that slot was not retried. The generation-1 lease
reservation was still active at the time of inspection and is being left
untouched to expire naturally.
After the reviewed config amendment merged, slot 6 ran once on issue #4. The
candidate was committed and passed the fixture Go test command, independent
oracle, and `go vet`; no PR was published. The review subcommand did not start
because the preserved launcher passed `-` together with `--commit`, an
unsupported Codex CLI argument combination. Slot 6 was not retried.

| Execution order | Pair/task/treatment | Result |
| ---: | --- | --- |
| 1 | Pair 1, issue #2, Altruforge-assisted | Failed before model invocation while awaiting the trusted coordinator claim |
| 2 | Pair 1, issue #2, Direct Codex | Failed after one implementation attempt and 51.594249600 seconds; oracle did not execute because required task identity/candidate context was absent; not retried |
| 3 | Pair 2, issue #3, Direct Codex | Failed before source inspection/change because the Codex sandbox could not execute its internal binary; 15.284093657 seconds; not retried |
| 4 | Pair 2, issue #3, Altruforge-assisted | Local tests, vet, independent oracle, fixture unit, and coordinator workflow passed; upstream checks unknown; Draft PR #8 published; 241.296603097 seconds |
| 5 | Pair 3, issue #4, Altruforge-assisted | Failed after one attempt with no source changes; 76.823140021 seconds; not retried |
| 6 | Pair 3, issue #4, Direct Codex | Candidate commit `aa63172e5141a92d3cb7e7866a6a377f4d1afa06`; tests, oracle, and vet passed; review did not start due to launcher CLI argument error; no publication; 53.430472092 seconds; not retried |

### Branch 1: Altruforge-assisted issue #2

- Runtime: Altruforge `926c072ab8160dd7f9b0aa5563e51291fca007be`; public base:
  `5d5d1abb01bab572684279f6c3b3a403dd5ff2c7`; policy digest:
  `sha256:651ddc1e6f2420e06fecd8fc252ff83610a782331f8ced112cd784061d7c4604`.
- Run ID: `run_7c4afdb5865f400c8125e099c5997532`.
- Command: `altruforge run SkinyFlash/altruforge-mvp15-quality-pilot
  --max-duration 300s --max-attempts 1 --json`, using the frozen Codex
  `0.171.0` PATH and an external 300-second timeout.
- Wall-clock start/end: `2026-12-21T18:54:21.825788353Z` /
  `2026-12-21T18:57:31.437125782Z`; elapsed `189.611337429` seconds.
- Persisted run status: `paused`, `selection_failed`, `attempts: 0`,
  `max_attempts: 1`, `elapsed_seconds: 184.030215318`, and a 300-second limit.
  CLI exit code was `6`: `await trusted coordinator claim result: context
  deadline exceeded`.
- Redacted machine-readable artifacts are checked in:
  [CLI report](artifacts/mvp15-run01/cli-report.json),
  [persisted status](artifacts/mvp15-run01/status.json), and
  [coordinator log](artifacts/mvp15-run01/coordinator-log-redacted.txt).
  The coordinator copy redacts the hosted runner worker UUID; no credentials
  or provider payloads are included.
- The runtime posted one protocol claim request to issue #2:
  comment `IC_kwDOWb4qts8AAAAB2EBwHQ`, body
  `/altruforge claim run_7c4afdb5865f400c8125e099c5997532 300`. This is a request,
  not a lease; no lease/state branch, worker, candidate branch, or PR was
  created. The comment was not edited or deleted. No model turn, model billing,
  or implementation attempt occurred.
- Coordinator workflow run
  [50874377831](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/actions/runs/50874377831)
  failed during action resolution with:
  `Unable to resolve action actions/setup-go@6d4fd22b20465ccc0f7354476588e8df7c9ca0e0,
  unable to find version 6d4fd22b20465ccc0f7354476588e8df7c9ca0e0`.
- No retry was made. This consumed one scheduled branch slot and
  `189.611337429 / 1,800` seconds of the series ceiling. The remaining five
  slots were not run because continuing would bypass a required lease protocol
  or repeatedly select the same unclaimed oldest issue.

### Branch 2: Direct Codex issue #2

- Base: `aaca9583cf0a5c7205972611e07b27198d92c448`; effective policy digest:
  `sha256:2357cdfe91ad1b2835a249cdd9c5ede54f6ce1c5e6a1775eb011afda6de89611`;
  coordinator runtime: `38cf41bcd80bc78757e013f2800067482c2081b7`.
- Environment: Linux/amd64, Go `go1.27.5-X:nodwarf5`, Docker `29.10.2`,
  pinned Codex CLI `0.171.0` with ChatGPT sign-in, model `gpt-6-luna`,
  reasoning `medium`, config SHA-256
  `233d44fceec9a494ec3759c1072ac88df41b1da0632d2692eab5b73e9ff1eea0`;
  `OPENAI_API_KEY` was absent.
- One Codex implementation attempt changed only
  `pilot/src/truncate_runes.go`. `go test ./... -count=1` exited 0, but the
  pilot source package has no ordinary Go test files. The independent oracle
  command `go run .altruforge/pilot/oracle/main.go` exited 1 before running an
  oracle test: `trusted selected task identity is unavailable`. The wrapper
  also did not create the immutable candidate commit that the oracle reads
  through `HEAD^..HEAD`. `go vet` and the separate independent review did not
  run. The local candidate was not committed or published and was not manually
  changed after the failed check.
- Elapsed branch budget: `51.594249600` seconds. No retry.
- Artifacts: [run summary](artifacts/mvp15-run02-direct/run-summary.json),
  [candidate patch](artifacts/mvp15-run02-direct/candidate.patch),
  [Codex final message](artifacts/mvp15-run02-direct/codex-final.txt),
  [Go test output](artifacts/mvp15-run02-direct/go-test.log), and
  [oracle failure](artifacts/mvp15-run02-direct/oracle.log).

### Branch 3: Direct Codex issue #3

- Base: `aaca9583cf0a5c7205972611e07b27198d92c448`; effective policy digest:
  `sha256:2357cdfe91ad1b2835a249cdd9c5ede54f6ce1c5e6a1775eb011afda6de89611`;
  coordinator runtime: `38cf41bcd80bc78757e013f2800067482c2081b7`.
- Environment used the frozen Linux/amd64 host, Codex CLI `0.171.0`,
  ChatGPT sign-in, model `gpt-6-luna`, and frozen config hash. The model
  invocation returned exit 0, but its two shell tool calls failed before
  execution because `bwrap` could not execute the configured internal Codex
  binary. No source was inspected or changed; no test, oracle, vet, or review
  ran.
- Elapsed branch budget: `15.284093657` seconds. No retry.
- Artifacts: [run summary](artifacts/mvp15-run03-direct/run-summary.json) and
  [redacted Codex failure](artifacts/mvp15-run03-direct/codex-failure.txt).

### Branch 4: Altruforge-assisted issue #3

- Base: `aaca9583cf0a5c7205972611e07b27198d92c448`; effective policy digest:
  `sha256:2357cdfe91ad1b2835a249cdd9c5ede54f6ce1c5e6a1775eb011afda6de89611`;
  runtime `926c072ab8160dd7f9b0aa5563e51291fca007be`. Issue #2 had
  `needs-design`; the oldest eligible issue was #3.
- Run `run_4de3e8ed9b224171ba3f2e431b27b992` selected #3 and received lease
  `lease_f4f2c9d47536480dced737a7493f1323`, generation 1. Required `tests`,
  `vet`, and independent-oracle checks passed. The coordinator registered
  immutable result commit `c3d8ff2d7c5a0bf36ca6d40b22ec0b64cc203400` and
  created Draft PR #8. The fixture's unit check passed. The run's
  `pull_request.upstream_checks` remained `unknown`, so no upstream
  oracle-selection/vet result is claimed. The PR remains open and draft, with
  no merge.
- External elapsed time: `241.296603097` seconds; persisted runtime elapsed:
  `235.193164068` seconds; one implementation attempt. No manual source edits.
- Artifacts: [run summary](artifacts/mvp15-run04-harness/run-summary.json),
  [CLI output](artifacts/mvp15-run04-harness/cli-output.json),
  [persisted status](artifacts/mvp15-run04-harness/status.json), and
  [progress log](artifacts/mvp15-run04-harness/cli-stderr.log).

### Branch 5: Altruforge-assisted issue #4

- Same frozen base, policy digest, and runtime as slot 4. Selection skipped
  published issue #3 and correctly selected issue #4.
- Run `run_528ceac986304963937407ba95b58816` received lease
  `lease_ad873cc22f7b6e4a6814f59094da6960`, generation 1. It failed with
  `finalize immutable source candidate: agent completed without source changes`;
  no source path changed and verification/publication did not occur.
- External elapsed time: `76.823140021` seconds; persisted runtime elapsed:
  `70.830247391` seconds; one implementation attempt. No retry.
- At inspection, the coordinator reservation remained active until
  `2026-12-22T03:54:06Z`. No release or lease-state edit was made; it was left
  for natural expiry. No PR was created for issue #4.
- Artifacts: [run summary](artifacts/mvp15-run05-harness/run-summary.json),
  [CLI output](artifacts/mvp15-run05-harness/cli-output.json),
  [persisted status](artifacts/mvp15-run05-harness/status.json), and
  [progress log](artifacts/mvp15-run05-harness/cli-stderr.log).

### Branch 6: Direct Codex issue #4

- The reviewed amendment in [PR #73](https://github.com/Lephiziel/altruforge/pull/73)
  was merged by ordinary squash as
  `ee2830ee51661e4067cda7c18c9c8c8aa424ee7d`. The amendment accepts config
  hash `sha256:8343b2d45c337cb5822768163623fe36441550ad704ec307d548982c9abcaf5b`
  for this slot only. The prior config snapshot is unavailable; this is not
  strict config parity with slots 2–3.
- Preflight: issue #4 remained open and `pilot-ready`; fixture base was
  `aaca9583cf0a5c7205972611e07b27198d92c448`; Codex `0.171.0` was signed in;
  model `gpt-6-luna`, reasoning `medium`, and `workspace-only` permissions
  matched the amendment. No model retry or publication was performed.
- One implementation attempt changed only `pilot/src/parse_page_range.go` and
  finalized candidate commit `aa63172e5141a92d3cb7e7866a6a377f4d1afa06`.
  `go test ./... -count=1`, the independent issue-identity-gated oracle, and
  `go vet ./...` all passed.
- The review subcommand exited 2 before starting a review: the saved launcher
  supplied `-` as a prompt together with `--commit`, which Codex CLI rejects.
  No corrected invocation was attempted, so review remains unverified. The
  candidate was not published.
- External elapsed time: `53.430472092` seconds; launcher elapsed:
  `53.406626919` seconds; one attempt; 300-second hard outer timeout. The
  approved config and exact launcher were saved before execution.
- Artifacts: [run summary](artifacts/mvp15-run06-direct/run-summary.json),
  [candidate patch](artifacts/mvp15-run06-direct/candidate.patch),
  [redacted config](artifacts/mvp15-run06-direct/config-redacted.json),
  [launcher](artifacts/mvp15-run06-direct/launcher.sh),
  [CLI final message](artifacts/mvp15-run06-direct/codex-last-message.txt),
  [test log](artifacts/mvp15-run06-direct/go-test.log),
  [oracle log](artifacts/mvp15-run06-direct/oracle.log),
  [vet log](artifacts/mvp15-run06-direct/go-vet.log), and
  [review launch error](artifacts/mvp15-run06-direct/review-stderr.txt).

### Subsequent independent verification (outside the pilot)

- After slot 6 ended, a ChatGPT reviewer (not the maintainer personally)
  independently checked Draft PR #8 and the slot-6 patch at its frozen base
  using Go `1.27.3`. For each code change, `go test`, `go vet`, and the
  independent oracle passed; no code concerns were reported. The reviewer
  separately observed that PR #8's unit check passed. The original slot-4
  `upstream_checks: unknown` value remains unchanged.
- The same reviewer reported four CLI process tests passed on Linux amd64 /
  Go `1.27.3`: deterministic quota pause/resume,
  `TestProcessAcceptanceCrashRecoveryAfterExplicitResume`,
  `TestProcessAcceptanceCrashRecoveryPreservesSelectedTaskAndClaim`, and
  `TestProcessAcceptanceStopConfirmsChildTermination`. These use controlled
  external processes; they do not prove full behavior with an active Docker
  worker.
- This later verification is not included in slot 6's elapsed time and does
  not change its result: the automatic review subcommand still did not start.
  The Codex final message saying “couldn't test” describes the model's own
  actions; the wrapper ran tests, oracle, and vet after the model turn. The
  original Codex message artifact is preserved unchanged.
- The [separate follow-up record](artifacts/mvp15-post-series-independent-review.json)
  records the ChatGPT-reviewer provenance; raw command logs for this follow-up
  were not archived. The maintainer accepted PR #8 as a pilot result, unmerged;
  the [disposition comment](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8#issuecomment-7940691653)
  records that decision. This does not publish the slot-6 candidate or establish
  a strict paired quality comparison. At that time, final MVP-15 acceptance had
  not yet been decided; see the later [maintainer acceptance record](MVP-15-maintainer-acceptance.md).

The coordinator also produced two earlier `startup_failure` runs on PR-close
events (`50864606326` and `50872798016`); those had no jobs and are not leases.
The issue-comment run above identifies the concrete cause for the original
slot-1 failure. The coordinator workflow repair was reviewed and merged as
Altruforge PR #71, and the fixture pin update was reviewed and merged as fixture
PR #7. The continuation freeze records the new common base and policy without
changing the original series ceiling or retrying any failed slot.

## Historical criterion assessment during the pilot

The statuses in this section record the assessment before the final
modified-scope maintainer decision. Current disposition is in the
[maintainer acceptance record](MVP-15-maintainer-acceptance.md).

This is a **Linux/amd64 pilot**, consistent with ADR 0005. Windows/macOS
qualification is separate experimental-platform work and is not a condition
for completing MVP-15.
Previously accepted evidence remains credited within its actual scope:

| Prior accepted evidence | What it establishes | What it does not establish for this pilot |
| --- | --- | --- |
| [MVP-13 live Linux handoff](MVP-13-live-linux.md) | One Linux/amd64 live task-to-Draft-PR run on disposable `SkinyFlash/test`, with a coordinator-recorded publication | It used another task/repository/runtime pin and is not a quality result for public issues #2–#4 or this fixture |
| [MVP-08 GitHub CAS evidence](MVP-08-github-cas.md) | Live GitHub state-ref conflict/retry and lease-engine scenarios including expiry and fencing | It explicitly did not execute the target project's issue-comment Actions workflow |
| [MVP-12 publication handoff](../tasks/MVP-12.md#implementation-handoff-2026-12-12) | Linux dedicated-repository integration deliberately lost a successful PR-create response; retry reconciled the same Draft PR and coordinator state | It does not validate this fixture's current coordinator action pins |
| [MVP-06 Codex adapter evidence](MVP-06-codex-adapter.md) | Adapter-level cancellation ordering, interruption/checkpoint behavior, and auth/quota error handling tests; separate Linux live adapter turn | It is not complete run orchestration, and it does not demonstrate a real provider quota/auth failure in this pilot |

These records count for the platform/component cases above; they do not
substitute for the preselected task-quality comparison or erase this pilot's
first failed slot.

| Criterion | Status after this attempt |
| --- | --- |
| Complete task-to-Draft-PR scenario on Linux/amd64 | **Met by previously accepted evidence.** [MVP-13](MVP-13-live-linux.md) records a completed Linux/amd64 task-to-Draft-PR run with coordinator publication. It used another task, repository, and runtime pin, so it is not a quality result for this pilot. Windows/macOS scenarios are outside this Linux pilot's scope. |
| Record versions, immutable revisions, configuration, results, limitations, and redacted artifacts | **Met for this pilot record.** Slots 1–6, scoped artifacts, the accepted final-slot config amendment, and the launcher review error are recorded. This does not imply MVP-15 acceptance. |
| Exercise stop/cancellation and crash recovery separately | **Partial.** The post-series ChatGPT-reviewer process tests passed controlled CLI stop/child termination and two crash-recovery cases on Linux amd64 / Go 1.27.3. They do not prove active Docker-worker cleanup or recovery. `stop` ends in terminal `cancelled`; only a `paused` run can be resumed. |
| Exercise quota/auth failures | **Partial, controlled evidence.** The post-series deterministic 429 CLI fixture passed quota pause/checkpoint/status/explicit-resume without a model call; adapter/orchestrator auth classifications have tests. A process-level controlled CLI auth-error case remains. No real quota exhaustion or provider quota event is required. |
| Exercise lease conflict/expiry and lost publication response | **Met for existing evidence scope.** MVP-08 records live GitHub CAS/lease conflict, expiry and fencing; MVP-12 records the live lost-publication-response reconciliation. These do not need to be repeated solely for MVP-15. |
| Evaluate the preselected bounded tasks, including failures, setup/review time, manual fixes, and later regressions | **Incomplete.** Slots 1–3 failed; slot 4 passed local checks and published PR #8; slot 5 failed without source changes; slot 6 passed tests/oracle/vet but its review subcommand did not start. No complete accepted paired comparison exists. |
| Compare with the same coding tool and similar budgets | **Incomplete.** The direct slots had different failure points, and slot 6 used the explicitly accepted new config hash. No strict quality-pair or config-parity claim is made. |
| Leave unmet release gates incomplete and obtain maintainer review of actual PRs | **Partial at the time of this assessment.** Coordinator/evidence PRs are merged; the maintainer accepted pilot Draft PR #8 as a result, unmerged. Slot 6's automatic review did not start, although later ChatGPT-reviewer tests/oracle/vet passed. MVP-15's later modified-scope acceptance is recorded separately. |

No manual source correction was made after any failed slot. Slot 2 left a local
candidate only; slot 3 changed no source. Slot 4's Draft PR #8 is the sole
published implementation. Slot 5 left its protocol claim and an expiring
lease reservation but no source candidate or PR. Slot 6 left a tested local
candidate commit only; it was not published.

## Continuation plan within the original series

The initial freeze remains historical at base
`5d5d1abb01bab572684279f6c3b3a403dd5ff2c7`, runtime
`926c072ab8160dd7f9b0aa5563e51291fca007be`, and its recorded policy digest.
Do not rewrite those identities or describe a later run as if it used them.
The coordinator and fixture pin prerequisites are now met by the merged PRs
listed below.

| Continuation input | Revision/status |
| --- | --- |
| Coordinator workflow fix | [PR #71](https://github.com/Lephiziel/altruforge/pull/71), merged as `38cf41bcd80bc78757e013f2800067482c2081b7` |
| Fixture workflow/runtime pin | [Fixture PR #7](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/7), merged as `aaca9583cf0a5c7205972611e07b27198d92c448`; both `uses` and `integration_sha` equal the PR #71 merge SHA |
| New common fixture base | `aaca9583cf0a5c7205972611e07b27198d92c448` (`main` after fixture PR #7) |
| New effective policy digest | `sha256:2357cdfe91ad1b2835a249cdd9c5ede54f6ce1c5e6a1775eb011afda6de89611`; recomputed with the pinned runtime's `manifest.Load` at the new base, empty coordinator contributor limits; the same calculation at the old base reproduced the frozen `sha256:651ddc1e…` |
| Manifest validation | `altruforge validate --path . --json` on the updated fixture — `valid: true` |
| Frozen Codex/model/config | Keep Codex `0.171.0`, ChatGPT sign-in, model `gpt-6-luna`, reasoning `medium`, and the same config hash unless a new reviewed plan explicitly supersedes this one |
| Evidence PR | [PR #72](https://github.com/Lephiziel/altruforge/pull/72), merged by ordinary squash as `af63d969d143a94b980e27adbd4dc17297d40671`; no admin or required-check bypass |
| Final-slot config amendment | [PR #73](https://github.com/Lephiziel/altruforge/pull/73), maintainer-reviewed and merged by ordinary squash as `ee2830ee51661e4067cda7c18c9c8c8aa424ee7d`; all four required checks passed; optional Windows WSL executor check failed on its 30-second Docker CLI timeout; no admin or required-check bypass |

Continue the existing series; do not create a replacement series or reset its
clock. Branch 1 remains failed on the historical base/runtime/policy recorded
above and charged `189.611337429` seconds; never retry that Altruforge-assisted
slot. Preserve original slot 2 as the first Direct Codex run for issue #2. It
used the new common fixture base and policy, so it is not revision-matched to
failed slot 1 and must not be reported as a valid paired quality comparison.
Slot 3 also used the new base and failed before changing source. Slot 4
completed and published issue #3 as Draft PR #8. Slot 5 selected issue #4 but
failed without changing source; do not retry slots 2, 3, or 5.

Historical preflight instruction for original slot 4 (completed; not a current
gate): verify that issue #2 has the manifest's excluded `needs-design` label
and that issues #3 and #4 remain open and eligible. If `needs-design` is absent,
apply that existing exclusion label before running and record the change as a
manual eligibility intervention. The manifest's `oldest_first` selection then
skips #2 and selects task #3. Do not remove or alter issue #2's acceptance
criteria, and do not fabricate a lease.

Before slot 4, issue #2 was confirmed to have `needs-design` (added by
`Lephiziel` at `2026-12-22T03:09:40Z`). Issues #3 and #4 were open,
`pilot-ready`, unassigned, and had no comments; there were no open task PRs or
`altruforge/leases` branch. The fixture manifest validated, the coordinator
workflow pins both matched `38cf41bcd80bc78757e013f2800067482c2081b7`, the
pinned runtime CLI was rebuilt from `926c072ab8160dd7f9b0aa5563e51291fca007be`
and passed `doctor --json` with Codex `0.171.0`, and the configured Docker
image digest was available as `linux/amd64`.

The completed continuation sequence is:

| Original slot | Pair/task/treatment | Continuation |
| ---: | --- | --- |
| 1 | #2 Altruforge-assisted | Already failed before model invocation on the historical base/runtime/policy; preserve result and `189.611337429` seconds; never retry |
| 2 | #2 Direct Codex | Already failed after one implementation attempt in `51.594249600` seconds; preserve result; never retry |
| 3 | #3 Direct Codex | Already failed before source inspection/change in `15.284093657` seconds; preserve result; never retry |
| 4 | #3 Altruforge-assisted | Completed once; local tests, vet, independent oracle, fixture unit, and coordinator workflow passed; upstream PR checks were unknown; Draft PR #8 was published; preserve result |
| 5 | #4 Altruforge-assisted | Failed after one attempt with no source changes in `76.823140021` seconds; lease reservation expired naturally and was not edited; never retry |
| 6 | #4 Direct Codex | Ran once under the accepted config hash; local candidate passed tests, oracle, and vet; review subcommand failed to launch due to wrapper argument syntax; no publication; preserve result; no retry |

Each started continuation branch retains its original maximum of 300 seconds.
The original series ceiling remains 1,800 seconds. Slot 1 charged
`189.611337429` seconds; slots 2–6 additionally charged
`51.594249600`, `15.284093657`, `241.296603097`, `76.823140021`, and
`53.430472092` seconds. Total charged time is `628.039895896` seconds, leaving
`1,171.960104104` seconds unused. The sixth slot retained its original
300-second cap, but there are no remaining slots or retries authorized; the
unused balance cannot be spent on another attempt or task. Failed slots 2, 3,
and 5 were not repeated. After slots 4 and 5, the observed Codex config hash is
`sha256:8343b2d45c337cb5822768163623fe36441550ad704ec307d548982c9abcaf5b`,
not the frozen `sha256:233d44fceec9a494ec3759c1072ac88df41b1da0632d2692eab5b73e9ff1eea0`.
The observed model, reasoning level, and `workspace-only` profile still match;
the current config also has trusted project entries for the two Altruforge
workspaces. No snapshot exists to reconstruct the old config, and no config
file was edited. The merged plan amendment accepted the new hash for slot 6
only. Because earlier Direct
Codex slots failed before independent evaluation and slot 5 changed no source,
no strict quality-pair or config-parity claim will be made. The final direct run
passed the frozen issue identity as `ALTRUFORGE_TASK_ID` and finalized the
single-file candidate as a local commit before invoking the oracle; this was
test context, not a fabricated lease. Do not edit lease state or use slot 5's
expired reservation as a reason to retry.
