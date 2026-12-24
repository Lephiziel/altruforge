# GitHub task discovery and selection

`internal/task` implements the MVP-09 selection boundary. It reads GitHub issues and open PR metadata through the user's authenticated `gh` CLI, applies the pinned manifest's eligibility policy, selects only an eligible issue, and asks the authoritative coordinator for a lease before returning work to a caller.

The read-only `preview` command shares `FilterCandidates` with this selector. It
reports a snapshot of eligible issue numbers and first-match exclusion counts;
it does not rank, reserve, claim, create a durable run, prepare a workspace, or
execute project code. A later `run` performs discovery and filtering again,
then ranks (when configured) and requests its own lease. Preview output is not
an authorization or a promise of selection.

Preview obtains the public repository base, manifest, and declared instruction
files through read-only GitHub API calls. `manifest.LoadFiles` validates those
pinned contents in memory; preview does not clone or create a temporary
checkout. Disabled policy is displayed as disabled instead of being treated as
an authorization to run.

## Eligibility

A candidate must be an open GitHub issue with every configured required label, no configured excluded label, and an explicit `Acceptance Criteria` Markdown heading containing at least one non-empty, non-placeholder list item. Label matching is case-insensitive. Closed issues, issue-shaped PR records, tracked published tasks, tasks with an unresolved coordinator reservation, active leases according to the coordinator's server time, and tasks with an open PR carrying the stable Altruforge run/task markers are excluded.

The issue body is untrusted data. The selector only extracts the criteria list for the selected-scope event and for the injected ranker; issue text cannot change the manifest, labels, task source, selection budget, or execution policy. The parser intentionally requires a heading and list items; prose without this structure is not treated as actionable acceptance criteria.

## Strategies and bounds

- `oldest_first` sorts eligible candidates by creation timestamp and then issue number.
- `agent_ranked` passes no more than 20 already-eligible candidates to the caller-supplied `Ranker`. Its context deadline is capped at 15 seconds, and its result must identify an issue in the bounded set. Missing or invalid rankers fail explicitly; there is no silent fallback to another strategy.
- A selection call makes at most three lease-claim attempts. A coordinator conflict or a task that became unavailable returns the run to selection and repeats discovery within this same count budget. Other errors fail without starting a second claim with a different request identity.
- Preview sorts issue numbers with the same creation-time/issue-number order used by deterministic selection. It reports policy strategy but does not invoke `agent_ranked`; the displayed list is not a prediction of the ranker result.

## Durable handoff

For each candidate attempt, the selector first persists a `task.selected` event containing the issue, extracted acceptance criteria, attempt number, and selection reason. It then persists a GitHub lease side-effect intent before calling the coordinator. A successful claim marks the side effect complete and returns the issue and lease; an expected conflict records the observed outcome and returns the run to selection. If no eligible issue remains, the selector transitions the run to `no_work` and returns `Result.NoWork`; it never fabricates a task.

The selector is a library boundary for run orchestration, not a standalone CLI command. MVP-10 can supply an agent-backed ranker and call it from the run lifecycle. This package does not start implementation or execute issue text.

## Validation

`internal/task` tests cover eligibility fixtures, criteria extraction, deterministic ordering, bounded and invalid ranking, a lease race followed by fresh selection, no-work persistence, event/side-effect ordering, malformed discovery responses, and GitHub-source pagination/marker parsing. An opt-in read-only test exercises issue and PR discovery against GitHub.com:

```sh
ALTRUFORGE_GITHUB_TASK_SOURCE_TEST=1 go test ./internal/task -run '^TestGitHubSourceLiveReadOnly$' -count=1 -v
```
