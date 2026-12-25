# ADR 0007 Prepare one local candidate without publication

**Accepted for AF-06** · 2026-12-25

Implementation and controlled regression evidence were accepted in [PR #105](https://github.com/Lephiziel/altruforge/pull/105), merged as `4fef1447dde10b27b1cc6f3b9890096e82d0e7ae`. This acceptance does not qualify a live provider run or grant publication rights.

## Context

The public GitHub run in [ADR 0004](0004-github-coordination.md) selects and claims upstream work, prepares a contributor fork, and reaches the publication path. A user also needs a bounded local run that starts from one explicit task in a local repository and stops with evidence for human review. Reusing the public selector or publisher would grant remote authority to a local candidate.

## Decision

Add a distinct `run-local <repository-path> <task-id>` operation. It requires separate `--authorize-local` and `--allow-model-use` confirmations, an explicit task description, and a single canonical HTTPS GitHub origin. It pins `HEAD`, reads manifest and instructions only at that commit, applies the stricter requested and project limits, and uses the reviewed executor configuration.

The worker receives a disposable local clone at the pinned base. Uncommitted source files are not copied and the user's checkout is not modified. The disposable clone has no configured remote. Local runs use the existing bounded orchestrator and Codex adapter but do not invoke the GitHub selector, lease claimant, fork preparer, or publisher. They terminate in `candidate_ready`.

Persist mode and run state in SQLite. A local candidate records the base, policy digest, task, effective limits, executor image identity, candidate and tree digests, verification/check evidence, independent review status, diff path, and `publication_authorized: false`. Existing schema-v2 runs migrate to GitHub mode. Local candidates have no transition to publication.

## Consequences

- The existing `run <owner/repo>` and publication behavior remain on the GitHub path.
- Local mode requires explicit model-use confirmation; no silent model spending is permitted.
- The result is a reviewable local candidate, not an upstream attestation or publication authorization.
- The source checkout's uncommitted changes remain intact and are excluded from the pinned candidate base.
- The local disposable workspace and candidate diff are retained for inspection. Their cleanup is a user-managed local operation.
- Only one local run may exist by default. A replacement requires `--invalidate-existing`, which durably marks the prior candidate invalidated rather than overwriting it.
- Local task authority is the user's explicit task input; no GitHub issue is claimed or contacted.
- Resume must revalidate base, policy, task identity, limits, and executor. A changed identity invalidates continuation; retries must not silently overwrite a candidate.

## Limits

This decision does not add contributor approval, owner-branch publication, remote transport, a scheduler, credential copying, or a new provider. Live provider/model runs are not part of development evidence; use controlled fixtures.

## Reconsideration

Revisit the run schema and candidate retention policy before implementing AF-07 approval or AF-08 publication. Those tasks must bind new authority to the immutable candidate identity and must not infer rights from this local record.
