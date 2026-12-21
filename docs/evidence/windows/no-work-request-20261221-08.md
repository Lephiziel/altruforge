# Controlled native Windows no-work request 08

Status: request and supervisor prepared; native protected-main execution has not
run. This record is not a pass.

## Frozen request

The separate request file
[`windows-no-work-request.json`](../../../.github/windows-no-work-request.json)
uses ID `windows-no-work-20261221-08`, phase `no_work`, target
`SkinyFlash/test`, a 120-second limit, one attempt, and no selected issue.
Request 07 and `.github/windows-acceptance-request.json` remain unchanged.

The dedicated workflow
[`windows-no-work-acceptance.yml`](../../../.github/workflows/windows-no-work-acceptance.yml)
keeps protected-main, maintainer, designated-runner, and single-use receipt
guards. Its concurrency group serializes it with the existing Windows live
workflow. It invokes a separate no-work branch in the acceptance supervisor;
that branch does not call `prepareFixture`, rank candidates, or publish.

## Pre-run identity check

Read-only GitHub API inspection on 2026-12-21 found exactly two open
non-PR `agent-ready` issues, #1 and #4. Both have a matching open Draft PR:

| Issue | PR | Run | Base | Result |
| --- | --- | --- | --- | --- |
| #1 | #6 | `run_b0de8cdafb6c47babbd6a7743ac66e06` | `6bbd113b14286c49027edae4211e44d52345c049` | `d914134e438b5af6572f375ad4bb3a61832c4e76` |
| #4 | #7 | `run_e87316dfa02b4efab0dad40dc5986391` | `6bbd113b14286c49027edae4211e44d52345c049` | `3068fc4f1b0b9bdddc896c3d63cb8e7cf816f610` |

The authoritative `altruforge/leases` ref was
`c168b17b685d86fae03f10a10e126dbe84cedcda`, with both publications recorded,
and no active leases or reservations. The no-work supervisor freezes these
identities and rechecks the issue set, both PRs, target base, and coordinator
state before and after the native run. It fails closed if any identity changes.

## Required native observation

On the designated protected-main Windows/WSL runner, the production CLI must
return exit code 3 and JSON `state: no_work`, then `status --json` must report
the exact same run ID with zero attempts and one allowed attempt. The public
report records progress, durable event types, zero side effects, and a
paginated search for any PR carrying the run marker. It must show no ranking,
claim, implementation, or publication.

Protected-main workflow run
[50759558174](https://github.com/Lephiziel/altruforge/actions/runs/50759558174)
was triggered once after PR #66 merged. The `authorize` job passed, but its
Windows job is still queued and has not run because the designated runner is
offline. No second request or manual workflow dispatch was created. Until the
native artifact is uploaded and independently checked, the no-eligible-tasks
gate remains open.

## Runner availability check

On 2026-12-21, the read-only request
`gh api repos/Lephiziel/altruforge/actions/runners` reported
`WINDOWS-ALTRUFORGE` with labels `self-hosted`, `Windows`, `X64`,
`altruforge-live` and status `offline`. The hosted Windows application CI is
not a substitute for this designated native runner. No protected-main
acceptance was assigned to the native job queue, but no Windows job started
while the required runner was offline.
