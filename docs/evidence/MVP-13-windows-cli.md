# MVP-13 native Windows CLI evidence

## Task and revision

- Task: [MVP-13](../tasks/MVP-13.md), issue [#15](https://github.com/Lephiziel/altruforge/issues/15).
- Revision: `b10fc6dd40ef879ece7018928621d5bb1b588d34`.
- Date: 2026-12-16.
- Review: not independently reviewed.

## Environment

- Windows VM `windows11-dev`, reached over SSH through libvirt.
- Reported OS version: `Microsoft Windows NT 10.0.26300.0`; `Get-ComputerInfo` reported Windows 10 Pro, version 2009, build 26300, 64-bit. This build's product branding is inconsistent; it is recorded as reported rather than inferred to be a retail Windows 11 release.
- Go `1.27.3 windows/amd64`.
- Git `2.56.1.windows.1`.
- Repository cloned at the tested revision above.

## Commands and observations

| Command or scenario | Result |
| --- | --- |
| `go test ./... -count=1` | PASS on native Windows/amd64; all Go packages completed |
| `go vet ./...` | PASS |
| Build CLI, then `init` and `validate --json` in `%TEMP%\altruforge smoke Ω with spaces` | PASS; disabled manifest created and validated; Unicode/spaced path handled |
| `status --json` | PASS; valid empty persisted-run response |
| `doctor --json` | Expected exit 4 with structured JSON: Git found; GitHub CLI, Codex, and Docker not installed; no false-ready result |

The CLI smoke commands were run from the cloned checkout using the Windows-built executable. The native Go test suite also exercised platform-specific package tests.

## Limitations

- This Windows VM does not currently have GitHub CLI, Codex CLI, or Docker installed. No supported account sign-in or live task-to-Draft-PR contribution was run.
- This is native Windows CLI/test evidence, not Windows executor or full contribution lifecycle evidence.
- The VM's OS branding/build does not establish support for every Windows 11 release.
- Per maintainer direction on 2026-12-16, native macOS execution evidence is waived for MVP-13 task acceptance. This task-specific waiver does not alter the separate public-release platform policy.

## Follow-up Windows executor diagnostic

- PR workflow run [49792132371](https://github.com/Lephiziel/altruforge/actions/runs/49792132371): Ubuntu and Windows application checks passed; Linux executor integration passed. The Windows WSL executor integration failed in `TestDockerIntegrationRunAndCancellation` before opening its run store: the Docker version query through `docker-wsl.exe` exceeded 30 seconds. Immediately afterward, the workflow's direct `docker version` inside WSL succeeded against Docker Engine `29.1.3`. This is tracked in [Issue #42](https://github.com/Lephiziel/altruforge/issues/42); the logs do not establish a root cause.
- To investigate on the maintainer VM, WSL and VirtualMachinePlatform optional features were enabled and Windows was rebooted. The guest then stopped responding to SSH and its captured console remained at the TianoCore/Windows Boot Manager screen. A libvirt reset did not restore SSH access. The VM requires manual console recovery; no disk image or snapshot rollback was attempted.
