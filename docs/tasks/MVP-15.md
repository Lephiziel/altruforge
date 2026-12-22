# MVP-15 Record real end-to-end and contribution-quality evidence

Status: partial evidence available; Linux amd64 contribution-quality evaluation and final maintainer assessment remain open.
Dependencies: [MVP-11](MVP-11.md), [MVP-12](MVP-12.md), [MVP-13](MVP-13.md), [MVP-14](MVP-14.md)

## Outcome

Demonstrate the first Linux amd64 MVP and measure whether the harness creates reviewable useful work. [ADR 0005](../adr/0005-linux-amd64-first-release.md) defers Windows/macOS and Linux arm64 runtime qualification; unavailable hosts for those targets are not blockers for this task.

## Read first

- [docs/testing.md](../../docs/testing.md)
- [docs/evidence/README.md](../../docs/evidence/README.md)
- [docs/release-readiness.md](../../docs/release-readiness.md)

## Acceptance criteria

- [x] Run a complete task-to-Draft-PR scenario on the documented Linux amd64 route using a designated repository/account and explicit budgets. Accepted [MVP-13 live evidence](../evidence/MVP-13-live-linux.md) records run `run_b0de8cdafb6c47babbd6a7743ac66e06`, exit 0, and Draft PR `SkinyFlash/test#6`.
- [x] Record versions, immutable revisions, configuration, observed results, limitations, and redacted artifacts. The six-slot record and the separate Linux amd64 Docker lifecycle/auth records are indexed in the [evidence mapping](../evidence/MVP-15-linux-mapping.md); controlled fixtures are identified as such.
- [x] Exercise cancellation/recovery, quota/auth failure, lease conflict/expiry, and a lost publication response. The new real-Docker stop and active-worker crash/recovery scenarios plus controlled CLI auth rejection are recorded in the [evidence mapping](../evidence/MVP-15-linux-mapping.md); existing quota, lease/CAS, and lost-publication evidence remains separately scoped there.
- [ ] Evaluate a preselected set of bounded tasks with acceptance criteria; include failures, setup/review time, manual fixes, and later regressions.
- [ ] Compare with the same coding tool and similar budgets where feasible, without claiming statistical certainty from a small pilot.
- [ ] Leave unmet release gates incomplete and get maintainer review of the actual PRs.

## Out of scope

Using unsuspecting upstream projects as test targets and fabricated benchmark/demo results.

## Required handoff

Reviewed public evidence records, honest task outcomes, and a release-gate assessment.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Bounded continuation

- [Linux-first evidence mapping and retrospective quality audit](../evidence/MVP-15-linux-mapping.md) maps each criterion to existing evidence and its exact missing observation. It reuses accepted MVP-12 lost-publication-response and MVP-13 Linux evidence instead of repeating them solely because a dependency was squash-merged.
- [Linux runtime acceptance records](../evidence/artifacts/mvp15-runtime-acceptance/) capture the opt-in real-Docker stop/crash-recovery scenarios and controlled CLI authentication rejection. Re-run only with `scripts/mvp15_runtime_acceptance.sh` on Linux amd64 with an available Docker Engine; these fixtures make no model calls and do not close the contribution-quality or release gates.
- [Linux contribution-quality pilot plan](../evidence/MVP-15-linux-pilot-plan.md) freezes the paired comparison design and series budgets, but execution remains blocked until a clean opted-in fixture and three available task/PR slots are confirmed.
- Prepare and freeze the bounded task set, acceptance checks, comparison method, and per-run/series budgets before evaluating it. Record unsuccessful attempts and manual intervention. Do not infer patch quality from a README-marker fixture or a `go version` check.
- Retain the remaining cancellation/recovery, quota/auth, lease, publication, credential-boundary, and maintainer-review requirements. Identify controlled failure fixtures explicitly; never relabel them as live platform evidence.
- Continue preparation and the authorized Linux work without requiring Windows/macOS machines, account provisioning on unavailable hosts, VM repair, or hardware purchases. The platform scope change does not authorize new spending, API billing, or unlimited runs.
- Windows/macOS and Linux arm64 must pass their own full runtime qualification before being promoted from experimental. Keep those gaps visible without adding them back as Linux task blockers.

This scope decision does not complete MVP-15 or authorize a public release. The quality evaluation, actual PR review, and remaining Linux release gates stay open.
