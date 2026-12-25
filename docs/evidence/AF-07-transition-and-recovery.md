# AF-07 lifecycle transition and recovery evidence

This table describes the review-mode GitHub run lifecycle. It is an acceptance map, not a claim that live GitHub publication was exercised in AF-07.

| From | Action / condition | To | Required behavior and evidence |
| --- | --- | --- | --- |
| `verifying` | Required checks and independent review pass | `paused`, then `awaiting_consent` | Immutable verifier checkpoint is durable before waiting; no forge request is made |
| `awaiting_consent` | `review-publication` | `awaiting_consent` | Read-only view shows exact base-to-result diff, upstream/fork target, effective run/project/executor/check limits, observed checks, review summary, warnings and disclosure |
| `awaiting_consent` | `submit-publication --approve <digest>` | `publishing`, then `awaiting_review` | Digest binds actor, task/lease generation, base, result, policy and target; submit rechecks current policy/base and publisher checks the live lease and persisted independent review |
| `awaiting_consent` | Explicit cancellation or `stop` | `cancelled` | No publication side-effect intent and no forge request |
| `awaiting_consent` | Process exits/restarts | `awaiting_consent` | The durable wait is not treated as interrupted active work and is not automatically submitted |
| `publishing` | Process interruption | `paused` | Persisted consent and side-effect intent remain; explicit submit retry reconciles upstream state before another write |
| `publishing` | PR create response is lost | `publishing` / recovered `paused`, then `awaiting_review` | Stable run identity is reconciled; tests assert one create request and no duplicate after acknowledgement loss |
| `awaiting_consent` / recovered `paused` | Base, policy, actor, candidate, review, or lease is stale/invalid | No publication | Submission rejects; lease failure is checked before any forge write; approval cannot be reused for a changed target |
| local `candidate_ready` | Attempt to review/submit as GitHub publication | unchanged | Rejected; no implicit task conversion or claim |
| omitted `publication.mode` | New run | review mode | Visible notice explains safe default; explicit `legacy_auto` is required for pre-AF-07 immediate handoff |

Relevant automated coverage:

- `internal/store` transition validation covers waiting, submit, and cancellation transitions.
- `internal/publish` fixtures cover mismatched/missing consent, expired lease authority, durable intent, lost acknowledgement reconciliation, and startup recovery without duplicate PR creation.
- `internal/cli` process acceptance seeds two durable waiting runs, starts a new CLI process to inspect the persisted wait, then exercises both `cancel-publication` and `stop`; both end cancelled with no publication side effects. Recovery while waiting leaves the state unchanged.
- `internal/cli` controlled race fixtures exercise cancellation-first (submit is rejected without invoking the test Forge) and submit-first (both cancellation commands share the runtime lock; the test Forge creates one PR and the run stays `awaiting_review`).
- The review-diff fixture installs both a Git replacement ref and a local textconv driver that would hide the candidate change; review still shows the original source-tree diff and never exposes the replacement/textconv output.
- The missing-blob promisor fixture first runs an unprotected control with a local test-binary upload-pack helper and confirms the safe marker was executed on Linux. On every platform, review with the production isolated environment (`GIT_NO_LAZY_FETCH=1`) returns an error and the marker remains absent; the configured URL is a nonexistent local `file://` path, so no network is involved. Windows Git does not invoke this upload-pack fixture for the local `file://` control, so that control is skipped there.
- Existing live GitHub integration tests require dedicated credentials and a disposable project; they were not run as part of this task.
