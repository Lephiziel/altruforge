# MVP-08 Implement authoritative GitHub task leases

Status: implemented; live GitHub CAS evidence recorded. The opt-in reusable workflow is a template and is not activated in this repository.
Dependencies: [MVP-02](MVP-02.md), [MVP-03](MVP-03.md), [MVP-05](MVP-05.md)

## Outcome

Prove and implement project-controlled task ownership with atomic updates, expiry, and fencing.

## Read first

- [spec/coordination.md](../../spec/coordination.md)
- [spec/schemas/task-lease.schema.json](../../spec/schemas/task-lease.schema.json)
- [docs/adr/0004-github-coordination.md](../../docs/adr/0004-github-coordination.md)

## Acceptance criteria

- [x] Demonstrate actual non-forced GitHub state-ref behavior under concurrent sibling writes and record conflict/retry evidence.
- [x] Bind grants to task, numeric GitHub contributor identity, run ID, pinned base commit/ref, policy digest, expiry, and monotonically increasing generation.
- [x] Make claim/renew/release requests idempotent and enforce lease and reserved/open-PR capacity atomically.
- [x] Reject stale generations, revoked access, forged event origins, and local-clock attempts to extend authority.
- [x] Handle issue-comment input as bounded data in trusted coordinator code; never execute issue/PR code with the privileged token.
- [x] Document permissions, immutable version pinning, reconciliation, expiry, and limits; accept ADR 0004 with evidence.

## Out of scope

A mandatory hosted Altruforge service and claims based only on reading an "assigned" comment.

## Required handoff

Concurrent integration evidence, protocol tests, and a safe opt-in target-project workflow template.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

Implementation details and the safe opt-in workflow are in [the GitHub coordinator guide](../coordinator-github.md). Live integration and protocol-test observations are in [MVP-08 evidence](../evidence/MVP-08-github-cas.md). The workflow is intentionally not enabled for Altruforge itself.
