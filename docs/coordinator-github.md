# GitHub task coordinator integration

The reference coordinator uses a trusted GitHub Actions workflow and the GitHub Git Data API. It does not run issue text, PR code, project scripts, or target-repository actions with its write token. Each target repository opts in explicitly. This repository has a [pinned caller](../.github/workflows/altruforge-coordinator.yml) on its default branch.

## Opt in and pin the integration

1. From the project root, run `altruforge init --repository OWNER/REPO --default-branch BRANCH --coordinator` (or omit values only when the local `origin` and `origin/HEAD` are configured correctly). The command creates a disabled manifest, local instructions, and the caller workflow. Existing files are never overwritten.
2. The generated and self-hosted caller pins both the reusable workflow and `integration_sha` to reviewed immutable Altruforge revision `81960bd1c403f2d1df2805f0cf14b347df0fdabe` (the merge of PR #78). Keep these identical pins unless the coordinator contract/source itself changes and a new revision is reviewed; do not rotate them merely to match every repository HEAD. Never use a floating branch or tag.
3. Keep the project disabled until labels, capacity, checks, branch protections, and integration are reviewed. Enabling the manifest is a separate maintainer edit and does not itself start a run.
4. Allow GitHub Actions to run this workflow. The observed repository setting permits all actions (`allowed_actions: all`); the caller nevertheless uses immutable action pins in the reusable workflow. Its job requests only `contents: write`, `issues: write`, and `pull-requests: read`. The target project’s GitHub token stays in the trusted coordinator step and is never passed to a workspace or contributor process.

The reusable workflow checks out the target project at the GitHub event's base commit with credential persistence disabled, separately checks out the pinned Altruforge source, installs the Go version in its `go.mod`, and runs only `altruforge coordinator`. Issue-comment event fields are parsed as bounded data. The coordinator uses the event's numeric GitHub account ID and checks that it matches the comment author. Pull-request comments and repository mismatches are rejected. The close-event trigger uses `pull_request_target` only to recover write permission for a fork PR close; it checks out the base revision and never checks out or executes the PR head. The caller serializes events per issue/PR with `cancel-in-progress: false`; custom callers must preserve that.

The first accepted coordinator request creates `altruforge/leases` if absent, with `.altruforge/lease-state.json`. This branch is the authority; local client state is not. The coordinator rejects missing schema versions/maps, malformed records, orphan reservations, and invalid idempotency entries rather than normalizing them into an empty state. GitHub API writes create child commits and update the ref with `force: false`. Concurrent first-branch creation is reconciled by rereading the ref. Protect the state branch against force-push and deletion, and do not grant untrusted contributors upstream write access. Administrators who can change the branch or coordinator workflow are part of the trust boundary.

On 2026-12-23 the repository added active ruleset `30280841`, matching only
`refs/heads/altruforge/leases` and blocking deletion and non-fast-forward
updates. It has no bypass actors. Normal non-forced compare-and-swap updates
remain allowed. The active main ruleset `27914383` was read back unchanged and
still requires the four hosted application/Markdown checks.

## Comment protocol

Commands must be one line and at most 2 KiB. Claim, renew, and publish require an open, non-PR issue; release and maintainer recovery commands remain available after issue closure:

| Command | Effect |
| --- | --- |
| `/altruforge claim run_<32 lowercase hex> [duration-seconds]` | Claim an issue that satisfies all required labels, none of the excluded labels, and has no tracked open harness PR. Duration defaults to 1800 seconds; allowed range is 60–86,400 seconds. The coordinator derives the base commit, base branch, and policy digest from the pinned event tree. |
| `/altruforge renew <lease-id> <generation> [duration-seconds]` | Renew the current, unexpired generation as the same GitHub user. |
| `/altruforge release <lease-id> <generation>` | Release the current generation. Release remains available if the task issue has since been closed. |
| `/altruforge publish <lease-id> <generation> <pr-number> <result-commit>` | Convert the lease's reserved PR slot into an open-PR slot after checking actor, generation, policy/base, Draft status, repository, base branch, run/task markers, exact head commit, and ancestry from the pinned base. |
| `/altruforge revoke <github-user-id>` | Revoke future lease requests from an account. Only a GitHub user with write, maintain, or admin repository permission may do this. |
| `/altruforge reconcile <lease-id> <generation>` | Reconcile an expired reservation. Maintainers may only use this after the coordinator has searched the complete open-PR list for the run/task markers. |

Draft PR bodies must include the exact markers returned by `coordinator.PRMarkers(runID, taskID)`:

```text
<!-- altruforge-run:run_<32 lowercase hex> -->
<!-- altruforge-task:github:<owner>/<repository>#<issue-number> -->
```

The stable GitHub comment ID is the request idempotency identity. Reprocessing the same event returns the saved result; reusing an identity with different content fails. A success comment is marked with that event ID so a retry reconciles rather than posting a second reply. The responder scans up to 1000 issue comments and recognizes only a bot-authored comment whose first line is the exact marker; it fails closed beyond that bound. The supplied workflow serializes events per issue/PR to prevent concurrent duplicate deliveries from racing the reply check.

## Expiry, fencing, and reconciliation

The authority timestamp is the GitHub API response `Date` header. If it is missing or invalid, the coordinator refuses to grant or extend a lease. Local clocks and timestamps in comments are ignored. Generations increase monotonically per task; a stale generation cannot renew, release, or publish. Revoked accounts are denied even when replaying an earlier idempotency key.

A claim atomically reserves both an active-lease slot and a potential open-PR slot. A release frees its reservation; verified publication converts it into a tracked open PR; a trusted `pull_request_target: closed` event frees that slot and persists a closed-PR tombstone. The tombstone prevents a delayed publication handler from registering a PR after its close event won the race. An expired worker is not physically stopped. Its reservation stays fail-closed because the coordinator cannot know whether an offline worker completed a PR side effect. A maintainer reconciliation checks all open PR pages (up to 1000 records) for the exact run/task markers and validates a match before recording it. Multiple matches are an error; no match frees the slot. API failures or more than 1000 open PRs do not free capacity.

If a GitHub write response is ambiguous, retry the same logical request. The coordinator rereads authoritative state after a non-fast-forward conflict and applies the idempotent operation to the new head. For ambiguous PR creation, first reconcile the deterministic run/task markers, then call `publish`; never create a second PR merely because the first response was lost.

## Permissions and limitations

- The workflow needs repository contents write for the dedicated state branch, issue read/write for issue checks and responses, and pull-request read for publication verification and reconciliation. `GITHUB_TOKEN` is repository-scoped and is more powerful than a branch-only credential; only the pinned trusted coordinator job receives it.
- The project maintainer owns the workflow file, its immutable Altruforge pin, the manifest, and state-branch protection. Updating the integration means reviewing and changing both pins.
- The implemented local CLI consumes coordinator grants during `run`; a Linux task-to-Draft-PR scenario is recorded in [MVP-13 evidence](evidence/MVP-13-live-linux.md). No public executable release exists, and this evidence is not a full release qualification for every host/platform.
- The coordinator has no hosted service fallback. GitHub API outages, missing permissions, invalid state, unresolved reservations, and contention exhaustion are explicit errors; authority is never downgraded to a local file or comment-only assignment.
- Closed PR events emitted by GitHub Actions itself may not trigger another workflow run. A project that closes its own PR using `GITHUB_TOKEN` must run an explicit trusted reconciliation.

See the [coordination contract](../spec/coordination.md), [ADR 0004](adr/0004-github-coordination.md), and [live CAS evidence](evidence/MVP-08-github-cas.md).
