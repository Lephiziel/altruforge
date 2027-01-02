# Task coordination

The [lease schema](schemas/task-lease.schema.json) defines the public shape of a lease record. A copied JSON object is not authorization; the client must validate its authoritative origin and current state.

## Grant and fencing

A task is identified as `github:<owner>/<repository>#<issue-number>`. Each grant binds the task, contributor identity, run ID, pinned base commit and branch, policy digest, expiry, and a monotonically increasing generation.

`holder.github_user_id` is the identity key; the login is retained for display and must match the authenticated event that made the request. The trusted coordinator takes `issued_at` and `expires_at` from the GitHub API response `Date` header. It rejects a response without that server timestamp; a contributor-provided timestamp never extends authority. Claims are limited to 60–86,400 seconds.

The coordinator MUST grant at most one current lease for a task. It MUST also enforce project-wide active-run and open-PR capacity. Conditional state updates or an equivalent atomic mechanism are required.

A task with a tracked open harness PR cannot be claimed again until that PR closes and its capacity record is reconciled.

Every request has an idempotency identity. Replaying a successful claim or renewal MUST return its existing result, not increment a new generation accidentally.

The coordinator reserves one open-PR slot when it grants a lease, atomically with the lease state. This prevents concurrent runs from oversubscribing the project's publication capacity. A successful publication converts that reservation into a tracked open PR; GitHub's `pull_request: closed` event frees the slot. A failed or ambiguous publication keeps the reservation until a maintainer reconciles it against open PRs carrying stable run/task markers. Reconciliation fails closed when GitHub cannot be queried or the matching PR set cannot be completely enumerated.

## Expiry and renewal

The coordinator is the authority for expiry. A contributor's local clock cannot extend a lease. A live runner renews while authorized and stops requesting work when renewal fails.

After loss of contact, expiry, revocation, or explicit pause, the runner MUST obtain current authority before publishing or resuming. A new generation fences older workers.

An expired reservation is not automatically discarded: the coordinator cannot infer whether an offline worker completed a PR side effect. A project maintainer may issue `/altruforge reconcile <lease-id> <generation>` on the task issue. The trusted integration checks every open PR (up to the documented safety ceiling) for exact run/task markers and either records the existing PR or releases the slot. A maintainer may revoke an account with `/altruforge revoke <github-user-id>`; only actors with GitHub write, maintain, or admin permission may do so. Revocation rejects future claim, renew, release, and publication requests from that numeric account ID.

A lease cannot physically stop an offline machine. It controls which result may be accepted as an authorized harness handoff.

In review-before-publication mode, `awaiting_consent` does not freeze or extend the lease. Explicit submission re-reads current coordinator authority and rejects an expired, revoked, or replaced lease generation. Consent is local evidence bound to that generation; it is not a reservation renewal and does not create a claim, public announcement, or coordinator publication record.

### Recovery for an already-verified waiting result

`recover-publication RUN_ID` is a separate, explicit operation. It is not `renew`, `resume`, or a new claim. It is allowed only for a durable GitHub run in `awaiting_consent` whose exact result commit, tree digest, passing checks, independent-review verdict, actor, task title/body, base, and policy are revalidated. It does not execute selection, implementation, checks, or review again.

The client journals a stable recovery request before asking the authenticated task holder to send the coordinator request. The trusted coordinator accepts `/altruforge recover <expired-lease-id> <generation> <run-id> <base-sha> <base-ref> <policy-digest> <result-sha> <tree-digest> <task-fingerprint> <request-token>` only when the exact prior reservation is still present and expired by the GitHub server clock, belongs to that actor and run, and is still the task's current generation. The original issue must remain open and its title/body fingerprint must match. The coordinator must enumerate all open PR pages for exact run/task markers; a match, incomplete enumeration, revoked actor, publication record, policy drift, or mismatched candidate rejects recovery.

The coordinator atomically replaces the expired reservation with a distinct lease ID and generation `old+1`, bound to the same run, actor, base, policy, result commit, tree digest, and task fingerprint. It never edits the expired timestamps or makes its generation current again. The recovery grant is limited to 600 seconds for human consent. This authority window is independent of the run's persisted execution elapsed time and 900-second execution limit; it does not change attempts, execution allowance, or provider budget. A new review computes a new consent digest containing the fresh lease ID and generation. The old digest must fail.

An adoption intent and idempotency identity are committed locally before the coordinator request. On retry, the client queries/replays the same request identity and verifies the authoritative live grant before journal adoption. An interrupted or uncertain effect remains pending; it is never converted to success based on a timeout or local timestamp. Submission-effect intent, an existing PR or publication branch, duplicate markers, identity drift, or conflicting authority fails closed.

If the target default branch advances after the candidate was pinned, recovery may retain the original base only when it is an ancestor of the current branch and the complete effective manifest and instruction values are structurally identical to those pinned by the candidate. The fresh lease and consent continue to bind the original base and policy digest. No rebase or silent policy substitution occurs. Any changed policy source or divergent base requires maintainer resolution, not automatic recovery.

### Coordinator integration and pin deployment

The issue-comment protocol is executed only by the target project's trusted, immutable caller pin. A client binary from an unmerged PR cannot make the existing pinned workflow understand a new `recover` command. After reviewing this implementation strategy, deployment requires a separate target-project pin update to the exact reviewed/merged coordinator source commit (caller `uses:` and `integration_sha` remain paired), plus an unshallow target checkout so the coordinator can verify the historical base. The pin update advances main; recovery therefore uses the policy-equivalence/ancestry rules above and keeps the original candidate base unchanged. Do not recover with a PR-head CLI against the old coordinator pin, rotate pins implicitly, or treat a locally issued grant as authoritative.

## Publication reconciliation

Publication authorization checks task generation, run identity, policy/base, and verified result commit. The trusted coordinator verifies that the PR is open and draft, targets the configured repository and pinned base branch, has the exact lease run/task markers, points at the submitted immutable head commit, and that the result descends from the lease's pinned base commit. Use a stable run marker in PR metadata and reconcile existing PRs before retrying.

GitHub PR creation has no general client-supplied exactly-once key. The implementation must combine coordinator reservation, deterministic run identity, and upstream reconciliation, including ambiguous responses. Do not claim exactly-once behavior from a single request.

## GitHub backend candidate

[ADR 0004](../docs/adr/0004-github-coordination.md) defines a trusted issue-comment workflow and non-forced state-branch updates, with concurrent integration evidence recorded in MVP-08. Target projects must opt in explicitly. Altruforge's [own pinned caller](../.github/workflows/altruforge-coordinator.yml) is on the default branch.

The reference backend stores one strict JSON state document at `.altruforge/lease-state.json` on `altruforge/leases`. Each mutation creates a child Git commit and patches the ref with `force: false`. `state_commit` identifies the parent state commit on which the grant's CAS decision was based; it cannot identify the child containing itself because that would make the commit hash self-referential. The current ref head, not this field alone, is authoritative.

The coordinator workflow is opt-in and must be pinned to the same reviewed 40-character Altruforge commit for both the reusable workflow and its source checkout. It executes only that pinned coordinator code and reads project policy from the event-base commit. Comment text is parsed as a bounded single-line command; it is never interpolated into a shell command or run as code. See [the workflow template](../examples/github-coordinator/altruforge-coordinator.yml).
