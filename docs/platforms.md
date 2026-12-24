# Platform targets

## Host versus build target

The first public MVP targets the documented Linux amd64 route under [ADR 0005](adr/0005-linux-amd64-first-release.md). Windows, macOS, and Linux arm64 remain experimental until individually qualified. Their unavailable live hosts do not block Linux MVP-15 or the first release. Existing cross-platform application/package CI remains enabled and is credited only for what it exercises. The execution profile builds and tests Linux-compatible projects; a macOS host does not imply an Xcode build environment.

| Host target | CLI release target | Codex command sandbox route | Verification status |
| --- | --- | --- | --- |
| Windows 11 | Experimental amd64 | Codex native Windows sandbox with a least-privilege permission profile when using PowerShell; WSL2 uses the Linux sandbox. Docker Desktop Linux containers are a target executor route. | MVP-01 boundary research, application tests, and package smoke exist. A full authenticated task-to-Draft-PR run remains unverified; hosted WSL Docker timeout is tracked in Issue #42. |
| macOS supported by the selected Codex release | Experimental arm64 and amd64 | Codex native Seatbelt sandbox with a least-privilege permission profile. Docker Desktop Linux containers are a target route; Colima/QEMU is exercised in CI. | Application/package smoke and Colima/QEMU executor evidence exist; a complete authenticated contribution run and Docker Desktop qualification remain unverified. |
| Linux | amd64 first release; experimental arm64 | Codex native bubblewrap/seccomp sandbox with a least-privilege permission profile; Docker Engine CLI runs verification containers. | [MVP-13](evidence/MVP-13-live-linux.md) records a real Arch Linux x86_64 CLI-to-Draft-PR handoff. It used Linux `7.3.9-arch1-1`, Go `1.27.5`, Git `2.56.1`, GitHub CLI `2.108.0`, Codex CLI `0.171.0`, and Docker Engine `29.10.2`. The [Linux readiness review](release-readiness.md) records the tested limits and remaining comparative questions. Linux arm64 is cross-built only. |

Full-lifecycle evidence currently covers the recorded Arch Linux x86_64 versions and configuration. Ubuntu package smoke and application CI do not establish that same authenticated runtime route. On the current Linux host, Codex CLI 0.171.0, authenticated GitHub/Codex sessions, Docker Engine 29.10.2, and the active `workspace-only` profile were confirmed by `doctor --json` without a model turn. Real self-host Docker checks subsequently passed with the exact maintainer-approved Go module redirect host `storage.googleapis.com` in the allowlist; these check runs are not contribution lifecycle evidence. The precise Linux host route above is observed evidence, not a blanket distribution support claim. Windows arm64 is a later target unless its complete dependency chain is demonstrated.

## Compatibility policy

Minimum OS and provider versions are the intersection of the pinned Go toolchain, coding agent, executor, and authentication requirements. MVP-01 records that matrix; a generic list of OS names is not sufficient.

The Codex adapter supports the exact release `0.171.0` only. Codex CLI `0.178.0` passed Linux app-server startup, JSON-RPC initialization, `thread/start`, login-status, and active profile recognition checks, but was not qualified because live workspace enforcement and cancellation were not observed; live quota and redaction behavior were also not tested. See the [redacted AF-09 capability matrix](evidence/AF-09-codex-cli-compatibility.md). `doctor` and run startup reject `0.178.0`; there is no version range, silent downgrade, or provider billing fallback.

Resolve a container image to an immutable digest and platform before execution. Save both in the checkpoint/report. Resume cannot silently change the image. Native Codex agent sandboxing and Docker-based verification are separate boundaries; passing one does not prove the other.

## MVP-01 observed boundary status (historical)

This section preserves the research outcome and then-current issue/release scope. ADR 0005 supersedes its simultaneous first-release platform requirement; it does not change any observation, waiver, or unsupported-platform result below.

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
- One full task-to-Draft-PR scenario on each supported release route: Linux amd64 for the first release, and each experimental host/architecture before its later promotion.

Cross-compilation alone does not satisfy any execution claim. Evidence is indexed in [docs/evidence](evidence/README.md).
