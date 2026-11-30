# MVP-01 Prove supported authentication and execution boundaries

Status: complete for issue #3 under the maintainer-directed macOS evidence waiver. The Windows MXC boundary and lifecycle probes passed; macOS remains untested and required for public release readiness.
Dependencies: None.

## Outcome

Establish supported Codex account/execution evidence for Windows and Linux before treating the boundary as a product capability. Native macOS evidence is waived for this issue only by the maintainer; public release readiness still requires it.

## Read first

- [docs/adr/0003-execution-and-authentication.md](../../docs/adr/0003-execution-and-authentication.md)
- [docs/security/authentication.md](../../docs/security/authentication.md)
- [docs/security/threat-model.md](../../docs/security/threat-model.md)
- [docs/platforms.md](../../docs/platforms.md)

## Acceptance criteria

- [x] Record exact versions for the evaluated Linux and Windows environments and distinguish execution observations from documentation review; record the macOS issue waiver.
- [x] Demonstrate supported ChatGPT login and non-interactive Codex CLI/app-server sessions on Linux without copying credentials into the sandbox.
- [x] Demonstrate the sentinel boundary on Linux and Windows. Linux passed with the documented custom profile. Windows 11 build 26200.9974 passed under the Codex MXC sandbox and the same strict `:root = deny`/`core` environment profile: direct and child reads of both synthetic host canaries were denied, and the sentinel environment variable was absent. The Unicode/spaced workspace was used. macOS execution evidence is waived for this issue only; see ADR 0003. This does not certify macOS for product release.
- [x] Demonstrate full-job interruption and recoverable checkpoint in temporary Linux and Windows app-server supervisor prototypes; fresh app-server processes resumed the stored threads/checkpoints and the worker child stopped. This is not the Altruforge production run state machine.
- [x] Document Windows/macOS/Linux routes and gaps, the maintainer-directed macOS issue waiver, and the remaining macOS/product release-readiness gates.
- [x] Amend ADR 0003 with the Linux and Windows evidence, accept the bounded Codex sandbox research route, and record the macOS issue-only waiver. Production integration and macOS release readiness remain unaccepted.

## Out of scope

A production CLI, a marketplace, additional providers, and certification based only on a green unit test.

## Required handoff

A redacted evidence record in docs/evidence/MVP-01-boundary.md, environment/version matrix, and an ADR outcome. Temporary prototypes are allowed during this future implementation task; do not pass them off as the runtime.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Current handoff (2026-11-29)

See [MVP-01 boundary evidence](../evidence/MVP-01-boundary.md). Linux evidence includes supported login, non-interactive CLI/app-server v2 turns, strict-profile sentinel/environment denial, and temporary app-server cancellation/checkpoint/recovery. Windows 11 Pro build 26200.9974 on VirtualBox 7.2.22 passed the documented MXC compatibility command and, from a non-elevated user session, the same strict profile's canary/environment boundary plus app-server cancellation, child termination, and fresh-process checkpoint/thread resume on a Unicode/spaced path. WSL was not used; after the earlier Automatic Repair event both WSL features remain Disabled. The maintainer waives macOS execution evidence for issue #3 only; macOS remains a public release-readiness requirement. MVP-01 is complete within this exception; the Codex evidence is research, not an Altruforge production runtime.

### Task and revision

- Issue: [#3](https://github.com/Lephiziel/altruforge/issues/3).
- Branch: `research/mvp-01-boundary-evidence`.
- Probe source revision: `f764ae4` for the initial platform trials; the review-fixed app-server client was then retested on Windows with Codex CLI `0.171.0` as recorded in [the evidence report](../evidence/MVP-01-boundary.md). Documentation status update is in the current PR revision.

### Resulting behavior and changes

This change records actual Linux and Windows provider, app-server v2, native sandbox, cancellation, and checkpoint/session-recovery observations, plus supplementary Docker isolation. ADR 0003 accepts the documented Codex `workspace-only` profile on Linux and Windows MXC for this research task; it does not accept an Altruforge runtime implementation or certify macOS. Platform documentation distinguishes Codex native agent sandboxing from Docker-based verification.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `codex login status` and non-interactive `codex exec --json` | Arch Linux x86_64, Codex CLI 0.171.0 | Login via ChatGPT reported; non-interactive turn returned the expected response. |
| Home-file and environment canaries under `workspace-only` profile | Arch Linux, bubblewrap 0.13.1 | Direct and child file reads denied; environment canary absent from command and child. |
| Temporary app-server JSON-RPC v2 handshake, turn, and sandboxed canary call | Arch Linux, Codex CLI 0.171.0 | PASS; profile denied canaries and filtered environment marker. No Altruforge adapter was involved. |
| Temporary app-server cancellation and fresh-process recovery | Arch Linux, Codex CLI 0.171.0, JSON-RPC v2, Python 3.14.10 | PASS; outside-workspace checkpoint persisted before work, `turn/interrupt` stopped the child, and fresh app-server `thread/resume` restored the conversation/checkpoint. Probe scripts require Python 3.10+. Not an Altruforge runtime. |
| Independent Codex CLI process-group interruption | Arch Linux, Codex CLI 0.171.0 | `SIGINT` stopped the observed child host process; temporary marker persisted; `codex exec resume` succeeded. |
| Restricted Docker container canaries | Docker Engine 29.10.0, Linux/amd64 | Host canaries, Docker socket, network, and writes inaccessible under the recorded limits. Not connected to Codex tools. |
| Windows MXC compatibility and strict-profile boundary | Windows 11 Pro build 26200.9974/AMD64, VirtualBox 7.2.22, Codex CLI 0.171.0, Python 3.14.10 | Documented MXC command returned `MXC_OK`/exit 0. Non-elevated app-server v2 turn completed under `workspace-only` (`:root = deny`); direct/child canary reads denied and environment marker absent in command/child. |
| Windows cancellation and checkpoint recovery | Same Windows/MXC environment | PASS from a non-elevated user session: full tool job interrupted; turn status `interrupted`; child PID stopped; workspace checkpoint marker survived; fresh app-server resumed the thread and external checkpoint (`resumed`). Temporary probe only, not production runtime. |
| App-server client regression tests | Linux, Python 3.14.10 | PASS, four `unittest` tests: notification retained across RPC response; failed terminal status does not mark interruption; mismatched thread/turn rejected; expected completion statuses accepted. |
| Windows WSL2 route availability and recovery | Windows 11 Pro VM in VirtualBox 7.2.22 | WSL optional features remain disabled after a prior enable/restart entered Automatic Repair. Elevated read-only queries confirmed both are `Disabled`; `wsl.exe --status` reported WSL is not installed; `--version` and `--list --quiet` timed out. No feature state changed and no WSL distribution was installed; the successful Windows boundary used MXC instead. |
| `npx --yes markdownlint-cli2 '**/*.md'` (markdownlint-cli2 0.24.2) | Linux | PASS, 61 files, zero issues. |
| Documentation workflow's pinned `check-jsonschema==0.39.0` schema/fixture commands | Linux, Python 3.14.10 | PASS for all schemas and project, report, event, and lease fixtures. |

### Boundaries and dependency handoff

The live provider/session, Linux strict boundary, and cancellation/checkpoint/recovery criteria are met in temporary prototypes. Windows now also passes the strict MXC boundary and lifecycle probes; the earlier elevated and unelevated failures remain documented and were not bypassed. Per maintainer direction, macOS is waived for issue closure only and remains an explicit public release-readiness requirement. MVP-01 issue #3 is complete under that exception. Do not treat the evidence as an implemented Altruforge runtime or unblock claims requiring macOS/product integration evidence.

### Review notes

The candidate was amended based on observed failure of default `workspace-write` and observed success of the documented `workspace-only` profile on Linux. The profile is beta; no platform portability or production integration claim is made. No credentials or raw canary contents are committed.
