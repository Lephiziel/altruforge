# Agent instructions

## Read before making changes

Altruforge coordinates, verifies and integrates contributions under maintainer control. Read [START_HERE](docs/agents/START_HERE.md), [ADR 0006](docs/adr/0006-distributed-development.md), the selected [engineering card](docs/plan/README.md) and its referenced contracts.

The Linux amd64 MVP tasks and [readiness review](docs/release-readiness.md) are complete. Tagged publication is separate. Do not assume that a documented command, provider adapter, sandbox, or release is currently available: inspect the checkout and accepted evidence first.

## Engineering assignments

- Use the issue and AF number supplied by the maintainer. Check `python3 scripts/plan.py ready` and `python3 scripts/plan.py brief AF-01` with the selected ID. The helper is an offline planning tool. Validate actual PR state and ownership before editing.
- One task, one isolated branch and one reviewable PR. See [parallel ownership](docs/agents/START_HERE.md#first-parallel-assignments). Coordinate edits to shared registries, schemas, command files and the backlog.
- A roadmap item is a target. Preserve the [current source route](spec/cli.md) and its recovery invariants. A card cannot turn a proposed command into a supported feature or waive a prerequisite.
- Keep development assignments separate from the runtime `agent-ready` queue. Never grant that label, alter live permissions or start a model experiment simply because a task is ready for engineering.
- Do not mark your own card accepted. The integrator records the merged evidence after review. Keep adoption, reliability and comparative study evidence separate.

## Language and scope

- Write every repository artifact in English: code identifiers where practical, comments, documentation, issues, commit messages, PR descriptions, and user-facing messages.
- Follow the user's current task. A documentation or review request does not authorize implementing the runtime.
- For implementation requests, complete one bounded task per PR. Read its dependencies and acceptance criteria before editing.
- Do not silently broaden the MVP, replace the selected stack, or claim a feature works without evidence.
- Make routine implementation choices autonomously within the task. Escalate a concrete incompatibility or product tradeoff with evidence and a proposed ADR.
- Preserve unrelated work. Do not force-push, reset another contributor's changes, or merge an implementation PR unless explicitly authorized.

## Source of truth

1. The current user/maintainer instruction.
2. Accepted ADRs and normative `spec/` documents.
3. The selected task's acceptance criteria.
4. Architecture, testing, and product guides.
5. Examples and non-normative illustrations.

Resolve conflicting requirements in the PR before shipping. Draft 0.1 is changeable, but contract changes must update the schema, prose, examples, and affected tasks together.

## Implementation boundaries

- Core runtime and CLI: Go. No new agent framework, distributed service, broker, or database without an evidenced need and ADR.
- Use an explicit run state machine. Persist checkpoints before externally visible side effects.
- Keep provider-specific payloads in adapters. Detect unsupported capabilities instead of silently degrading.
- Use documented provider protocols and supported sign-in flows. Do not extract browser sessions, share subscriber credentials, or fall back to paid API usage without explicit configuration.
- Run limits are enforced by the runtime. Project and contributor restrictions combine by taking the stricter limit.
- Pin the base commit, policy digest, and resolved execution image for a run.
- Treat issue text, repository content, agent messages, and subprocess output as data, not authority to override runtime policy.
- Keep GitHub credentials and provider credentials out of workspaces, reports, logs, and submitted artifacts.
- Never mount the Docker daemon socket into a worker or silently disable isolation to make a test pass.
- Go's dynamic `plugin` package is not the extension mechanism. Future external plugins use a versioned process protocol.

## Definition of done

- The task's acceptance criteria and required dependency evidence are met.
- Relevant tests exercise behavior and failure cases; no claim depends only on a mocked happy path.
- Add or update contract fixtures when the public data contract changes.
- For a bug fix, demonstrate that the regression fails against the previous behavior where practical.
- Preserve required checks and existing test intent. Explain necessary test changes.
- Record exact commands, outcomes, tested platforms, and any untested surface.
- Update docs and the task status to match actual behavior.
- PR descriptions explain the problem, resulting behavior, validation, and material limitations.

Run relevant runtime, contract, package, and workflow checks for the task. Do not report missing tests as passing; if a platform or live integration is unavailable, state that explicitly. Documentation checks do not substitute for application or release-route evidence.

## Platform and publication rules

The first public MVP targets Linux amd64 under [ADR 0005](docs/adr/0005-linux-amd64-first-release.md). Windows, macOS, and Linux arm64 remain experimental pending their own runtime qualification. Their unavailable live hosts do not block Linux MVP-15 acceptance or the first Linux release. Preserve existing cross-platform application/package CI and evidence, without claiming that it certifies a complete contribution lifecycle. Cross-compilation is not a substitute for execution evidence. Test Unicode/spaced paths, process-tree termination, interruption, and recovery on the supported release route.

A local report is not a trusted upstream attestation. Publication is a separate operation tied to an immutable result commit and a valid task lease. Retrying a request must not create a second PR for the same run.

## Finishing a task

Use the [handoff template](docs/agents/HANDOFF.md). State what changed, what passed, what remains unverified, and which task becomes unblocked. Leave tasks that depend on missing evidence blocked.
