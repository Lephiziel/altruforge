# MVP-07 Implement the controlled Linux executor

Status: implementation in review; Linux and macOS live executor integration passed, including enforced hostname allow-lists. Acceptance remains incomplete for live Windows-hosted Linux executor evidence.
Dependencies: [MVP-01](MVP-01.md), [MVP-02](MVP-02.md), [MVP-03](MVP-03.md)

## Outcome

Execute project work/check commands in the proven boundary with predictable lifecycle and resources.

## Read first

- [docs/adr/0003-execution-and-authentication.md](../../docs/adr/0003-execution-and-authentication.md)
- [spec/project-manifest.md](../../spec/project-manifest.md)
- [docs/platforms.md](../../docs/platforms.md)

## Acceptance criteria

- [x] Prepare a dedicated workspace and resolve an immutable image digest, platform, and Docker client/server versions before project commands. `Prepare` requires a durable checkpoint callback and returns an opaque prepared execution only after the callback commits.
- [x] Use argument arrays, an explicit worker environment, declared CPU/memory/PID limits, enforceable `network: deny`, and hostname/port allow-lists through a digest-pinned egress proxy behind an internal-only worker network. Live tests cover allowed and denied hosts, direct egress, and external DNS denial.
- [x] Do not mount host home, credentials, or the Docker daemon socket into a worker; mount only the tool-created workspace.
- [x] On the tested Linux host, cancel the full container job, force-remove the tool-owned container, and verify that it no longer exists. Windows/macOS cancellation has not been exercised.
- [ ] Verify the documented Windows/macOS/Linux host routes with live Docker Engine integration. Linux and macOS live evidence passed; Windows application CI passes, but a live Linux Docker executor route has not been verified there.
- [x] Reject execution-policy or Docker-version changes against the pinned identity; collect bounded, redacted logs and observed command results.

## Out of scope

Native Xcode/Windows build targets, privilege escalation, and an unrestricted host fallback.

## Required handoff

Boundary/resource/cancellation integration results on the target host families and a documented executor capability contract.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Implementation handoff (2026-11-29)

### Task and revision

- Task: MVP-07, [Issue #9](https://github.com/Lephiziel/altruforge/issues/9).
- Branch: `implementation/mvp-07-executor`.
- Draft PR: [#41](https://github.com/Lephiziel/altruforge/pull/41), source commit `b549dd6`.

### Resulting behavior and changes

- `internal/executor` creates private tool-owned workspaces, resolves a configured Linux image to a registry digest and exact platform, and records image/resource/network plus Docker client/server identity.
- Commands are invoked as argument arrays in disposable containers with a read-only root, isolated `--network none`, CPU/memory/PID limits, dropped capabilities, no-new-privileges, a bounded tmpfs, a filtered environment, and only the prepared workspace mounted.
- Cancellation force-removes the unique worker container using a separate cleanup timeout. The live integration test verifies the container no longer exists after cancellation.
- Logs are bounded and redact explicit environment values and common credential formats. Results include exit code, timestamps, timeout status, and a hash of the redacted log text.
- `docs/executor.md` documents the capability contract and exact limitations. Live Docker integration jobs run on Ubuntu and macOS-hosted Colima/QEMU.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./...` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS |
| `go test -race ./...` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS |
| `go vet ./...` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS |
| `CGO_ENABLED=0 go build ./cmd/altruforge` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS |
| `ALTRUFORGE_DOCKER_INTEGRATION=1 go test ./internal/executor -run TestDockerIntegrationRunAndCancellation -count=1 -v` | Arch Linux x86_64, Docker Engine 29.10.0; BusyBox digest `sha256:dc2d74b28e4cf8984fa52af1f39bc7c3d9c73760b41a74d629f5d11b1ab28616` and `golang:1.27-alpine` | PASS: SQLite identity checkpoint and restore; immutable digest/platform; daemon resource-capability preflight and inspected container limits/mounts/environment; Unicode/spaced workspace write; host environment absent; explicit env redacted; denied outbound network; cancellation; container removal verified |
| `ALTRUFORGE_DOCKER_INTEGRATION=1 go test ./internal/executor -run '^TestDockerIntegrationRunAndCancellation$' -count=1 -v` | Arch Linux x86_64, Docker Engine 29.10.0; BusyBox digest `sha256:dc2d74b28e4cf8984fa52af1f39bc7c3d9c73760b41a74d629f5d11b1ab28616` and resolved Squid digest | PASS: existing deny-mode checks plus HTTP access to `example.com` through the allow-list proxy; denial of `example.org`; direct-IP egress denial with proxy variables unset; external DNS denial; cleanup of worker, proxy, network, and ACL directory |
| `docker ps -a --filter label=com.altruforge.managed=true` after integration | Same Docker Engine | PASS: no tool-owned test containers remained |
| [macOS-hosted Colima/QEMU executor integration](https://github.com/Lephiziel/altruforge/actions/runs/46224187444) | GitHub Actions `macos-latest`; Colima/QEMU; Docker Engine 29.5.2; Linux `aarch64` guest | PASS: full live executor integration, including SQLite identity checkpoint/restore, digest/platform, resource/mount/environment inspection, Unicode/spaced workspace, denied egress, cancellation during slow VM startup, and owned-container removal |
| Ubuntu-hosted Docker executor integration | GitHub Actions `ubuntu-latest`; Docker Engine 29.4.2 | PASS: full live integration in the linked Go application workflow |
| `npx --yes markdownlint-cli2@0.23.2 "**/*.md"` | Linux | PASS, 64 Markdown files |
| Pinned `check-jsonschema==0.39.0` schema and fixture commands from `CONTRIBUTING.md` | Linux, isolated Python virtual environment | PASS for all schemas and project, report, event, and lease fixtures |
| Cross-compile executor test binaries for `windows/amd64` and `darwin/arm64` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS compilation only; not platform execution evidence |
| [Go application PR workflow](https://github.com/Lephiziel/altruforge/actions/runs/46224187444) | GitHub Actions Ubuntu, macOS, Windows | PASS on all three; Ubuntu and macOS include live executor integration; Windows is application tests/build only |
| [Documentation and draft-contract PR workflow](https://github.com/Lephiziel/altruforge/actions/runs/46224187518) | GitHub Actions | PASS |

### Boundaries

- Allow-lists support HTTP and HTTPS CONNECT only, and tools must honor standard proxy environment variables. Non-HTTP protocols are unsupported; there is no unrestricted fallback.
- Windows Go application CI passes, but no live Windows-hosted Linux Docker engine boundary, limits, workspace, and cancellation test has been run. The GitHub-hosted Windows daemon route is not treated as a Linux-container route.
- Linux and macOS-hosted Colima/QEMU integration tests validate cancellation by confirming the worker container is removed. Docker Desktop on Windows has not been exercised.
- `Prepare` enforces a checkpoint callback before a worker can run. The caller must connect that callback to durable run storage and revalidate pinned base, policy digest, workspace, and task lease on resume; the executor package does not select a run-store record or orchestrate resume.
- This executor handles project commands/checks only. It is not a Codex sandbox, does not isolate the agent provider session, and does not implement a complete task-to-Draft-PR flow.

### Dependency handoff and review notes

MVP-01, MVP-02, and MVP-03 are accepted in upstream history. This PR now has live Linux and macOS-hosted Linux Docker evidence, including hostname allow-list enforcement, but does not claim all MVP-07 acceptance gates complete. The task remains open for live Windows-hosted Linux Docker boundary, resource, and cancellation evidence. No host fallback or daemon socket mount is introduced.
