# ADR 0006 Coordinate verified changes from local and distributed agents

**Accepted for product direction and delivery order** · 2026-12-23

## Context

The [Linux MVP](../product/mvp.md) can take one eligible issue through a contributor fork to a Draft PR. The [controlled pilot](../evidence/MVP-15-maintainer-acceptance.md) demonstrated a handoff. Comparative quality, human review effort and repeat demand remain open questions.

An owner working alone needs a useful first action before recruiting contributors. A project with many workers needs a way to control the arrival of changes, test their interaction and recover when a worker disappears. At the time of this decision, the [workspace](../../internal/workspace/prepare.go) required a contributor fork, the [runtime lock](../../internal/cli/runtime_lock.go) serialized a local configuration and the [coordinator](../../internal/coordinator/engine.go) reserved a PR slot at claim time. These are deliberate safeguards in the current release line.

## Decision

Adopt **accepted changes per active human hour** as the primary product measure. Include quality, cost, rework and safety guardrails. Deliver four increments in order.

1. Make a local change independently checkable, add a local run and support explicit contributor approval and owner branches.
2. Introduce approved task graphs, bounded local workers, conflict checks, integrated verification and separate execution, holding and publication limits.
3. Accept work from independent machines and additional providers with expiring authority and project-side verification. Keep volunteer compute as an opt-in contribution path.
4. Offer optional visibility, GitHub integration, discovery and credit only after repeat demand. Preserve standalone use.

Keep the Go CLI, SQLite for local recovery and GitHub coordination as the baseline. Use the existing provider boundary. Evaluate a separate coordinator service or PostgreSQL only if measured contention, recovery or availability limits justify a deployment ADR. A service must have an explicit migration, rollback and authority model.

## Alternatives

- A volunteer-only network needs simultaneous adoption by projects and contributors. Local verification gives the first participant a useful operation.
- A generic agent launcher would leave integration cost, evidence and publication recovery to each user.
- Immediate hosted scheduling adds an operator and a new trust boundary before demand or bottlenecks are known. Test those assumptions locally first.

## Consequences

The [target design](../design/distributed-development.md) guides implementation. The [current contracts](../../spec/README.md), ADRs 0001–0005 and release evidence retain their scope. No new command, manifest field, permission, platform, deployment or provider becomes available through this decision. Affected tasks must update their own contracts, schemas, fixtures and migration tests before shipping. Changes to lifecycle, authority, publication or persistence require scoped design decisions.

Project policy stays authoritative. A contributor controls their own account and limits. A worker cannot grant itself publication rights. Independent checks and maintainer review remain required. Replayed work cannot duplicate a remote effect. Neither the new backlog nor this decision authorizes model usage, experimental runs, issue labeling or release publication.

## Evidence and reconsideration

Use [phase gates](../roadmap.md) and the [evaluation protocol](../product/evaluation.md). Hold expansion on a lost result, duplicate or out-of-scope publication, credential incident or unreconciled authority. Reconsider the platform investment if independent projects decline repeat use or the cost of review erases throughput gains.
