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
| Linux task-to-Draft-PR | [MVP-13 live Linux record](MVP-13-live-linux.md): `run_b0de8cdafb6c47babbd6a7743ac66e06`, exit 0, PR #6, exact base/result and policy identities | Met for one disposable `README.md` marker task only. The required check is `go version`; upstream PR checks were `unknown`. Not a source-quality or release-wide claim. |
| Versions, revisions, configuration, results, limitations, artifacts | MVP-13 records Linux/Go/Git/gh/Codex/Docker versions, commit, configuration, run, PR and limitations. [MVP-12 handoff](../tasks/MVP-12.md) records the live lost-response run and PR #5. [MVP-14 packaging](MVP-14-packaging.md) records package revisions and hashes. | Partial: records are distributed across task handoffs and include historical tool versions. A single immutable Linux release-route evidence bundle and public redacted run artifacts are still missing. |
| Cancellation/recovery, quota/auth, lease conflict/expiry, lost publication response | MVP-10 records local lifecycle, cancellation and recovery tests. MVP-12 records the live lost-response retry. MVP-08 records a live GitHub CAS/lease scenario and protocol fixtures. Codex and orchestration tests cover explicit auth/quota classifications. | Partial. The lost-response and lease/CAS observations exist, but no complete Linux task run has been interrupted and recovered end to end. No real provider quota rejection was observed; fixtures do not substitute for one. |
| Bounded task-quality evaluation | The three-task retrospective audit below uses merged implementation PRs #46, #48 and #50 and their task acceptance/test records. | Not met as a prospective harness evaluation. The tasks were completed before this audit was selected, and the evidence lacks consistent setup/review time, manual-fix counts and a matched same-tool/budget control. |
| Same-tool, similar-budget comparison | No contemporaneous comparison dataset found in the cited records. | Not met. Do not infer a comparison from one model-reviewed README fixture or retrospective PR history. |
| Unmet release gates and actual PR review | [Release readiness](../release-readiness.md) remains unchecked. PRs #6/#7 are Draft fixture outputs; upstream checks and human disposition are not established by this audit. | Not met. Keep the release checklist and human-review requirement open. |

## Current Linux execution readiness

Read-only checks on the Linux/amd64 workbench on 2026-12-21 returned:

| Check | Result |
| --- | --- |
| `go version` | `go1.27.5-X:nodwarf5 linux/amd64` |
| `docker version --format '{{.Client.Version}}\|{{.Server.Version}}'` | `29.10.2\|29.10.2` |
| `codex --version` | `codex-cli 0.178.0` |
| `codex login status` | Logged in using ChatGPT |

These are availability checks only; no model turn or Docker worker was started.
They do not authorize a new quality run. The two remaining issues in the
disposable `SkinyFlash/test` fixture are README-marker publication fixtures
already represented by PRs #6/#7, not distinct source-quality tasks. The
Altruforge manifest remains disabled for self-hosting. A prospective quality
pilot therefore still needs an explicitly opted-in, maintainer-owned fixture
and task set; no issue or policy was created or changed for this audit.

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

## Next bounded evaluation

Do not rerun issues #1/#4 or treat PRs #5–7 as source-quality tasks. Before any
prospective comparison, obtain a maintainer-approved opted-in Linux fixture
with at least three distinct, bounded source tasks, independent acceptance
checks, room under the project lease/open-PR limits, and a frozen provider
budget. Record tool/model and versions, start/end timestamps, setup and review
time, retries, manual edits, failed criteria, PR review findings, and a
predeclared later-regression window for both harness and same-tool baseline.
Never fabricate missing historical timings or use provider quota exhaustion as
a planned test input.

## Validation and review

- Read-only GitHub review/check inspection was performed on 2026-12-21.
- Exact task evidence and results are linked above; no new model turn, lease,
  publication, or release was started for this audit.
- Maintainer review of this evidence map and the actual contribution PRs
  remains required.
