# MVP-15 Linux-first evidence mapping and retrospective quality audit

## Scope and status

This is a bounded evidence audit under [ADR 0005](../adr/0005-linux-amd64-first-release.md).
Linux amd64 is the first-release route. Windows, macOS, and Linux arm64 remain
experimental; their runtime qualification is separate and does not block this
Linux MVP-15 work.

This mapping separates recorded results from missing observations and makes no
claim that a README-marker fixture measures source-code quality. The maintainer
subsequently accepted MVP-15 with a modified Linux amd64 evidence-pilot scope;
the decision and its explicit exceptions are in the
[maintainer acceptance record](MVP-15-maintainer-acceptance.md). The accepted
task status does not establish statistical or comparative-quality evidence.

## Existing evidence by acceptance criterion

| MVP-15 criterion | Existing evidence | Assessment and exact gap |
| --- | --- | --- |
| Linux task-to-Draft-PR | [MVP-13 live Linux record](MVP-13-live-linux.md): `run_b0de8cdafb6c47babbd6a7743ac66e06`, PR #6; and this pilot's slot 4, issue #3, result `c3d8ff2d7c5a0bf36ca6d40b22ec0b64cc203400`, [Draft PR #8](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8). | One source-code task (#3) completed on Linux/amd64, passed local tests, vet and independent oracle, and reached coordinator-registered Draft PR #8. Its original `upstream_checks` remains `unknown`; a later ChatGPT-reviewer observation says the unit check passed, recorded separately below. Maintainer disposition is accepted for the pilot result, unmerged. Under ADR 0005, Linux amd64 is the MVP-15 platform route; other platform qualification is separate and does not block this criterion. MVP-13 remains a separate README-marker task. |
| Versions, revisions, configuration, results, limitations, artifacts | The six-slot record and artifacts are in [MVP-15 pilot plan](MVP-15-linux-pilot-plan.md) and its run directories. [PR #74](https://github.com/Lephiziel/altruforge/pull/74) merged as `1f30740a1b2b3999f15651bcb81f69523c6b0ec2`. | Met for the six-slot record: immutable bases/results, accepted slot-6 config hash, redacted config, launcher, checks, and outcomes are recorded. Total slot time is recorded, but separate setup/review phase durations are unavailable and are not inferred. |
| Stop/cancellation | [MVP-01](MVP-01-boundary.md) records temporary provider/app-server interruption probes. The [post-series reviewer record](artifacts/mvp15-post-series-independent-review.json) covers the earlier controlled CLI child-process test. The new [real-Docker stop record](artifacts/mvp15-runtime-acceptance/stop-active-docker-worker.json) and opt-in test `TestMVP15DockerStopTerminatesActiveWorker` exercise the composed CLI/SQLite/Docker route. | Passed on Linux amd64, Go `1.27.5`, Docker Engine `29.10.2`: `stop` during a running labelled Docker worker persisted terminal `cancelled`, observed its shell and child `sleep` process with `docker top`, then confirmed no owned worker container remained. A subsequent CLI `resume` was rejected with exit 2. The Codex app-server and GitHub coordinator are controlled fixtures; no model call or publication occurred. |
| Crash recovery and resume | [MVP-10](../tasks/MVP-10.md) records SQLite-backed orchestration tests. The new [real-Docker crash/recovery record](artifacts/mvp15-runtime-acceptance/crash-recovery-active-docker-worker.json) and opt-in test `TestMVP15DockerCrashRecoveryAndExplicitResume` exercise the composed CLI/SQLite/Docker path. | Passed on Linux amd64, Go `1.27.5`, Docker Engine `29.10.2`: abrupt CLI termination left the active worker running and the durable run in `verifying`; the next CLI invocation recovered it from `verifying` to `paused`, removed the stale owned container before starting resumed verification, and explicitly resumed the same run. The selected task, base, policy digest, executor image digest, and single lease/selection effect were preserved; no publication intent or concurrent duplicate worker was observed. The controlled reviewer blocked final publication. |
| Authentication and quota failures | [MVP-06](MVP-06-codex-adapter.md) and [MVP-10](../tasks/MVP-10.md) contain controlled adapter/orchestrator cases. The earlier quota CLI case is in the [reviewer follow-up record](artifacts/mvp15-post-series-independent-review.json). The new [controlled CLI authentication record](artifacts/mvp15-runtime-acceptance/controlled-auth-rejection-cli.json) and test `TestMVP15ControlledAuthenticationRejectionThroughCLI` exercise the full command path. | Passed with a controlled Codex app-server `401 unauthorized` fixture and no model call: the CLI returned blocked, retained the task/checkpoint and pinned identities, emitted no credential marker, started no worker, and created no publication intent. Only the Codex provider adapter is available on this route; no billing fallback is configured or invoked. Quota pause/resume remains controlled fixture evidence, not a real quota response. Real quota exhaustion is not required and must not be awaited or induced. |
| Lease/CAS conflict and expiry | [MVP-08 live GitHub CAS/lease evidence](MVP-08-github-cas.md) records a real non-forced-ref conflict/retry, idempotent claims, expiry/reconciliation, generation fencing and revocation. Protocol fixtures cover related failure cases. | Met for the recorded coordinator/CAS scope. The six-slot pilot also exercised coordinator-issued leases in slots 4–5. Do not repeat this scenario solely for MVP-15. It does not by itself prove full runtime cancellation/recovery. |
| Lost publication response | [MVP-12 handoff](../tasks/MVP-12.md) records a dedicated live Linux integration that discarded a successful PR-create response; retry reconciled the same Draft PR #5 and coordinator state registered it once. | Met for the recorded publication-reconciliation scope. Do not repeat the lost-response scenario solely for MVP-15. It does not establish general task quality or cross-platform runtime behavior. |
| Bounded task-quality evaluation | The prospective six-slot issue #2–#4 series and results table are in [MVP-15 pilot plan](MVP-15-linux-pilot-plan.md). Slot 4 produced PR #8; slot 6 produced local candidate `aa63172e5141a92d3cb7e7866a6a377f4d1afa06`. | Accepted as a bounded pilot record with explicit exceptions, not as evidence of general or comparative quality. All six outcomes and failures are recorded. Slot 6's wrapper tests/oracle/vet passed, but its automatic review did not start because of launcher argument syntax. Separate setup/review phase times and a predeclared later-regression observation are **unknown / not collected**. PR #8 remains unmerged and the slot-6 candidate unpublished. |
| Same-tool, similar-budget comparison | The six-slot series used three task pairs with one 300-second cap per slot; the slot-6 config amendment and actual outcomes are recorded in the pilot plan. | **Not established; accepted exception.** Slot 2 was revision-mismatched with slot 1 and never reached its oracle; slot 3 failed before source inspection while slot 4 passed; slot 5 made no source change while slot 6 passed checks under an explicitly accepted different config hash and had no automatic review. Do not claim a strict pair, config parity, statistical significance or comparative quality. |
| Unmet release gates and actual PR review | See the [maintainer acceptance record](MVP-15-maintainer-acceptance.md) and [release checklist](../release-readiness.md). | The task is accepted with modified scope; all release-readiness checkboxes remain open. Draft PR #8 is accepted as a pilot result, unmerged. The MVP-15 closure does not certify release readiness or promote experimental platforms. |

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
The [separate follow-up record](artifacts/mvp15-post-series-independent-review.json)
states that raw command logs were not archived and does not infer a host
platform.

The three follow-on technical scenarios were run separately from the six-slot
series with the opt-in [Linux amd64 Docker acceptance script](../../scripts/mvp15_runtime_acceptance.sh).
Raw command output, durable SQLite state summaries, and worker-process/container
observations are archived under
[`artifacts/mvp15-runtime-acceptance/`](artifacts/mvp15-runtime-acceptance/).
The later [PR #76](https://github.com/Lephiziel/altruforge/pull/76), merged at
`90d2da5490ddc9a6ac621700ace57db690116f00`, fixes the stop owner-handoff path
so run A's remaining workers are cleaned before confirmation while run B's
resources remain protected. It also orders and checks the process fixture's
PID/readiness markers. These implementation and regression checks are credited
separately from pilot slots and do not alter their results or budget.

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

## Explicit exceptions retained in final acceptance

This is a closure checklist, not authorization to retry any of the six slots or
spend their unused budget:

- The three technical lifecycle/auth scenarios above passed on the supported
  Linux amd64 route; do not conflate terminal `cancelled` with crash recovery.
  `resume` remains valid only from `paused`.
- The maintainer has accepted Draft PR #8 as a pilot result, unmerged. Preserve
  its original `upstream_checks: unknown`; record the later unit-pass
  observation separately and do not rewrite the historical field.
- Historical phase-separated setup/review durations and later regression
  observations were not collected. They remain unknown; do not reconstruct or
  invent them.
- Strict paired comparison was not established. Any prospective comparison is
  tracked separately in [Issue #77](https://github.com/Lephiziel/altruforge/issues/77);
  it needs a maintainer-approved plan and explicit budget before any new run.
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
- Draft PR #8 is accepted as a pilot result, unmerged; its historical upstream
  check result remains `unknown`, with the later unit-pass observation separate.
  The three additional scenarios and PR #76 close the mapped lifecycle/auth
  evidence gaps but do not resolve strict pairing or missing historical
  setup/review/regression observations.
- Final task disposition: accepted with modified scope on 2026-12-22. See the
  [maintainer acceptance record](MVP-15-maintainer-acceptance.md). Release
  readiness remains open.
