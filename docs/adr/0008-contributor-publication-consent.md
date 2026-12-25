# ADR 0008 Bind contributor publication consent to an immutable result

**Accepted for AF-07** · 2026-12-25

Implementation and controlled regression evidence were accepted in [PR #107](https://github.com/Lephiziel/altruforge/pull/107), merged as `db23edb910d8d5d49aff401b22f19f7148f6d64d`. This decision does not authorize a live provider run, publication experiment or release.

## Context

The existing GitHub run path publishes a Draft PR as soon as local verification and independent review pass. That makes successful verification double as publication consent. A contributor must be able to inspect the exact candidate and deliberately decide whether to create a remote PR, while keeping task claiming, public claims, and local-only candidates separate.

GitHub PR creation has no general exactly-once request key. The current publisher already journals intent and reconciles by stable run identity; the consent gate must preserve those recovery properties rather than creating a second publication mechanism.

## Decision

- New and migrated configurations use `publication.mode: review` when the field is omitted. This is a safe, visible migration: omission no longer means automatic publication.
- `publication.mode: legacy_auto` is the sole explicit compatibility opt-in to the reviewed pre-AF-07 immediate Draft PR handoff. It never enables merge or attestation.
- A successfully verified GitHub candidate waits in durable `awaiting_consent`. `review-publication` renders the exact diff and target, effective run limits, check evidence, warnings, and AI disclosure. `submit-publication --approve <digest>` is the deliberate publication action. `cancel-publication` ends the wait without a forge request.
- Consent is a digest over the authenticated actor, task and lease generation, pinned base, immutable result commit, policy digest, upstream base ref, and contributor-fork target. Submission rechecks current project policy and base, candidate verification and independent review, authenticated actor, coordinator authority, and live lease.
- The publisher journals intent before upstream writes and reconciles by stable run/task identity before retrying. An uncertain response is not treated as failure and cannot authorize creation of a second PR.
- Consent does not attest to the result, claim work, authorize a local-only candidate for upstream publication, merge a PR, or imply maintainer approval.

## Compatibility and migration

Existing SQLite runs retain their current states and checkpoints. Only new review-mode runs enter `awaiting_consent`; existing `awaiting_review` runs remain published outcomes. Existing project YAML without `publication.mode` takes the new safe review behavior and prints a migration notice. Projects that intentionally require the old behavior must add `mode: legacy_auto` to their pinned manifest. Local mode remains separate and cannot enter publication states.

## Alternatives

- Keeping implicit immediate publication would make verified work indistinguishable from contributor consent.
- Treating `awaiting_review` as pre-publication would break its established meaning: a Draft PR already exists.
- Reconstructing consent from a yes/no flag would not bind it to a reviewed candidate or target.
- Turning local `candidate_ready` into a forge task would conflate distinct authority and task-selection paths.

## Consequences

The lifecycle, report schema, project schema, CLI and publisher all distinguish consent from publication. Review output is a disclosure, not a trusted attestation. The coordinator remains authoritative for task and lease state. No automatic merge, public claim side effect, or provider endorsement is introduced.

## Reconsideration

Revisit the compatibility mode only with migration evidence and explicit project-owner input. Reopen this decision if review output cannot be tied to the immutable tree, stale lease authority can publish, or recovery can duplicate a PR.
