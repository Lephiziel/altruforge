# MVP-12 Implement idempotent Draft PR publication

Status: implementation and dedicated-repository lost-response integration complete.
Dependencies: [MVP-05](MVP-05.md), [MVP-08](MVP-08.md), [MVP-10](MVP-10.md), [MVP-11](MVP-11.md)

## Outcome

Hand off one immutable verified result through the contributor fork without duplicate PRs on ambiguous retries.

## Read first

- [spec/coordination.md](../../spec/coordination.md)
- [spec/verification.md](../../spec/verification.md)
- [spec/run-lifecycle.md](../../spec/run-lifecycle.md)

## Acceptance criteria

- [x] Check lease generation, actor, base/policy, and immutable verified result before publication. The runtime adapter must implement the `Authority` contract against the authoritative coordinator.
- [x] Persist publication intent and stable run/task markers before contacting GitHub.
- [x] Reconcile a fork branch/PR by stable run/task markers after an ambiguous response; a timeout is not treated as proof of failure.
- [x] Use coordinator fencing and reconciliation to prevent duplicate authorized publication; test concurrent/replayed requests. Publication validates the current lease using GitHub's server Date, submits the existing trusted coordinator command, and waits for the coordinator's durable published record. Local replay/concurrency and coordinator API protocol fixtures are tested.
- [x] Create a Draft PR with task, scope, checks, limitations, AI assistance, and immutable references; use only the Draft creation path, with no auto-merge option.
- [x] Return `awaiting_review` with the actual PR link and an upstream-check status of `unknown` unless supplied by the Forge adapter; end the active run.

## Out of scope

Merging, automatically answering review feedback, and attributing work to a pooled subscriber account.

## Required handoff

Dedicated-repository integration evidence including a lost-response scenario and observed idempotency behavior.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Implementation handoff (2026-12-12)

### Task and revision

- Task: MVP-12, [Issue #14](https://github.com/Lephiziel/altruforge/issues/14).
- Branch: `implementation/mvp-12-publication-pr`.
- PR: [#48](https://github.com/Lephiziel/altruforge/pull/48).
- Revision: `69f992b` plus bounded Git cancellation review fix pending push.

### Resulting behavior

- `internal/publish` accepts a caller-supplied verified result only when the durable run checkpoint matches task, selected lease identity/generation/actor, base, policy, result SHA/tree digest, passing required checks, and non-blocking independent review.
- `GitHubAuthority` independently verifies the authenticated CLI account and current coordinator lease using the GitHub response `Date`, then delegates final fenced registration to the trusted issue-comment workflow and waits until its state branch records the exact publication. GitHub API calls are delegated to `gh api`; the adapter does not invoke `gh auth token` or handle the credential.
- Publication is checkpointed as an idempotent `draft_pr` side effect before GitHub writes. It moves the paused run to `publishing`, reconciles by stable run/task markers before retrying, and persists the actual PR link/head with `awaiting_review` only after coordinator registration succeeds.
- `GitHubForge` isolates the verified Git objects into publisher-owned temporary Git metadata, disables system/global config and hooks, uses an explicit validated fork URL and GitHub CLI credential helper, and pushes the exact result commit to a deterministic branch. It calls only `gh pr create --draft`. PR descriptions include scope, checks, limitations, AI-assistance disclosure, stable markers, base/result/tree/policy references, and explicitly state that auto-merge is not enabled.
- An ambiguous PR-create response leaves the durable intent and `publishing` state intact. A retry finds and validates the existing PR before any additional PR creation. Unknown upstream checks remain `unknown`.
- Startup recovery may pause an interrupted publication; retry records a fresh `paused -> publishing` journal transition while retaining the same stable external side-effect intent. Closed or merged PRs with the run/task markers are reconciled and block duplicate creation.
- Renamed contributor forks are accepted only after the authority adapter verifies the authenticated numeric owner and the fork's upstream parent through GitHub repository metadata.

### Changes

- Added `internal/publish` publisher, GitHub CLI/Git adapter, and issue-comment coordinator adapter.
- Allowed the durable `paused -> publishing` transition used by explicit publication after MVP-10/MVP-11 verification.
- Added regressions for lost response reconciliation, durable startup recovery, closed-PR retry, hostile worker Git configuration, renamed forks, replay, same-process concurrent calls, stale authority, mismatched immutable verification metadata, and cross-task completed-result replay.
- Git command cancellation terminates the Git process tree and bounds inherited-pipe draining with `WaitDelay`; a stalled local HTTP transport regression confirms cleanup returns within five seconds without waiting for the server response.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux amd64, local Go toolchain | PASS |
| `go test -race ./... -count=1` | Linux amd64, local Go toolchain | PASS |
| `go vet ./...` | Linux amd64, local Go toolchain | PASS |
| `git diff --check` | Linux checkout | PASS |
| Lost-response/replay fixture | Linux amd64, fake Forge and durable-shaped journal | PASS: retry reconciles the already-created PR and does not create another |
| Concurrent same-run publisher fixture | Linux amd64 | PASS: calls serialize and create one PR |
| Coordinator API protocol fixtures | Linux amd64, `httptest` without bearer-token forwarding | PASS: server-Date lease fencing, actor identity, trusted publish comment, authoritative registration replay, missing-Date rejection, and no Authorization header |
| GitHub CLI API transport | Linux amd64, fake input runner | PASS: method/path/body delegation through `gh api`, HTTP response parsing, and credential-free arguments/body |
| Read-only live GitHub API transport | Linux amd64, existing authenticated `gh` session | PASS: `ALTRUFORGE_GH_API_INTEGRATION=1 go test ./internal/forge/github -run '^TestAPITransportLiveReadOnlyAuthentication$' -count=1 -v`; `/user` returned a valid account ID without exposing credentials |
| GitHub Forge command fixtures | Linux amd64, fake `gh`/Git runners | PASS: immutable SHA push with hooks disabled, deterministic fork branch, Draft-only creation, strict PR reconciliation |
| Isolated Git push configuration boundary | Linux amd64; local Git fixture, no network/credentials | PASS: hostile workspace remote, URL rewrite, and credential helper do not control the publisher-owned clone or explicit fork push destination |
| Startup recovery and closed-PR retry | Linux amd64; actual SQLite run store and publisher fixtures | PASS: recovered publication reaches `awaiting_review` without a second create; closed prior PR blocks re-creation |
| Renamed contributor fork | Linux amd64; authority HTTP fixture | PASS: authenticated owner ID and GitHub-reported parent are verified without requiring matching fork/upstream repository names |
| Bounded Git cancellation | Linux amd64; real Git subprocess and stalled loopback HTTP endpoint | PASS: cancellation starts only after the handler confirms transport readiness, then returns within the 5-second cleanup bound without releasing the handler |
| Completed-publication replay review regression | Linux amd64 | PASS: replay now requires matching run and task IDs as well as result SHA/tree digest |
| Dedicated GitHub repository integration, including live lost response | Linux amd64; `SkinyFlash/test`, GitHub Actions, contributor fork | PASS: clean scenario on PR #5 deliberately discarded the first successful create response; retry found the same Draft PR, coordinator recorded it once, and `awaiting_review` report validation passed |
| Live integration command | Linux amd64; authenticated `gh` session, disposable `SkinyFlash/test` fixture | PASS: `ALTRUFORGE_PUBLISH_LIVE=1 ALTRUFORGE_PUBLISH_TEST_REPOSITORY=SkinyFlash/test ALTRUFORGE_PUBLISH_TEST_RUN_ID=run_527e63c07c3d4da092a6cbfa3ffba8bc ALTRUFORGE_PUBLISH_TEST_TASK_ID=github:SkinyFlash/test#4 go test ./internal/publish -run '^TestGitHubPublicationIntegration$' -count=1 -v` |
| Coordinator workflow runs | GitHub Actions, `SkinyFlash/test` | PASS: claim run [#48709607837](https://github.com/SkinyFlash/test/actions/runs/48709607837); publication registration run [#48709721190](https://github.com/SkinyFlash/test/actions/runs/48709721190) |
| Live handoff | Public upstream and personal contributor fork | PASS: [Draft PR #5](https://github.com/SkinyFlash/test/pull/5), head `4d39295e8a7b09a37629eea16b5b9bbdb573f872`, base `6bbd113b14286c49027edae4211e44d52345c049`, lease generation 1; authoritative coordinator state contains the matching published record and no active lease/reservation |

### Boundaries

- CLI/orchestrator composition remains for MVP-13. `Publisher` requires a caller to provide verified `Evidence`, the durable journal, and the GitHub adapters.
- `GitHubForge` reports upstream checks as `unknown`; no upstream CI result was inferred from the PR state.
- Native Go and live publication checks were run on Linux amd64 only. Windows and macOS execution remain unverified for this task revision.
- The pinned reusable workflow in Altruforge's current main revision references an unavailable `actions/setup-go` SHA. The dedicated test repository therefore used an equivalent test-only workflow with the same reviewed coordinator source SHA, target-base checkout, least-privilege token, and a verified immutable `setup-go` SHA. The production reusable-workflow pin should be corrected separately before relying on that template.
- Creating `ostrovok-hackathon-2026/altruforge-mvp12-integration` was explicitly authorized but GitHub denied `CreateRepository`; no repository was created there. The user then supplied `SkinyFlash/test` and granted write access.
- Same-process calls are serialized. Cross-process retries are reconciled by stable run/task markers, including closed/merged PRs; GitHub uniqueness and coordinator registration remain the upstream fencing layers.
- The original PR #48 revision obtained the contributor's token through `gh auth token`; that implementation contradicted the GitHub workspace security contract. The follow-up transport fix replaces the token extraction with `gh api`, keeping authentication inside GitHub CLI. Trusted GitHub Actions coordinator invocations continue to use their explicitly supplied workflow token.
- PRs #2 and #3 were diagnostic attempts during adapter debugging; both are closed. PR #5 is the clean dedicated integration result used above.

### Dependency handoff

- MVP-13 can consume the publisher API and concrete GitHub adapters; it still owns CLI/orchestrator composition.
- MVP-15 is unblocked for the publication evidence in this handoff, but remains subject to other required platform/end-to-end gates.

### Review notes

- Addressed all four findings on PR #48: startup recovery now records a fresh transition event while preserving the stable side-effect identity; pushes use publisher-owned Git metadata and an explicit fork URL with system/global Git configuration disabled; reconciliation includes closed/merged PRs and persists a blocked outcome rather than recreating them; renamed forks are accepted only after checking the authenticated owner ID and GitHub-reported upstream parent.
- Addressed the follow-up bounded-cancellation finding: Git is launched in a dedicated process group on Unix and canceled as a process tree on Windows; `WaitDelay` bounds inherited output-pipe waits. A real stalled HTTP transport test reproduces and guards the reported behavior.
- Regression tests cover the actual SQLite startup-recovery path, closed-PR retry, hostile worker remote/URL-rewrite/credential-helper configuration without live credentials, and renamed-fork authority validation.
- The dedicated live publication was not repeated for these review fixes; the existing live evidence is PR #5. The corrected Git push boundary is covered by local Git fixtures and PR platform checks.
