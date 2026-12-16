# CLI contract

The commands below are the public interface. Implemented behavior is identified
explicitly; a command that is listed but not implemented must fail closed with
an explanation and must not imply that work was performed.

| Command | Result |
| --- | --- |
| `altruforge doctor [--json]` | Implemented: check Git, GitHub CLI/auth, exact Codex CLI version/auth, Docker Engine resource controls, and the active `workspace-only` profile reported by Codex app-server; this does not certify host isolation on every supported OS |
| `altruforge init [--path PATH]` | Implemented: generate a disabled manifest and local instructions, without overwriting an existing manifest |
| `altruforge validate [--path PATH] [--json]` | Implemented: validate manifest and referenced instructions without running project code |
| `altruforge auth github` | Implemented: invoke GitHub CLI's supported browser flow |
| `altruforge auth codex` | Implemented: invoke Codex's supported sign-in flow |
| `altruforge auth status [--json]` | Implemented: query supported GitHub CLI and Codex login status without printing credentials |
| `altruforge auth logout <backend>` | Implemented: explain that shared user-owned sessions require explicit logout through their owning tool |
| `altruforge projects add <owner/repo>` | Implemented: register a selection in local user configuration |
| `altruforge projects list [--json]` | Implemented: list locally selected projects |
| `altruforge projects remove <owner/repo>` | Implemented: remove a local selection without altering upstream |
| `altruforge run <owner/repo> [--max-duration 30m] [--max-attempts 2] [--json]` | Runtime composition is implemented but release acceptance is pending: preflights dependencies, selects/leases a permitted task, prepares a pinned workspace, runs Codex and isolated checks, then attempts idempotent Draft PR handoff |
| `altruforge status [run-id] [--json]` | Implemented: read local durable run state and persisted Draft PR handoff metadata |
| `altruforge resume <run-id> [--json]` | Runtime composition is implemented but recovery acceptance is pending: revalidates the saved run and resumes only a paused run |
| `altruforge stop <run-id> [--json]` | Runtime composition is implemented but full-job termination acceptance is pending: requests cancellation from a live owner and waits for its lock release; a paused publication remains resumable for ambiguous-effect reconciliation |

These runtime commands are not release-certified. Required lifecycle scenarios,
native Windows/macOS execution, and complete process-tree/recovery evidence
remain pending. A capability failure must fail closed; `doctor` is not evidence
that a contribution run is ready unless every required check is explicitly
available.

## Interaction

Initial account and dependency setup may require user action. After a contributor starts a permitted run, task selection is announced without a routine confirmation prompt.

A materially ambiguous task is skipped or blocked according to policy. The tool does not keep asking the contributor to make the maintainer's product decisions.

## Output and exit codes

JSON mode sends versioned structured output/events to stdout and human diagnostics to stderr. It must be usable without a TTY.

| Code | Meaning |
| --- | --- |
| 0 | Requested operation completed, or a run handed off a Draft PR |
| 2 | Invalid arguments or configuration |
| 3 | No eligible work |
| 4 | Missing account, capability, authorization, or required dependency |
| 5 | Execution, verification, or publication failed |
| 6 | Paused by a recoverable condition such as quota exhaustion |
| 130 | Contributor cancellation after job termination |

A CLI parser error must not be confused with the outcome of an already-created run. Persist the detailed outcome even when the process exits.
