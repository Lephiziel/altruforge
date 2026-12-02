# MVP-07 Windows WSL2 live executor evidence

## Task and revision

- Task: MVP-07, [Issue #9](https://github.com/Lephiziel/altruforge/issues/9).
- Branch: `implementation/mvp-07-executor`.
- Tested source revision: `04206df` (`fix(executor): expand bounded build scratch`).
- Environment: maintainer-provided Windows VM accessed over `ssh windows-dev`; not a GitHub-hosted runner and not Docker Desktop.
- Date: 2026-12-01.

## Environment

| Component | Observed version / configuration |
| --- | --- |
| Windows | `Microsoft Windows 11 Pro`, build `10.0.26300.9974`; `Get-ComputerInfo` also reports `WindowsProductName=Windows 10 Pro`, so both values are retained rather than inferred |
| VM | QEMU/KVM on Arch Linux, Intel host-passthrough, 6 vCPU, 12 GiB RAM (maintainer-provided configuration) |
| Native Windows Go | `go1.27.3 windows/amd64` |
| Native Windows Git | `2.56.1.windows.1` |
| WSL | `3.0.5.0`; WSL2 default; kernel `6.18.58.1-1`; WSLg `1.0.79` |
| Distribution | Ubuntu `24.04.5 LTS`, WSL name `altruforge`, default user `zahar`, systemd enabled and running |
| Docker Engine in WSL | Ubuntu `docker.io` package `29.1.3-0ubuntu3~24.04.2`; client/server `29.1.3`, Linux/amd64 |
| Nested virtualization | VMX exposed in `/proc/cpuinfo`; `/dev/kvm` available to the `kvm` group; `kvm-ok` reported `KVM acceleration can be used`; QEMU `8.2.2` started with `-accel kvm` and was intentionally terminated by a 3-second timeout |

SSH identity and administrative check passed: `whoami` returned `windows\zahar`; the Windows principal check returned `True` for Administrator.

## Commands and results

All repository commands below ran from the native Windows clone `C:\Users\zahar\source\altruforge`, at the tested revision above.

| Command or scenario | Result |
| --- | --- |
| `wsl --list --verbose` | `altruforge` was running with WSL version 2 |
| `wsl -d altruforge -u root -- systemctl is-system-running` | `running` |
| `wsl -d altruforge -u zahar -- docker version` | Client and server `29.1.3`, `linux/amd64` |
| `wsl -d altruforge -u zahar -- docker run --rm hello-world` | PASS; Docker pulled and ran the Linux/amd64 image |
| `go build -o docker-wsl.exe ./internal/executor/testdata/dockerwsl` | PASS, exit 0 |
| Four consecutive `docker-wsl.exe version --format '{{.Client.Version}}\|{{.Server.Version}}'` calls with `ALTRUFORGE_DOCKER_WSL_DEBUG=1` | PASS; each returned `29.1.3\|29.1.3`, exit 0; first cold-start call completed in under 10 seconds |
| `go test ./internal/executor/testdata/dockerwsl -run TestAdapterWorksWithCapturedOutput -count=1 -v` with the adapter path and debug environment set | PASS, exit 0; test duration `8.11s`; this was repeated after a WSL shutdown/start cycle |
| `ALTRUFORGE_DOCKER_INTEGRATION=1 go test ./internal/executor -run '^TestDockerIntegrationRunAndCancellation$' -count=1 -v` with the Windows-to-WSL adapter | PASS, exit 0; 58.495s at `04206df`; covers pinned identity/checkpoint, live resource inspection, Unicode/spaced workspace paths, environment filtering/redaction, deny and allow-list networking, cancellation, and worker cleanup |
| `go test ./...` | PASS, exit 0 on native Windows at `04206df` |
| `go vet ./...` | PASS, exit 0 on native Windows at `04206df` |
| `docker ps -a --filter label=com.altruforge.managed=true` and `docker network ls --filter label=com.altruforge.managed=true` after integration | PASS; no tool-owned containers or networks remained |

The initial test attempt with adapter debug enabled inside the executor test failed in `verifyResourceCapabilities`: adapter diagnostics on stderr were combined with Docker JSON stdout (`invalid character 'd'`). This was a diagnostic-output interaction, not an isolation failure. The CI integration step now leaves adapter debug disabled; standalone adapter and captured-output probes retain debug diagnostics.

## Limitations

- This is live Windows-hosted WSL2 Linux Engine evidence on a local KVM VM. It is not Windows Server 2025 evidence and must not be described as equivalent to GitHub-hosted Windows CI.
- Docker Desktop for Windows was not installed or tested. This evidence does not certify its CLI path translation or lifecycle behavior.
- The workflow's separate GitHub-hosted Windows Server WSL2 timeout is tracked in [issue #42](https://github.com/Lephiziel/altruforge/issues/42); local VM evidence does not make that hosted check pass. The maintainer accepts the local Windows 11/WSL2 host route for Issue #9 closure.
- The maintainer waived a current-revision macOS run as an Issue #9 closure requirement. The CI workflow nevertheless ran it at the current PR head and it passed; this does not certify Docker Desktop or waive MVP-wide release gates.
- This validates the executor package and its Windows-to-WSL test adapter, not a full Altruforge task-to-Draft-PR scenario.
- QEMU nested virtualization smoke test intentionally ended by timeout after KVM acceleration initialized; no nested guest OS was installed or booted.

## Review

Self-recorded from command output and test results on 2026-12-01. No credentials or private keys are included.
