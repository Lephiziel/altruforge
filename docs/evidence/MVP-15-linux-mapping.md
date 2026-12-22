# MVP-15 Linux-first evidence mapping and retrospective quality audit

## Scope and status

This is a bounded evidence audit under [ADR 0005](../adr/0005-linux-amd64-first-release.md).
Linux amd64 is the first-release route. Windows, macOS, and Linux arm64 remain
experimental; their runtime qualification is separate and does not block this
Linux MVP-15 work.

The audit does not complete MVP-15 or establish statistical evidence. It
separates recorded results from missing observations and makes no claim that a
README-marker fixture measures source-code quality.

## Existing evidence by acceptance criterion

| MVP-15 criterion | Existing evidence | Assessment and exact gap |
| --- | --- | --- |
| Linux task-to-Draft-PR | [MVP-13 live Linux record](MVP-13-live-linux.md): `run_b0de8cdafb6c47babbd6a7743ac66e06`, PR #6; and this pilot's slot 4, issue #3, result `c3d8ff2d7c5a0bf36ca6d40b22ec0b64cc203400`, [Draft PR #8](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8). | One source-code task (#3) completed on Linux/amd64, passed local tests, vet and independent oracle, and reached coordinator-registered Draft PR #8. Its original `upstream_checks` remains `unknown`; a later ChatGPT-reviewer observation says the unit check passed, recorded separately below. Maintainer disposition is accepted for the pilot result, unmerged. Under ADR 0005, Linux amd64 is the MVP-15 platform route; other platform qualification is separate and does not block this criterion. MVP-13 remains a separate README-marker task. |
| Versions, revisions, configuration, results, limitations, artifacts | The six-slot record and artifacts are in [MVP-15 pilot plan](MVP-15-linux-pilot-plan.md) and its run directories. [PR #74](https://github.com/Lephiziel/altruforge/pull/74) merged as `1f30740a1b2b3999f15651bcb81f69523c6b0ec2`. | Met for the six-slot record: immutable bases/results, accepted slot-6 config hash, redacted config, launcher, checks, and outcomes are recorded. Total slot time is recorded, but separate setup/review phase durations are unavailable and are not inferred. |
| Stop/cancellation | [MVP-01](MVP-01-boundary.md) has temporary Linux/Windows app-server interruption probes. The [ChatGPT-reviewer follow-up record](artifacts/mvp15-post-series-independent-review.json) also reports a pass for `TestProcessAcceptanceStopConfirmsChildTermination` on Linux amd64 / Go 1.27.3. | The controlled CLI process test verifies stop reaches terminal `cancelled`, confirms child termination, and observes the child PID gone. It is not proof that an active Docker worker/container and all descendants are cleaned up in the composed runtime. Stop is terminal: a cancelled run is not resumable. Remaining observation is active Docker-worker stop/cleanup through the wired runtime; do not combine this with resume. |
| Crash recovery and resume | [MVP-10](../tasks/MVP-10.md) records SQLite-backed recovery and same-task explicit-resume tests. The [ChatGPT-reviewer follow-up record](artifacts/mvp15-post-series-independent-review.json) reports passes for `TestProcessAcceptanceCrashRecoveryAfterExplicitResume` and `TestProcessAcceptanceCrashRecoveryPreservesSelectedTaskAndClaim` on Linux amd64 / Go 1.27.3. | The two controlled CLI process scenarios cover abrupt process loss, durable recovery and preservation of selected task/claim. Resume is only valid from `paused`; recovery and resume are distinct transitions. Remaining observation is recovery of a run with an active Docker worker, including durable transition to a resumable state and current lease/base/policy/provider/executor validation before explicit same-task resume, with no reselection or duplicate work/publication. No evidence here says `cancelled` can resume. |
| Authentication and quota failures | [MVP-06](MVP-06-codex-adapter.md) covers controlled fail-closed auth/quota classifications in adapter tests; [MVP-10](../tasks/MVP-10.md) covers controlled blocked auth classification in orchestration tests. The [ChatGPT-reviewer follow-up record](artifacts/mvp15-post-series-independent-review.json) reports a pass for `TestProcessAcceptanceQuotaPauseAndExplicitResume` with a deterministic 429 Codex fixture and no model call. | Controlled quota pause/checkpoint/status/explicit-resume CLI composition is evidenced; it is not a real provider quota event. A process-level controlled auth rejection through the CLI remains uncovered. Add a no-model controlled auth-error fixture and verify a clear blocked result, retained task/checkpoint, no successful verification/publication, no credential leakage and no API-billing fallback. A real quota event is not required; do not deliberately exhaust or wait for one. |
| Lease/CAS conflict and expiry | [MVP-08 live GitHub CAS/lease evidence](MVP-08-github-cas.md) records a real non-forced-ref conflict/retry, idempotent claims, expiry/reconciliation, generation fencing and revocation. Protocol fixtures cover related failure cases. | Met for the recorded coordinator/CAS scope. The six-slot pilot also exercised coordinator-issued leases in slots 4–5. Do not repeat this scenario solely for MVP-15. It does not by itself prove full runtime cancellation/recovery. |
| Lost publication response | [MVP-12 handoff](../tasks/MVP-12.md) records a dedicated live Linux integration that discarded a successful PR-create response; retry reconciled the same Draft PR #5 and coordinator state registered it once. | Met for the recorded publication-reconciliation scope. Do not repeat the lost-response scenario solely for MVP-15. It does not establish general task quality or cross-platform runtime behavior. |
| Bounded task-quality evaluation | The prospective six-slot issue #2–#4 series and results table are in [MVP-15 pilot plan](MVP-15-linux-pilot-plan.md). Slot 4 produced PR #8; slot 6 produced local candidate `aa63172e5141a92d3cb7e7866a6a377f4d1afa06`. | The scheduled series is complete and all failures are recorded. Slot 6's wrapper tests/oracle/vet passed, but its automatic review did not start because of launcher argument syntax. No manual source correction is recorded. Separate setup/review phase times and a predeclared later-regression observation are absent; PR #8 is unmerged and the slot-6 candidate is unpublished, so no later regression result is available. |
| Same-tool, similar-budget comparison | The six-slot series used three task pairs with one 300-second cap per slot; the slot-6 config amendment and actual outcomes are recorded in the pilot plan. | Not established. Slot 2 was revision-mismatched with slot 1 and never reached its oracle; slot 3 failed before source inspection while slot 4 passed; slot 5 made no source change while slot 6 passed checks under an explicitly accepted different config hash and had no automatic review. Do not claim a strict pair, config parity, statistical significance or comparative quality. |
| Unmet release gates and actual PR review | The release checklist remains unchecked. Evidence update PR #74 was reviewed and merged; the maintainer disposition of pilot PR #8 is accepted for the pilot result, unmerged. | The MVP-15 task remains incomplete. Remaining gaps are active Docker-worker stop/cleanup, active-worker crash recovery and explicit resume, and a controlled process-level auth-error path. |

## Historical Linux execution readiness snapshot

Read-only checks on the Linux/amd64 workbench on 2026-12-21 returned:

| Check | Result |
| --- | --- |
| `go version` | `go1.27.5-X:nodwarf5 linux/amd64` |
| `docker version --format '{{.Client.Version}}\|{{.Server.Version}}'` | `29.10.2\|29.10.2` |
| `codex --version` | `codex-cli 0.178.0` |
| `codex login status` | Logged in using ChatGPT |

These were availability checks only; no model turn or Docker worker was started
as part of that snapshot. The subsequent three-task pilot is recorded below.
The Altruforge manifest remains disabled for self-hosting. No further model
attempt is authorized by this record; any future experiment requires its own
maintainer-approved fixture, task set, and budget.

## Completed six-slot pilot and separate follow-up review

The six-slot run outcomes, timings, config amendment and artifacts are recorded
in the [pilot plan](MVP-15-linux-pilot-plan.md). The measured total is
`628.039895896 / 1,800` seconds; `1,171.960104104` seconds remain unused. This
completed series does not satisfy all MVP-15 acceptance criteria.

After the series, a ChatGPT reviewer (not the maintainer personally) ran
`go test`, `go vet`, and the independent oracle using Go `1.27.3` against both
PR #8 and the slot-6 patch at its frozen base. All checks passed and no code
concerns were reported. The reviewer also passed four controlled CLI process
tests on Linux amd64 / Go `1.27.3`: quota pause/resume, two crash-recovery
scenarios, and stop/child termination. These use controlled external processes
and do not prove active Docker-worker behavior. This follow-up is separate
from slot 6: it does not change the recorded outcome that the slot-6 automatic
review subcommand failed to start.
The preserved Codex final-message artifact says the model itself did not test;
the wrapper ran the tests/oracle/vet after the model turn. The source artifact
is unchanged. The maintainer accepted PR #8 as a pilot result, unmerged; the
disposition is recorded in the [follow-up artifact](artifacts/mvp15-post-series-independent-review.json).
The [maintainer-reported verification record](artifacts/mvp15-post-series-independent-review.json)
states that raw command logs were not archived and does not infer a host
platform.

## Retrospective bounded task set

The following finite set was selected for this evidence audit, not before the
original work. It is a retrospective reviewability/correctness sample, not a
prospective benchmark of harness contributions.

| Task | Immutable reviewed result | Acceptance and quality evidence | What cannot be concluded |
| --- | --- | --- | --- |
| MVP-10, issue #12, [PR #46](https://github.com/Lephiziel/altruforge/pull/46) | `c0725779e4bf8a3ca1a53755d8dbb361472b3b27` | Merged. Handoff records bounded lifecycle, cancellation, recovery, resume, stale-identity and failure tests; Linux full-suite, race and vet checks passed. Maintainer review comments were recorded before merge. | No live provider/task-to-PR orchestration was run for this implementation task. Time, manual-fix count and a matched baseline were not recorded. |
| MVP-12, issue #14, [PR #48](https://github.com/Lephiziel/altruforge/pull/48) | `f6aa04ee5e5701c95c834fbc2f77fc82d3235d28` | Merged. Handoff records replay/concurrency/recovery tests and the dedicated live lost-response scenario. The first successful PR-create response was deliberately discarded; retry found the same PR #5 and coordinator state recorded it once. Maintainer review comments and follow-up fixes were recorded. | PR #5 is a publication protocol fixture whose source change is a README marker; it is not evidence that the harness produced useful source work. Time and matched-baseline data are absent. |
| MVP-14, issue #16, [PR #50](https://github.com/Lephiziel/altruforge/pull/50) | `2deb1a3109d932609d75f6846d505b436a4b2e7a` | Merged. Hosted package jobs passed five targets; native install smoke passed on Linux amd64, macOS arm64 and Windows amd64. Checksums and provenance were recorded; publication remained correctly blocked. Maintainer review comments were recorded. | Packaging quality does not measure contribution quality. Cross-compiled targets were not executed, and no public release was published. |

### Preliminary assessment

These records show reviewable engineering work with explicit acceptance
criteria, real regression tests, maintainer feedback, and one real
publication-loss recovery. MVP-10 and MVP-12 have particularly strong failure
and lifecycle test evidence; MVP-14 has concrete native packaging evidence.
This is qualitative evidence about the records, not a score or a claim that
the tool is generally correct.

All three PRs are merged, and GitHub records maintainer `COMMENTED` reviews;
the review endpoint does not show formal `APPROVED` states for these PRs.
The task handoffs do not consistently record setup time, review time, manual
fixes, or later regression windows. No same-tool/same-budget comparison can be
computed. These gaps keep the quality-evaluation criterion open.

## Remaining acceptance work

This is a closure checklist, not authorization to retry any of the six slots or
spend their unused budget:

- Stop and cancellation are separate from recovery: in a wired runtime with an
  active Docker worker, verify `stop` persists terminal `cancelled` and confirms
  worker/container/child cleanup. Do not resume this run.
- For crash recovery, terminate the CLI/runtime without a stop request while a
  Docker worker is active; restart and verify durable recovery into a
  resumable state. Then separately exercise explicit `resume` from `paused`
  only, validating the same selected task and current lease/base/policy/
  provider/executor identities, with no reselection or duplicate worker or
  publication.
- For auth, add a controlled provider-auth error to the CLI process fixture;
  invoke no model and verify a clear blocked result, retained task/checkpoint,
  no publication, no credential leakage, and no billing fallback. The
  controlled CLI 429 pause/checkpoint/explicit-resume test already passed; no
  additional quota phase or real quota event is required by this matrix.
- The maintainer has accepted Draft PR #8 as a pilot result, unmerged. Preserve
  its original `upstream_checks: unknown`; record the later unit-pass
  observation separately and do not rewrite the historical field.
- Record phase-separated setup/review durations and a predeclared later
  regression window in any separately authorized contribution evaluation.
  Historical phase timings and regression observations not captured by this
  pilot remain unknown; do not reconstruct or invent them.
The six-slot series is closed. Any additional live work is a separate,
explicitly budgeted maintainer decision; lease/CAS and lost-publication-response
scenarios already evidenced by MVP-08 and MVP-12 do not need to be repeated
solely for this task.

## Validation and review

- The six-slot run and post-series independent check are recorded separately
  above; the follow-up Go `1.27.3` checks are not part of slot 6's budget or
  automatic-review result.
- Evidence update PR #74 was maintainer-reviewed and merged as
  `1f30740a1b2b3999f15651bcb81f69523c6b0ec2`.
- Draft PR #8 is ready for maintainer decision; its upstream check result was
  `unknown` in the pilot report. MVP-15 and release-readiness gates remain open.
