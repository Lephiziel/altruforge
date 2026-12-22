# MVP-15 maintainer acceptance with modified scope

## Decision

On 2026-12-22, the maintainer accepted MVP-15 as a bounded Linux amd64
evidence pilot with the scope and exceptions below. This is task acceptance
with changed scope, not a finding that the original cross-platform and
comparative-quality criteria were all demonstrated. The decision closes MVP-15
Issue [#17](https://github.com/Lephiziel/altruforge/issues/17) after this record
is merged.

The accepted platform scope follows
[ADR 0005](../adr/0005-linux-amd64-first-release.md): Linux amd64 is the first
release route. Windows, macOS, and Linux arm64 remain experimental and their
full runtime qualification is not claimed by this task acceptance.

## Accepted evidence

| Area | Accepted evidence and bounded claim |
| --- | --- |
| Linux task-to-Draft-PR | The accepted MVP-13 record contains the Linux amd64 run `run_b0de8cdafb6c47babbd6a7743ac66e06`, exit 0, and coordinator-registered Draft PR #6. In the six-slot source-code pilot, slot 4 completed issue #3 at immutable result `c3d8ff2d7c5a0bf36ca6d40b22ec0b64cc203400` and published [Draft PR #8](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8). |
| Six-slot series and artifacts | Slots 1–6, failures, immutable revisions, accepted slot-6 configuration amendment, redacted artifacts, and the original budget are preserved in the [pilot plan](MVP-15-linux-pilot-plan.md) and its artifact directories. The original total is **`628.039895896 / 1,800` seconds**, with `1,171.960104104` seconds unused. All six slots are complete; no failed slot was repeated and no remaining budget is authorized for another attempt. |
| Lifecycle, authentication, and coordination | The [Linux evidence map](MVP-15-linux-mapping.md) credits the existing cancellation/recovery and quota/auth evidence, the separately recorded Linux Docker-worker and controlled authentication scenarios, MVP-08 lease/CAS conflict and expiry evidence, and MVP-12 lost-publication-response reconciliation. Altruforge [PR #76](https://github.com/Lephiziel/altruforge/pull/76) added the stop owner-handoff cleanup regression and fixed the app-server process-test readiness-marker race. It merged at `90d2da5490ddc9a6ac621700ace57db690116f00`; its four required Markdown and Ubuntu/macOS/Windows application checks passed. This is implementation/lifecycle evidence, not a new pilot slot. |
| Pilot result disposition | Draft PR #8 is accepted as a pilot result, **open and unmerged**. Preserve its original `upstream_checks: unknown`. The later unit-pass observation by a ChatGPT reviewer remains separately attributed and does not rewrite that historical field. See the [maintainer disposition comment](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8#issuecomment-7940691653) and [post-series review artifact](artifacts/mvp15-post-series-independent-review.json). |

## Explicit exceptions and unknown data

The following are accepted exceptions to the original quality-comparison
criteria. They are not zero-valued measurements and must not be reconstructed
or described as passing:

- **Strict paired comparison: not established.** The pilot outcomes do not
  support a matched same-tool/same-budget quality comparison or a statistical
  claim. The first direct slot used a revision-mismatched base and failed before
  its oracle; other slots failed at different points; slot 6 used an explicitly
  accepted different configuration hash.
- **Historical setup and review phase timings: unknown / not collected.**
  Only the recorded per-slot elapsed values and series total are evidence.
  Separate setup, implementation, checks, and review durations were not
  consistently captured.
- **Later regression observation: unknown / not collected.** No predeclared
  regression window and follow-up observation exist for the pilot results.
- Slot 6's automatic review did not start because of the recorded launcher
  argument error. Later independent checks do not change that slot outcome.
- A later unit-pass observation for PR #8 does not change the original
  `upstream_checks: unknown` field.

No values are imputed for these gaps. The pilot is accepted as an honest,
bounded evidence record, not as proof that Altruforge outperforms direct Codex
or that it generally produces useful contributions.

## Follow-up and release boundary

The separate prospective comparison is tracked by
[Issue #77](https://github.com/Lephiziel/altruforge/issues/77). It requires
pre-approved bounded tasks and acceptance oracles, identical frozen conditions,
saved redacted configuration, separated setup/implementation/check/review
timings, and a declared regression window. This acceptance authorizes no new
model run, provider spend, API billing, retry, or publication. Any new execution
requires a separate maintainer-approved plan and explicit budget.

All unchecked items in [release readiness](../release-readiness.md) remain
unchecked. This task acceptance does not certify Windows/macOS/Linux arm64
runtime support, enable self-hosting, authorize a public release, or merge
pilot PR #8.

## Evidence references

- [MVP-15 Linux-first evidence mapping](MVP-15-linux-mapping.md)
- [MVP-15 six-slot pilot plan and preserved results](MVP-15-linux-pilot-plan.md)
- [Post-series independent verification and PR #8 disposition](artifacts/mvp15-post-series-independent-review.json)
- [Real-Docker lifecycle and controlled-auth artifact directory](artifacts/mvp15-runtime-acceptance/)
- [Merged lifecycle regression and marker-order fix, PR #76](https://github.com/Lephiziel/altruforge/pull/76) at merge commit `90d2da5490ddc9a6ac621700ace57db690116f00`
