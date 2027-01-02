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
| `altruforge run <owner/repo> [--max-duration 30m] [--max-attempts 2] [--json]` | Implemented: preflights dependencies, selects/leases a permitted task, prepares a pinned workspace, runs Codex and isolated checks, then stops at `awaiting_consent` by default; only explicit `publication.mode: legacy_auto` attempts immediate idempotent Draft PR handoff |
| `altruforge review-publication <run-id> [--json]` | Implemented: displays the exact immutable base-to-result diff, upstream and contributor-fork target, effective run/project/executor/check limits, observed checks, independent-review summary, warnings and disclosure; performs no publication request |
| `altruforge recover-publication <run-id> [--json]` | Implemented: for the same verified GitHub candidate awaiting consent, revalidates actor, task, policy, immutable result, checks/review and publication effects, then requests a fenced fresh coordinator generation; never resumes execution or submits publication |
| `altruforge submit-publication <run-id> --approve DIGEST [--json]` | Implemented: explicit consent bound to authenticated actor, lease generation, base, immutable result/tree, policy and target; revalidates current base/policy and live coordinator authority before idempotent publication |
| `altruforge cancel-publication <run-id> [--json]` | Implemented: cancels a waiting candidate without contacting the forge |
| `altruforge run-local <repository-path> <task-id> --authorize-local --allow-model-use --task TEXT [--invalidate-existing] [--json]` | Local-only mode: requires explicit local and model-use authorization, pins the local base and reviewed policy, uses a disposable no-remote workspace, and stops at `candidate_ready` with independent review evidence and an inspectable diff; never selects or claims GitHub work and never publishes. A replacement requires explicit invalidation of the prior local record |
| `altruforge preview <owner/repo> [--json]` | Implemented: read-only policy, issue, open-PR-marker and coordinator snapshot; displays eligibility and capacity without ranking, claiming, creating a run, preparing a workspace or executing project code |
| `altruforge check --base REV [--json]` | Implemented: independently verify the local tracked, staged and untracked change against policy read from the resolved base; run only checks declared by that base in the controlled executor; never contacts GitHub or a model and never authorizes publication |
| `altruforge status [run-id] [--json]` | Implemented: read local durable run state and persisted Draft PR handoff metadata |
| `altruforge resume <run-id> [--json]` | Implemented and covered by process recovery fixtures: revalidates the saved run and resumes only a paused run |
| `altruforge resume-local <run-id> <repository-path> --authorize-local --allow-model-use [--json]` | Revalidates local repository/base, pinned policy and executor before resuming only a paused local run; an existing `candidate_ready` result is reused, and no GitHub operation is available |
| `altruforge stop <run-id> [--json]` | Implemented and covered by process termination fixtures: requests cancellation from a live owner and waits for its lock release; cancels `awaiting_consent` without a publication request; interrupted publishing remains resumable for ambiguous-effect reconciliation |

The first release targets Linux amd64 under [ADR 0005](../docs/adr/0005-linux-amd64-first-release.md). Windows/macOS and Linux arm64 remain experimental; unavailable live hosts for those targets do not block Linux MVP-15 acceptance.

The [readiness review](../docs/release-readiness.md) accepted the documented
Linux handoff and recovery evidence. The pilot leaves comparative quality and
review cost unresolved. Tagged publication is a separate step.
Experimental-host qualification is separate. A capability failure must fail
closed; `doctor` is not evidence that a contribution run is ready unless every
required check is explicitly available.

The JSON result from `recover-publication` follows
[`publication-recovery-result.schema.json`](schemas/publication-recovery-result.schema.json).
It includes the original base/policy/result identity, prior and fresh
generations, the new consent digest, unchanged execution elapsed time and
attempt count, and the separate bounded authority window.

## Interaction

Initial account and dependency setup may require user action. After a contributor starts a permitted run, task selection is announced without a routine confirmation prompt. In review mode, the contributor reviews the immutable candidate and explicitly submits or cancels publication after execution.

An expired review lease cannot be renewed or resumed. `recover-publication` is an explicit coordinator request for a new generation bound to the same candidate; it may post a single authenticated recovery command to the task issue. It does not imply consent. After a successful adoption, run `review-publication` again and use only its fresh digest for any separately authorized submission. A 600-second recovery authority window is distinct from and does not increase the run's persisted execution allowance or attempt budget. If the coordinator response is ambiguous, rerun the same command to reconcile its saved request; do not edit local or coordinator state.

A materially ambiguous task is skipped or blocked according to policy. The tool does not keep asking the contributor to make the maintainer's product decisions.

## Output and exit codes

JSON mode sends versioned structured output/events to stdout and human diagnostics to stderr. It must be usable without a TTY.

`preview` human output lists the inspected base and coordinator revisions and
server time, enabled state, path grants and denials, selection strategy, project budgets,
required checks, remaining lease/PR capacity, eligible issue numbers and
exclusion counts. For example:

```text
Preview: octo/project
Base revision: 0123456789abcdef0123456789abcdef01234567
Coordinator revision: 89abcdef0123456789abcdef0123456789abcdef
Server time: 2026-12-24T12:00:00Z
Enabled: true
Selection: oldest_first
Permitted paths: internal/**
Denied paths: .github/**
Budgets: active leases 2, open PRs 3, run duration 1800 seconds, attempts 2
Remaining capacity: 1 active lease, 2 open-PR slots
Required checks: [unit]
Eligible issues: [42 47]
Excluded: labels=3, reserved=1
Eligible issues are a snapshot; a later run revalidates before claiming.
```

With `--json`, the same result is a schema-versioned object. A representative
shape is:

```json
{
  "schema_version": "0.1",
  "repository": "octo/project",
  "base_revision": "0123456789abcdef0123456789abcdef01234567",
  "coordinator_revision": "89abcdef0123456789abcdef0123456789abcdef",
  "server_time": "2026-12-24T12:00:00Z",
  "enabled": true,
  "permitted_paths": ["internal/**"],
  "denied_paths": [".github/**"],
  "selection_strategy": "oldest_first",
  "budgets": {
    "max_active_leases": 2,
    "max_open_pull_requests": 3,
    "max_duration_seconds": 1800,
    "max_attempts": 2
  },
  "eligible_issues": [42, 47],
  "excluded": {"labels": 3, "reserved": 1},
  "remaining_capacity": {"active_leases": 1, "open_pull_requests": 2, "available_slots": 1},
  "reason": "Eligible issues are a snapshot; a later run revalidates before claiming."
}
```

Preview never includes issue bodies or credentials. Empty, disabled and full
queues include an actionable reason. Exit code 0 means the snapshot was read
successfully, including when there are no eligible issues. Exit 2 means invalid
arguments or policy; exit 4 means required read access is unavailable; exit 5
means the snapshot could not be read completely or coordinator state is invalid.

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

`check` resolves `REV` to a full commit object ID and reads the manifest and
instruction files from that commit, never from the working tree or index. The
candidate consists of tracked working-tree contents (including staged and
unstaged changes), staged additions, and non-ignored untracked regular files.
Tracked deletions are included. Ignored untracked files are excluded. A path
that is out of reviewed scope, changes reviewed policy or verifier controls,
cannot be read as a regular in-repository file, or cannot be represented safely
is rejected before execution. The index and original checkout are not modified.

The candidate is copied into a private immutable-by-verification workspace;
the controlled executor runs only the exact check argv and limits from the
base-pinned manifest. Checks never run through a host shell. If Docker isolation
or required resource controls are unavailable, execution evidence is
`unavailable` and the command fails closed. Candidate identity is checked
before and after each check. A candidate mutation invalidates the report and
does not modify the source checkout. Detected CI workflows and repository
instructions are data and are not automatically executed.

The JSON report uses `spec/schemas/local-check-report.schema.json`. Each check
has exactly one state: `passed`, `failed`, or `unavailable`; an unavailable
exit code is null and cannot satisfy a required check. A configured AF-03
regression comparison is separate comparative evidence and cannot change the
required-check verdict. A passing local check means only that the reported
checks passed for the identified local candidate. It is not a trusted upstream
attestation, maintainer approval, lease, or authorization to publish.

Exit code 0 means every required configured check passed. Exit code 2 means
invalid arguments, base, policy, or candidate scope. Exit code 4 means
isolation or required evidence is unavailable. Exit code 5 means a configured
required check failed or candidate integrity could not be maintained.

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
