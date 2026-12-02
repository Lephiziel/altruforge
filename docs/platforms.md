# Platform targets

## Host versus build target

Altruforge's first public MVP must run on Windows, macOS, and Linux. The initial execution profile builds and tests Linux-compatible projects. A macOS host does not imply that the Linux executor can build an Xcode-only project.

| Host target | CLI release target | Codex command sandbox route | Verification status |
| --- | --- | --- | --- |
| Windows 11 | amd64 | Codex native Windows sandbox with a least-privilege permission profile when using PowerShell; WSL2 uses the Linux sandbox. Docker Desktop Linux containers are the executor route. | Windows MXC Codex boundary research passed for MVP-01. PR #41's Windows Server 2025/WSL2 Linux Engine integration attempt currently fails at Ubuntu rootfs checksum verification, before executor tests; Windows live executor evidence remains unverified. |
| macOS supported by the selected Codex release | arm64 and amd64 | Codex native Seatbelt sandbox with a least-privilege permission profile. Docker Desktop Linux containers are the normal executor route; Colima/QEMU is exercised in CI. | Live Linux executor integration passed on a macOS-hosted arm64 runner with Colima/QEMU in [PR workflow run 46244595631](https://github.com/Lephiziel/altruforge/actions/runs/46244595631); this does not certify Docker Desktop itself. MVP-01 issue closure waiver does not certify macOS. |
| Linux | amd64 and arm64 | Codex native bubblewrap/seccomp sandbox with a least-privilege permission profile; Docker Engine CLI runs verification containers. | Codex boundary research and Docker executor integration observed on Arch Linux x86_64 only; no Ubuntu 24.04 reference-host run or end-to-end Altruforge runtime. |

Ubuntu 24.04 amd64 is the initial Linux reference environment. Other distributions and architectures require declared evidence before being described as verified. Windows arm64 is a later target unless the complete dependency chain is demonstrated.

## Compatibility policy

Minimum OS and provider versions are the intersection of the pinned Go toolchain, coding agent, executor, and authentication requirements. MVP-01 records that matrix; a generic list of OS names is not sufficient.

Resolve a container image to an immutable digest and platform before execution. Save both in the checkpoint/report. Resume cannot silently change the image. Native Codex agent sandboxing and Docker-based verification are separate boundaries; passing one does not prove the other.

## MVP-01 observed boundary status

[MVP-01 evidence](evidence/MVP-01-boundary.md) records Codex CLI `0.171.0` on Arch Linux rolling (kernel `7.3.5-arch1-1`, x86_64), with a `workspace-only` permissions profile and bubblewrap `0.13.1`. Host-home canaries and a custom environment sentinel were denied to command and child processes under that profile. Default `workspace-write` did not deny them. A temporary JSON-RPC v2 app-server probe invoked the canary, interrupted a long-running tool job, and resumed its external test checkpoint and thread from a fresh app-server process. The production Altruforge adapter/run state machine remains unimplemented. The profile is documented as beta.

The documented Windows routes are Windows-native PowerShell sandboxes (MXC, elevated, or unelevated) and WSL2/Linux; macOS Seatbelt routes are documented but not exercised here. [MVP-01 evidence](evidence/MVP-01-boundary.md) records actual Windows execution: on Windows 11 Pro build `26200.9974`/AMD64, Codex CLI `0.171.0` passed the documented MXC compatibility command and the strict `:root = deny`/`core` environment profile through a non-elevated app-server session. Direct and child reads of synthetic host canaries were denied; the environment sentinel was absent from both. App-server cancellation stopped a long-running child, preserved the external test checkpoint, and resumed the thread/checkpoint from a fresh server. Earlier unelevated/elevated failures and the WSL recovery incident remain documented; WSL optional features are disabled and were not used for the passing route. The MXC route is an observed Codex research mechanism, not an Altruforge production adapter or certification of the Windows version matrix. The maintainer waives macOS execution evidence for MVP-01 issue closure only; macOS remains a public MVP/release-readiness requirement and is not certified by this exception. Documentation coverage or partial VM tests do not certify the OS/version matrix.

## Required platform evidence

- Installation and dependency discovery.
- Supported account login and logout.
- Paths containing spaces and non-ASCII characters.
- Non-interactive agent start, event handling, and failure.
- Termination of the entire job, not only its parent process.
- Restart and explicit resume after interruption.
- Credentials and unrelated personal files inaccessible to worker code.
- One full task-to-Draft-PR scenario on each host OS.

Cross-compilation alone does not satisfy any execution claim. Evidence is indexed in [docs/evidence](evidence/README.md).
