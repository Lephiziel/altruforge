# MVP-07 Implement the controlled Linux executor

Status: implementation complete for Issue #9 at PR revision `04206df`. Linux and maintainer-provided Windows 11/WSL2 live executor integrations pass, including allow-list enforcement, cancellation, and cleanup. Maintainer waived a current-revision macOS live run and hosted Windows Server WSL2 evidence for this issue. This waiver does not change public-release platform requirements.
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
- [x] On tested Linux, Windows/WSL2, and macOS/Colima hosts, cancel the full container job, force-remove the tool-owned container, and verify that it no longer exists.
- [x] Verify Linux and Windows/WSL2 host routes with live Docker Engine integration. Maintainer explicitly waived a current-revision macOS live run and hosted Windows Server WSL2 evidence for Issue #9 closure. This task-specific waiver does not certify Docker Desktop or satisfy MVP-wide release readiness; see [platform evidence and limitations](../executor.md#host-routes-and-evidence).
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
- Draft PR: [#41](https://github.com/Lephiziel/altruforge/pull/41), current source commit recorded in Git as `81e2cbe`.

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
| [macOS-hosted Colima/QEMU executor integration](https://github.com/Lephiziel/altruforge/actions/runs/46244595631/job/141288756844) | GitHub Actions `macos-latest`; Colima/QEMU; Linux `aarch64` guest | PASS: full live executor integration, including allow-listed/denied HTTP egress, direct egress and external DNS denial, cancellation, and cleanup |
| [Ubuntu-hosted Docker executor integration](https://github.com/Lephiziel/altruforge/actions/runs/46244595631/job/141288756637) | GitHub Actions `ubuntu-latest`; Docker Engine 29.4.2 | PASS: full live integration, including allow-list enforcement |
| [Windows-hosted WSL2 attempt](https://github.com/Lephiziel/altruforge/actions/runs/46244595631/job/141288756826) | GitHub Actions Windows Server 2025 | BLOCKED before executor testing: Ubuntu WSL2 rootfs download completed, but workflow checksum-line parsing rejected it; no Windows live executor evidence from this attempt |
| [Windows 11/WSL2 live executor evidence](../evidence/MVP-07-windows-wsl.md) | Maintainer-provided Windows 11 Pro build 26300.9974 / QEMU-KVM; Ubuntu 24.04.5 WSL2; Docker Engine 29.1.3 | PASS at `f281c7b`: native adapter build, four direct Docker version calls, Go-captured adapter probe, full live executor/cancellation test, and no leftover managed resources |
| [GitHub-hosted Windows Server 2025 WSL2 integration](https://github.com/Lephiziel/altruforge/actions/runs/46645885032/job/142636870471) | GitHub Actions `windows-2025` | FAIL at `f281c7b`: direct adapter initialization and captured probe pass, but the executor's initial Docker version query times out after `30.007387s` with no output. This remains separate from local VM evidence. |
| `npx --yes markdownlint-cli2@0.23.2 "**/*.md"` | Linux | PASS, 64 Markdown files |
| Pinned `check-jsonschema==0.39.0` schema and fixture commands from `CONTRIBUTING.md` | Linux, isolated Python virtual environment | PASS for all schemas and project, report, event, and lease fixtures |
| Cross-compile executor test binaries for `windows/amd64` and `darwin/arm64` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS compilation only; not platform execution evidence |
| [Go application PR workflow](https://github.com/Lephiziel/altruforge/actions/runs/46244595631) | GitHub Actions Ubuntu, macOS, Windows | Application checks pass on all three; Ubuntu and macOS include live executor integration; Windows application tests/build pass but Windows live executor setup is blocked as described above |
| [Documentation and draft-contract PR workflow](https://github.com/Lephiziel/altruforge/actions/runs/46245855414) | GitHub Actions | In progress at handoff |

### Boundaries

- Allow-lists support HTTP and HTTPS CONNECT only, and tools must honor standard proxy environment variables. Non-HTTP protocols are unsupported; there is no unrestricted fallback.
- The maintainer-provided Windows 11/WSL2 VM passes the live Docker boundary, resource, workspace, network, cancellation, and cleanup test. The GitHub-hosted Windows Server 2025 job still times out in the initial executor Docker version query after separate direct and captured adapter probes pass. The KVM evidence is not equivalent to hosted Windows Server evidence. Docker Desktop on Windows remains unverified.
- Linux live executor integration passed. A prior macOS-hosted Colima/QEMU run passed before the executor moved tool scratch to container-local tmpfs; the latest macOS rerun is pending and must pass before this criterion is complete.
- `Prepare` enforces a checkpoint callback before a worker can run. The caller must connect that callback to durable run storage and revalidate pinned base, policy digest, workspace, and task lease on resume; the executor package does not select a run-store record or orchestrate resume.
- This executor handles project commands/checks only. It is not a Codex sandbox, does not isolate the agent provider session, and does not implement a complete task-to-Draft-PR flow.

### Dependency handoff and review notes

MVP-01, MVP-02, and MVP-03 are accepted in upstream history. Linux and local Windows/WSL2 live Linux Docker evidence passes, including hostname allow-list enforcement. MVP-07 remains open while the hosted Windows timeout is diagnosed and the latest macOS Colima/QEMU run completes. No host fallback or daemon socket mount is introduced.

## Current handoff (2026-12-01, PR revision `04206df`)

- Local maintainer-provided Windows 11 Pro / KVM / WSL2 Docker Engine 29.1.3 integration passed at `a105585` in 81.40 seconds. The record is [MVP-07 Windows WSL2 live executor evidence](../evidence/MVP-07-windows-wsl.md). This is not Docker Desktop or GitHub-hosted Windows Server evidence.
- `go test ./...`, `go test -race ./...`, `go vet ./...`, Markdown lint, JSON Schema meta-validation, and a live Linux Docker Engine integration passed at `a105585` in this environment.
- GitHub run [46647844405](https://github.com/Lephiziel/altruforge/actions/runs/46647844405): Linux executor, application matrix, and documentation checks passed. The Windows-hosted executor again failed at the 30-second Docker version preflight; output confirms the Windows adapter started WSL but no Docker response arrived. Direct adapter and Go-captured probes passed in the same job.
- GitHub runs [46652433357](https://github.com/Lephiziel/altruforge/actions/runs/46652433357) and [46660164998](https://github.com/Lephiziel/altruforge/actions/runs/46660164998): macOS/Colima live integration passed. The latter passed in 13m21s after the Go fixture was given 2 CPUs and 2048 MiB and the integration deadline was increased to 20 minutes (CI job budget 40 minutes). Run [46655983524](https://github.com/Lephiziel/altruforge/actions/runs/46655983524) had earlier reached allow-list image resolution but exhausted the original 10-minute context. Linux integration and all application matrices passed.
- The Windows-hosted log confirms the Go-captured adapter probe itself passes before the executor call. The executor call reports 30.0129441s timeout with stderr showing that `dockerwsl.exe` starts and assigns its WSL process to the cleanup job, but no Docker response arrives. This is still a hosted-only failure; local Windows/WSL2 passes. The Windows adapter's captured-output test now uses separate stdout/stderr buffers to more closely mirror the executor's capture path.
- Run [46669417093](https://github.com/Lephiziel/altruforge/actions/runs/46669417093) did not reach adapter tests. Ubuntu apt update against HTTP mirrors took 22m32s, repeatedly failed connections, then package downloads were still in progress when the 30-minute Windows job deadline cancelled setup. The WSL setup now rewrites Ubuntu archive/security sources to HTTPS, uses explicit 30-second HTTPS request timeouts and two apt retries, and has a 20-minute step budget within the 30-minute job. This is a setup reliability change only; it does not relax isolation. A passing hosted live integration is still required.
- Review finding: the container-local Go scratch tmpfs was only 256 MiB, insufficient for a cold dependency-bearing Go build. It is now bounded at 1 GiB; separate `/tmp` remains `noexec`.
- The initial `docker wait` output-buffer ordering issue was fixed in the reviewed implementation and is covered by executor tests.
- Current-head validation: Linux `go test ./...`, `go vet ./...`, and live Docker executor integration passed; maintainer-provided Windows 11/WSL2 `go test ./...`, `go vet ./...`, and live executor integration passed. Exact Windows evidence is recorded in [the evidence report](../evidence/MVP-07-windows-wsl.md).
- Maintainer decision: no live macOS run was required to close Issue #9. The current PR CI nevertheless passed macOS/Colima live integration. The GitHub-hosted Windows Server WSL2 timeout is tracked separately in [issue #42](https://github.com/Lephiziel/altruforge/issues/42); the maintainer accepts the demonstrated Windows 11/WSL2 route for this task. Neither decision waives the wider MVP release matrix.
- Issue #9 acceptance is complete subject to PR merge. Docker Desktop, hosted Windows Server WSL2 behavior, full task orchestration, and publication remain unverified/out of scope.
