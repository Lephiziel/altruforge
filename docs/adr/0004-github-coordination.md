# ADR 0004 GitHub-controlled task leases

Status: accepted for the reference GitHub backend. See the implementation update below.
Date: 2026-11-30.

## Context

Contributors do not have upstream write access. Files and local SQLite cannot guarantee exclusive task ownership across independent machines. The maintainer prefers repository-owned configuration without operating a separate server.

## Decision

A target repository opts in with an `issue_comment`/`pull_request_target: closed` workflow that calls an immutable reusable workflow and pins the same reviewed Altruforge commit for the Go source. The close-event trigger uses `pull_request_target` only to receive a write-capable token for fork PR closure; it checks out the base and never checks out or executes PR code. The coordinator handles authenticated issue-comment requests as a bounded data protocol. It never executes issue text, PR code, repository scripts, or an agent workspace with its write token.

Lease state is a strict JSON document in `.altruforge/lease-state.json` on the dedicated `altruforge/leases` branch. For each mutation, read its head, build a child commit, and update the ref with `force: false`. Concurrent sibling updates conflict; the losing writer rereads and retries its idempotent request. Every new grant increments a fenced generation. A claim reserves lease and open-PR capacity in the same CAS update.

The workflow requests `contents: write`, `issues: write`, and `pull-requests: read`. `GITHUB_TOKEN` is repository-scoped and therefore broader than the lease branch; it is available only to the pinned trusted coordinator job. Contributors do not receive the upstream token.

## Evidence and remaining limits

The required live GitHub proof is recorded in [MVP-08 evidence](../evidence/MVP-08-github-cas.md): two concurrent sibling commits from one parent produced one successful non-forced ref update and one non-fast-forward conflict; the loser reread and retried successfully. Protocol tests exercise idempotency, capacity, actor binding, expiry, revocation, stale generations, forged event origins, publication fencing, and reconciliation. A read-then-comment convention is insufficient.

At the time of this decision the repository shipped an opt-in workflow template. The live Actions deployment and local integration still needed evidence.

**Implementation update, 2026-12-23.** The [Linux fixture handoff](../evidence/MVP-13-live-linux.md) exercised the contribution lifecycle. [PR #80](https://github.com/Lephiziel/altruforge/pull/80) installed a pinned caller for bounded self-hosting in this repository.

## Consequences

A target repository adds a small workflow as well as `.altruforge/`. GitHub supplies state authority and compute, avoiding a mandatory Altruforge-hosted service. See the [integration guide](../coordinator-github.md) for permission boundaries, pinning, operations, expiration, and reconciliation.

A lease cannot physically stop an offline computer. It fences authorization for subsequent publication; a resumed worker must refresh authority. `state_commit` records the parent state commit used by the CAS decision; the current ref head is authoritative. Expired publication reservations remain fail-closed until a maintainer reconciles them against open PRs with exact run/task markers. The reference implementation rejects reconciliation searches beyond 1000 open PRs rather than freeing capacity on incomplete evidence.
