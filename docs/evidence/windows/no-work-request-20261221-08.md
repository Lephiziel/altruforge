# Controlled native Windows no-work request 08

Status: native protected-main no-work acceptance passed. The one frozen request
completed; it was not rerun.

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
was triggered once after PR #66 merged. Both `authorize` and `windows`
completed successfully on the designated native runner. The production CLI
returned exit code 3 and persisted `state: no_work` with the same run ID
`run_9d459abcb7f64eea9c5e196bc2001083`, zero attempts, and one allowed attempt.
The paginated PR-marker scan returned an empty list. The report records no
ranking, claim, implementation, publication, or blockers. Its local SHA-256 is
`9204cb5eae1c60a3c79203f118b5812dafa2d011a2802a920d5c11b6e1627600`; the
artifact is `windows-acceptance-windows-no-work-20261221-08-1`. The request's
no-eligible-work gate is now satisfied. No second request or manual dispatch
was created.

## Runner availability check

The completed run records the designated runner as `WINDOWS-ALTRUFORGE`. The
maintainer SSH alias for separate read-only host checks is `windows-dev`; these
names are not interchangeable. This native run is distinct from hosted Windows
application CI and is the required execution evidence.
