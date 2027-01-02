# Run lifecycle

## States

| State | Meaning |
| --- | --- |
| `created` | Durable run identity and requested limits exist |
| `preflighting` | Accounts, versions, configuration, and executor are checked |
| `selecting` | Eligible tasks are being evaluated |
| `claiming` | A task lease is requested from the authoritative coordinator |
| `preparing` | Base, policy, workspace, and image are pinned |
| `implementing` | The agent works within the selected task |
| `verifying` | Required checks, scope, and review are evaluated |
| `publishing` | A verified immutable result is being handed off |
| `awaiting_consent` | A verified immutable GitHub candidate is waiting for explicit contributor publication consent; no PR exists |
| `awaiting_review` | A Draft PR exists; the active run has ended |
| `candidate_ready` | A local run produced a pinned, independently reviewed candidate and inspectable diff; no publication is authorized |
| `paused` | An explicit recoverable checkpoint exists; no autonomous work continues |
| `no_work` | No eligible task was found; the active run has ended |
| `blocked` | A required capability, permission, policy condition, or prerequisite is absent |
| `failed` | The run cannot complete within its policy/budget |
| `cancelled` | The contributor stopped the run and its work has terminated |

The default public GitHub path follows the table from `created` through verification to `awaiting_consent`; `submit-publication` moves it to `publishing`, then `awaiting_review` only after a Draft PR is reconciled and registered. `cancel-publication` moves a waiting run to `cancelled` and makes no publication request. Only an explicitly configured `publication.mode: legacy_auto` keeps the prior immediate path from verification through `publishing` to `awaiting_review`. A local path moves from `created` through `preflighting`, `selecting`, `preparing`, `implementing`, and `verifying` to `candidate_ready`; it does not claim, publish, or enter `awaiting_consent` or `awaiting_review`. Selection can end in `no_work` on the public path. A lease conflict returns to selection within budget. Verification may return to implementation only while an attempt remains.

Blocking or failure is possible from any active state. Cancellation must terminate the complete job. `paused` requires explicit resume; it is not an automatic retry loop.

## Invariants

Persist a checkpoint before an externally visible operation. On recovery, reconcile the operation's observed upstream state before retrying it. A timeout is not proof that publication failed.

Use a stable `run_<32 lowercase hex characters>` identifier. Count every implementation attempt. Time limits apply across recovery; use a monotonic timer for active execution and persisted accounting rather than trusting adjustable wall-clock deltas alone.

A resumed run must revalidate policy, base, executor identity, credentials, and lease authorization. A changed base/policy or incompatible provider session must not silently continue as the previous run.

An explicit publication-authority recovery for `awaiting_consent` is not a run resume and creates no execution-state transition. It can only adopt a trusted coordinator lease whose next generation is bound to the same immutable result and task. The run's elapsed execution duration and attempts remain unchanged. The coordinator's separate 600-second recovery authority window covers human consent only and cannot authorize provider or project-check execution.

Never start a second task to hide failure of the first. Release/expire the lease and preserve the observed result.

## Handoff semantics

`awaiting_consent` means a verified result is available for contributor review. It is not consent, publication, an upstream attestation, or a public claim. A waiting run can be submitted only after its review digest is explicitly approved, or cancelled without a publication request. `awaiting_review` means a Draft PR was handed off, not that it was merged or that upstream CI passed. Upstream status may be pending. `candidate_ready` means only that a local result and its recorded evidence are available for inspection; it is not an upstream attestation, contributor approval, or publication right. The MVP does not automatically respond to review comments or merge the PR.

Every other terminal or paused outcome explains why work stopped and whether a PR exists.
