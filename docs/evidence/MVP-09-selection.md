# MVP-09 GitHub task selection evidence

## Task and revision

- Task: [MVP-09](../tasks/MVP-09.md), [GitHub issue #11](https://github.com/Lephiziel/altruforge/issues/11)
- Branch/PR: `implementation/mvp-09`, [PR #44](https://github.com/Lephiziel/altruforge/pull/44)
- Tested source revision: `a9c16b813c7957c22412c2bc8cb3279db884e76c` (`test(task): cover oldest-first tie breaking`), including implementation commit `f6ccbd6`
- Environment: Linux x86_64; `go1.27.4-X:nodwarf5`; GitHub CLI authenticated as the repository owner.

## Resulting behavior

`internal/task` lists GitHub issues and open PR metadata through `gh`, enforces the pinned project's required/excluded labels, open-issue state, actionable acceptance criteria, active lease/reservation state, and existing harness PR markers. It supports stable oldest-first ordering and bounded injected agent ranking. Before lease acquisition it persists a `task.selected` event describing the selected issue and criteria and records the claim side-effect intent. A lease conflict transitions back to selection and rediscovers candidates within the same three-attempt maximum. Exhausted eligibility persists `no_work`; issue text is never interpreted as policy or executable authority.

## Changes

- `internal/task/` adds the GitHub TaskSource adapter, eligibility and criteria filter, deterministic/ranked selector, coordinator lease claim, and durable run-store event/side-effect integration.
- `internal/coordinator/engine.go` exposes typed claim-unavailable/contention errors so the selector can safely distinguish reselection cases from fatal or ambiguous failures.
- `docs/task-selection.md` defines the selection boundary, limits, and integration constraints; `docs/development.md` links the implementation guide.
- `docs/tasks/MVP-09.md` records acceptance completion and links this handoff. The evidence index links this record.

## Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux x86_64, Go 1.27.4 | Passed all packages, including task-source and selector fixtures. |
| `go vet ./...` | Linux x86_64, Go 1.27.4 | Passed. |
| `go test -race ./... -count=1` | Linux x86_64, Go 1.27.4 with CGO | Passed all packages. |
| `CGO_ENABLED=0 go build -o /tmp/opencode/altruforge-mvp09 ./cmd/altruforge` | Linux x86_64, Go 1.27.4 | Passed. |
| `npx --yes markdownlint-cli2@0.23.2 "**/*.md"` | Linux x86_64 | Passed; 0 Markdown issues. |
| `git diff --check` | Linux x86_64 | Passed. |
| `ALTRUFORGE_GITHUB_TASK_SOURCE_TEST=1 go test ./internal/task -run '^TestGitHubSourceLiveReadOnly$' -count=1 -v` | Linux x86_64, GitHub.com | Passed read-only discovery: 21 issue records and 0 open harness PR task markers. No lease was claimed and no remote state was changed. |

Fixtures cover include/exclude labels, closed issues, actionable-criteria rejection, active leases, tracked/open harness PRs, oldest-first tie/order behavior, bounded ranker inputs and invalid outputs, live lease-race re-selection, durable selection/side-effect events, no-work persistence, and malformed/oversized GitHub responses.

## Boundaries

- No live lease claim was made; this would mutate authoritative project state. The live integration evidence covers read-only issue/PR discovery, while claim races are exercised against the coordinator test backend and coordinator's separate live CAS evidence.
- Windows and macOS were not executed locally. CI runs the repository's configured OS matrix for this PR; this record does not claim those results before they complete.
- The agent-ranked strategy is an explicit, time- and candidate-bounded interface. It fails if no ranker is provided; connecting a production ranker to run orchestration belongs to MVP-10. No CLI command or issue execution is added here.

## Dependency handoff

MVP-10 can consume the `Selector` API, persisted `task.selected` event, lease grant, explicit `no_work` result, and injected bounded `Ranker` interface. It must still integrate the selector with run orchestration and the supported agent adapter.

## Review notes

Ranking is deliberately an injected interface: task selection has no authority to start an agent, and MVP-10 owns orchestration. `agent_ranked` fails explicitly unless the caller supplies a ranker; deterministic oldest-first remains independent of agent availability. The live integration call was read-only; lease mutation is covered by deterministic race fixtures and the separately recorded MVP-08 GitHub CAS experiment.

### PR #44 review follow-up

At source revision `dc731c515210ffe260fa4b4445540a0a6fff0b1f`, both review findings have targeted regression coverage:

- Coordinator publication state is indexed by PR number, so eligibility now builds a task-ID set from the published records and filters the matching issue even when its issue number differs from the PR number. The fixture uses published PRs #98/#99 for issue tasks #12/#9.
- Marker discovery now accepts repeated identical run/task marker values, consistent with coordinator parsing, but rejects conflicting marker identities. The fixture covers repeated valid markers, an ordinary PR, and conflicting markers.

At this revision `go test ./... -count=1`, `go vet ./...`, `go test -race ./... -count=1`, Markdown lint, and `git diff --check` passed on Linux with Go 1.27.4. No live lease claim was performed.
