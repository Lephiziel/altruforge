# MVP-15 Record real end-to-end and contribution-quality evidence

Status: accepted with modified scope by the maintainer on 2026-12-22. This closes the bounded Linux amd64 evidence-pilot task only; it does not close release gates or establish comparative contribution quality. See the [maintainer acceptance record](../evidence/MVP-15-maintainer-acceptance.md).
Dependencies: [MVP-11](MVP-11.md), [MVP-12](MVP-12.md), [MVP-13](MVP-13.md), [MVP-14](MVP-14.md)

## Outcome

Demonstrate the first Linux amd64 MVP and measure whether the harness creates reviewable useful work. [ADR 0005](../adr/0005-linux-amd64-first-release.md) defers Windows/macOS and Linux arm64 runtime qualification; unavailable hosts for those targets are not blockers for this task.

## Read first

- [docs/testing.md](../../docs/testing.md)
- [docs/evidence/README.md](../../docs/evidence/README.md)
- [docs/release-readiness.md](../../docs/release-readiness.md)

## Accepted criteria under the modified scope

- [x] Record the Linux amd64 task-to-Draft-PR evidence, including the accepted MVP-13 handoff and source-code pilot slot 4. Windows, macOS, and Linux arm64 full task-to-PR scenarios are outside this first-release task scope under ADR 0005 and remain unqualified.
- [x] Preserve the completed six-slot series, all failures, immutable revisions, configuration, artifacts, and exact elapsed values. The recorded total remains `628.039895896 / 1,800` seconds; there were no retries.
- [x] Map cancellation/recovery, quota/auth, lease conflict/expiry, and lost-publication-response evidence to its actual scenario and provenance. Include lifecycle fixes from PR #76, merged at `90d2da5490ddc9a6ac621700ace57db690116f00`.
- [x] Accept Draft PR #8 as a pilot result, unmerged, while preserving the original `upstream_checks: unknown`.
- [x] Keep unestablished comparisons and uncollected data explicitly unknown: strict paired comparison was not established; historical setup/review phase timings and the later-regression observation were not collected.
- [x] Leave every unmet release-readiness item unchecked. This acceptance is not a release approval.

The strict comparison, historical phase timings, and regression-window
observations are accepted exceptions to this task's changed scope, not
measurements or successful results. The separate prospective evaluation is
tracked in [Issue #77](https://github.com/Lephiziel/altruforge/issues/77); new
runs require a separate approved plan and budget.

## Out of scope

Using unsuspecting upstream projects as test targets and fabricated benchmark/demo results.

## Required handoff

Reviewed public evidence records, honest task outcomes, and a release-gate assessment.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Evidence and retained boundaries

- [Linux-first evidence mapping and retrospective quality audit](../evidence/MVP-15-linux-mapping.md) maps each criterion to evidence and explicitly records its exceptions. It reuses accepted MVP-12 lost-publication-response and MVP-13 Linux evidence instead of repeating them solely because a dependency was squash-merged.
- [Linux runtime acceptance records](../evidence/artifacts/mvp15-runtime-acceptance/) capture the opt-in real-Docker stop/crash-recovery scenarios and controlled CLI authentication rejection. Re-run only with `scripts/mvp15_runtime_acceptance.sh` on Linux amd64 with an available Docker Engine; these fixtures make no model calls and do not close the contribution-quality or release gates.
- [Linux contribution-quality pilot plan](../evidence/MVP-15-linux-pilot-plan.md) preserves the frozen design, all six results, and the original series ceiling. The completed series must not be repeated.
- The historical six-slot task set, acceptance checks, configuration, budgets, unsuccessful attempts, and manual interventions remain in the pilot plan. Its strict comparison and phase-separated setup/review measurements were not established; do not infer patch quality from a README-marker fixture or a `go version` check.
- Identify controlled failure fixtures explicitly; never relabel them as live platform evidence. The mapped cancellation/recovery, quota/auth, lease, and publication evidence is scoped in the evidence map.
- No additional Linux work is authorized under this task. Any new experiment requires a separate maintainer-approved plan and explicit budget; do not require unavailable Windows/macOS hosts for Linux first-release evidence.
- Windows/macOS and Linux arm64 must pass their own full runtime qualification before being promoted from experimental. Keep those gaps visible without adding them back as Linux task blockers.

This modified-scope acceptance closes MVP-15's evidence-pilot task status only. It does not establish a strict paired quality comparison, complete the prospective quality evaluation, close release-readiness gates, authorize self-hosting, or authorize a public release.
