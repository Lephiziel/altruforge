# Architecture

This page describes the implemented one-task route. [ADR 0006](adr/0006-distributed-development.md) sets the next direction. See the [distributed design](design/distributed-development.md) for proposed capacity, approval and integration behavior.

Today a [local lock](../internal/cli/runtime_lock.go) serializes runs per configuration, the [workspace](../internal/workspace/prepare.go) validates either the contributor-owned fork route or the explicit public same-repository owner route, and the [coordinator](../internal/coordinator/engine.go) reserves a PR slot at claim time. Owner mode is limited to the numeric repository owner with push permission, explicit AF-07 consent, a protected-branch preflight, and publisher-only credentials.

## Shape

The reference runtime is one Go CLI with a modular core and adapters at external boundaries. The core owns the run state machine and policy decisions. It does not expose provider-specific payloads to the rest of the application.

| Port | Responsibility |
| --- | --- |
| ProjectLoader | Read a pinned manifest and instruction set; validate and hash the effective policy |
| TaskSource | Return normalized, eligible candidate tasks |
| Coordinator | Grant, renew, fence, and release task leases |
| Agent | Start, observe, interrupt, and resume supported agent work |
| Executor | Prepare and terminate the controlled execution environment |
| Verifier | Execute required checks and produce structured evidence |
| Forge | Read GitHub state, validate the selected fork or owner target, and publish an idempotent Draft PR |
| Store | Persist transitions, checkpoints, events, and side-effect identifiers |

The [live Linux handoff](evidence/MVP-13-live-linux.md) exercised the CLI, trusted GitHub lease backend, verification and Draft PR publication together.

## Authority and flow

The contributor's requested limits and the pinned project policy produce the effective run policy. The stricter limit wins. Issue text and model output cannot modify that policy.

The task lease is granted by project-controlled infrastructure. Local SQLite is never the authority for cross-machine task ownership.

The agent works on a pinned base in a dedicated workspace. Required verification and publication are separate from agent self-assessment. Publication records immutable result references before contacting GitHub so an ambiguous response can be reconciled.

A Draft PR follows successful local required checks. It remains a draft while trusted project CI and human review evaluate it. Opening a PR is not a claim that upstream checks already passed.

## Repository layout

| Path | Responsibility |
| --- | --- |
| `cmd/altruforge/` | Entry point |
| `internal/cli/` | Commands, account setup, and progress presentation |
| `internal/orchestrator/` | State machine, budgets, checkpoints, and orchestration |
| `internal/manifest/` | Manifest loading, validation, and policy digests |
| `internal/workspace/` | Inspect the target, pin the checkout and prepare the contributor workspace |
| `internal/task/` | Normalized work and discovery |
| `internal/coordinator/` | Trusted GitHub lease coordinator and backend |
| `internal/agent/codex/` | Documented Codex protocol adapter |
| `internal/executor/` | Controlled execution and lifecycle |
| `internal/verify/` | Required checks and evidence |
| `internal/forge/github/` | GitHub integration |
| `internal/publish/` | Idempotent Draft PR publication and reconciliation |
| `internal/store/` | SQLite and migrations |
| `spec/` | Language-independent draft contracts |

Projects opt in through a [trusted GitHub workflow](coordinator-github.md). Altruforge uses the [same caller](../.github/workflows/altruforge-coordinator.yml) for its own bounded runs.

## Extension model

MVP adapters are built into the binary. Future external plugins use a versioned process protocol with declared capabilities. Go shared-library plugins are excluded because of their platform and toolchain constraints.

Hooks initially consume events for notifications. They cannot override a required failed check or broaden execution permissions.

## Boundary that must be proven

[ADR 0003](adr/0003-execution-and-authentication.md) accepts a documented Codex-native research route on tested Linux and Windows environments; it does not by itself certify production integration. A container alone does not prove credential separation or agent isolation. [ADR 0005](adr/0005-linux-amd64-first-release.md) targets Linux amd64 for the first release. Windows/macOS need their own complete runtime evidence before promotion from experimental; their unavailable live hosts do not block Linux acceptance.

See [run lifecycle](../spec/run-lifecycle.md), [coordination](../spec/coordination.md), and [authentication](security/authentication.md).
