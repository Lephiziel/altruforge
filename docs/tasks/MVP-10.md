# MVP-10 Implement bounded run orchestration

Status: implemented and merged in [PR #46](https://github.com/Lephiziel/altruforge/pull/46).
Dependencies: [MVP-04](MVP-04.md), [MVP-06](MVP-06.md), [MVP-07](MVP-07.md), [MVP-09](MVP-09.md)

## Outcome

Connect selection, preparation, implementation, verification, pause, and recovery through the core state machine.

## Read first

- [spec/run-lifecycle.md](../../spec/run-lifecycle.md)
- [docs/product/mvp.md](../../docs/product/mvp.md)
- [docs/security/threat-model.md](../../docs/security/threat-model.md)

## Acceptance criteria

- [x] Drive only valid state transitions and persist selected-task and resolved execution checkpoints before preparation commands; persist effective limits before work.
- [x] Announce effective limits as a durable `budget.notice`; retain the selector's `task.selected` scope event and proceed without routine confirmation.
- [x] Enforce the stricter project/contributor time and attempt budget across explicit resume; apply a configurable conservative crash-gap charge.
- [x] Keep a run attached to its selected task through resume; reject an implicit second run and never reselect during resume.
- [x] Bound all work with a run context; classify quota/auth/capability failures as blocked, budget exhaustion as failed, cancellation as cancelled, and preserve checkpoints/outcomes.
- [x] Require a resume validator before work, and reject changed base, policy, lease, provider, or executor identity.

## Out of scope

Automatic merging, unbounded repair loops, and automatic wakeup after quota reset.

## Required handoff

Integration scenarios for the happy path, budget exhaustion, interruption, crash recovery, and changed policy/base.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Implementation handoff (2026-12-04)

### Task and revision

- Task: MVP-10, [Issue #12](https://github.com/Lephiziel/altruforge/issues/12).
- Branch: `implementation/mvp-10-orchestration`.
- Starting revision: `0d69979`, including merged MVP-08 and MVP-09.

### Resulting behavior and changes

- Added `internal/orchestrator`, which drives durable run creation, preflight, task selection, preparation, implementation, verification, and explicit pause/resume through `internal/store`.
- Project and contributor limits are combined by minimum. Limits are announced in a durable `budget.notice`; the complete run is bounded by a context deadline, and implementation attempts are counted by the store on every entry into `implementing`.
- A selected task and lease are checkpointed before preparation. The preparer must persist the resolved base, policy, workspace, and immutable executor identity through the supplied callback before it executes project-controlled commands. Agent checkpoints and opaque provider references are persisted without credentials.
- Resume is opt-in. It requires a paused run, unchanged effective limits, a caller-supplied validator for the current lease generation/base/policy/provider/executor, and the persisted original task. The selector is never called on resume. `CrashGap` lets the caller conservatively charge time that cannot be recovered across process death.
- `Orchestrator.RecoverInterrupted` exposes the store's durable startup recovery; callers must run it before explicitly resuming work left active by a dead process.
- Agent provider references and partial recovery checkpoints are durably saved even when the adapter also returns an error. Verification results and diagnostic data are checkpointed before final classification, including when cancellation/deadline races the verifier return.
- After preparer and agent return, cancellation/deadline is classified before any journal read using the expired context; already available recovery checkpoints are retained first.
- Auth/quota/capability failures block; deadline exhaustion fails; caller cancellation cancels; other recoverable interruption pauses. Outcomes retain the selected task/checkpoint. Passing verification pauses at `verification_complete_publication_pending`; MVP-12 owns publication, and this code does not claim a PR exists.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./internal/orchestrator -count=1 -v` | Linux amd64, local Go toolchain | PASS: successful bounded lifecycle, stricter limits, durable event/checkpoint ordering, crash recovery and explicit same-task resume without reselection, stale identity block, authentication block, verification failure, deadline exhaustion, cancellation, provider-reference-only recovery, partial agent recovery after error, and cancellation/deadline races at preparer, agent, and verifier boundaries |
| `go test ./internal/task ./internal/store -count=1` | Linux amd64, local Go toolchain | PASS |
| `go test ./...` | Linux amd64, local Go toolchain | PASS |
| `go test -race ./...` | Linux amd64, local Go toolchain | PASS |
| `go vet ./...` | Linux amd64, local Go toolchain | PASS |
| `CGO_ENABLED=0 go build -o /tmp/opencode/altruforge-mvp10 ./cmd/altruforge` | Linux amd64, local Go toolchain | PASS |
| `git diff --check` | Linux checkout | PASS |
| `npx --yes markdownlint-cli2@0.23.2 "**/*.md"` | Linux, markdownlint-cli2 0.23.2 | PASS; tool listed 71 files and reported no issues |
| macOS and Windows native application checks | Not run locally | Not yet verified for this revision |
| Live Codex, Docker, and GitHub end-to-end orchestration | Not run | Not yet verified; integration remains opt-in/dependency-environment-specific |

### Boundaries

- This is a library orchestration boundary, not a CLI command or full production wiring. Callers must adapt the concrete MVP-09 selector, workspace preparer, Codex agent, and executor/verifier, call `RecoverInterrupted` during startup recovery, and provide a `ResumeValidator` that checks the authoritative current lease generation plus all pinned identities.
- The preparer contract requires that it invoke the supplied checkpoint callback before project-controlled commands. A callback implementation that violates this contract is unsafe; concrete end-to-end integration evidence remains necessary.
- An interrupted process's final monotonic interval cannot be reconstructed portably. Resume charges only the configured `CrashGap`; callers must choose a conservative allowance. No automatic quota reset, repair retry loop, publication, or PR creation is implemented here.
- A verified run is paused for the later publication task; it is not reported as awaiting review.

### Dependency handoff

MVP-11 can consume the bounded verified-workspace lifecycle and its persisted outcome/checkpoint boundary. MVP-12 remains responsible for idempotent publication and lease revalidation at publication time. MVP-13 may wire user-facing CLI configuration after these library APIs have been reviewed.

### Review notes

No schema or public contract change was required. The orchestration layer fails closed when any required adapter or resume validator is absent. PR review regression findings for adapter-return cancellation/deadline races, agent recovery data retention, and durable verification results were addressed with real-SQLite regression tests.
