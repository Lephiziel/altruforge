# CLI contract

The commands below are the public interface. Implemented behavior is identified
explicitly; a command that is listed but not implemented must fail closed with
an explanation and must not imply that work was performed.

| Command | Result |
| --- | --- |
| `altruforge doctor [--json]` | Implemented: check Git, GitHub CLI/auth, exact Codex CLI version/auth, Docker Engine resource controls, and the active `workspace-only` profile reported by Codex app-server; this does not certify host isolation on every supported OS |
| `altruforge init [--path PATH] [--repository OWNER/REPO] [--default-branch BRANCH] [--coordinator]` | Implemented: generate a disabled manifest and local instructions; target identity is explicit or read from local `origin`/`origin/HEAD`; optionally generate the pinned caller workflow; never overwrites existing files |
| `altruforge validate [--path PATH] [--json]` | Implemented: validate manifest and referenced instructions without running project code |
| `altruforge auth github` | Implemented: invoke GitHub CLI's supported browser flow |
| `altruforge auth codex` | Implemented: invoke Codex's supported sign-in flow |
| `altruforge auth status [--json]` | Implemented: query supported GitHub CLI and Codex login status without printing credentials |
| `altruforge auth logout <backend>` | Implemented: explain that shared user-owned sessions require explicit logout through their owning tool |
| `altruforge projects add <owner/repo>` | Implemented: register a selection in local user configuration |
| `altruforge projects list [--json]` | Implemented: list locally selected projects |
| `altruforge projects remove <owner/repo>` | Implemented: remove a local selection without altering upstream |
| `altruforge run <owner/repo> [--max-duration 30m] [--max-attempts 2] [--json]` | Implemented and covered by process fixtures and a recorded Linux live handoff: preflights dependencies, selects/leases a permitted task, prepares a pinned workspace, runs Codex and isolated checks, then attempts idempotent Draft PR handoff |
| `altruforge status [run-id] [--json]` | Implemented: read local durable run state and persisted Draft PR handoff metadata |
| `altruforge resume <run-id> [--json]` | Implemented and covered by process recovery fixtures: revalidates the saved run and resumes only a paused run |
| `altruforge stop <run-id> [--json]` | Implemented and covered by process termination fixtures: requests cancellation from a live owner and waits for its lock release; a paused publication remains resumable for ambiguous-effect reconciliation |

The first release targets Linux amd64 under [ADR 0005](../docs/adr/0005-linux-amd64-first-release.md). Windows/macOS and Linux arm64 remain experimental; unavailable live hosts for those targets do not block Linux MVP-15 acceptance.

These runtime commands are not fully release-certified. Linux live
task-to-Draft-PR handoff and deterministic process-tree/recovery fixtures are
recorded; contribution-quality and remaining Linux release gates are pending.
Experimental-host qualification is separate. A capability failure must fail
closed; `doctor` is not evidence that a contribution run is ready unless every
required check is explicitly available.

## Interaction

Initial account and dependency setup may require user action. After a contributor starts a permitted run, task selection is announced without a routine confirmation prompt.

A materially ambiguous task is skipped or blocked according to policy. The tool does not keep asking the contributor to make the maintainer's product decisions.

## Output and exit codes

JSON mode sends versioned structured output/events to stdout and human diagnostics to stderr. It must be usable without a TTY.

`init` is local file generation only. It does not activate a project, access
GitHub, start Docker, sign in, or invoke a model. When the repository or default
branch cannot be determined from local Git metadata, pass `--repository` and/or
`--default-branch`; generation fails rather than substituting an example value.
Automatic origin discovery accepts GitHub HTTPS, SSH, git, and SCP-style URLs
only; an unknown host (including GitHub Enterprise) requires an explicit
`--repository owner/name`. Origin URL credentials are never included in
diagnostics. The default branch is validated as a Git branch ref before any
files are written; invalid configuration exits with code 2.
`--coordinator` writes `.github/workflows/altruforge-coordinator.yml` with
matching immutable pins. Review that pinned source and configure GitHub branch
protection and Actions permissions separately before adding the workflow.
Generation is exclusive: any target-file collision or write failure is an error,
and files created earlier in that invocation are removed on failure.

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
