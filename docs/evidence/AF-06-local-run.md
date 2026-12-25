# AF-06 local candidate run

## Task and revision

- Task: AF-06 · issue [#90](https://github.com/Lephiziel/altruforge/issues/90)
- Branch: `implementation/af-06`
- Base: `593e950daa16b67008aa114145f80858cd9cccd3` (current `main` when the isolated branch was created)
- Tested implementation head: `be99833` (the final PR head adds only this evidence-record update)

## Resulting behavior

Adds a separate `run-local` and `resume-local` path. Local execution requires `--authorize-local` and `--allow-model-use`, one explicit task, a canonical unambiguous HTTPS origin, a pinned local base and enabled policy. It uses a disposable clone outside the source checkout and removes the clone's remote. The public GitHub run remains on its existing selector, lease, fork, and publication route.

A passing local run ends at terminal `candidate_ready`. SQLite retains the run mode, base, policy, task, effective limits, executor identity, candidate and tree digests, verification and independent-review evidence, inspectable diff path, and `publication_authorized: false`. Replacements require `--invalidate-existing`; this marks the old candidate invalid rather than overwriting it. Existing runs migrate to GitHub mode.

## Changes

- `internal/workspace`: local identity checks and isolated, no-remote snapshot preparation; source working changes remain untouched.
- `internal/orchestrator` and `internal/store`: local mode, a non-publication terminal state, migration 3, and local recovery behavior.
- `internal/cli`: separate explicitly authorized local run and resume commands; durable candidate report and status.
- `spec/`, `examples/`, `docs/adr/0007-local-candidate-run.md`, and README: lifecycle, persistence, CLI, schema, example and scoped decision.

## Validation

Environment: Linux amd64, `go1.27.5-X:nodwarf5`. No live Codex turn, GitHub operation, public submission, or release was performed.

| Command or fixture | Observed result |
| --- | --- |
| `python3 scripts/plan.py ready`; `python3 scripts/plan.py brief AF-06` | Passed on the isolated current-main worktree; AF-04/#101, AF-05/#100, and AF-09/#102 were verified merged |
| `go test ./internal/workspace ./internal/orchestrator ./internal/cli ./internal/store -count=1` | Passed |
| Dirty-source pinned-instructions fixture | Passed: policy digest and loaded `AGENTS.md` content remain tied to the base commit |
| Resume without a prepared-workspace checkpoint | Passed: recovery resolves the workspace, writes the verified candidate diff, and persists `candidate_ready` |
| Nested rejected destination (`source/new-parent/nested/worker`) | Passed: containment is rejected before creating any source directory |
| No-GitHub CLI fixture | Uses platform-native executable naming and preserves the host PATH; passed on the local host |
| `go test ./... -count=1` | Passed |
| `go vet ./...` | Passed |
| `python3 scripts/plan.py check` | Passed; 28 cards and dependency graph validated |
| `python3 -m unittest discover -s scripts -p 'test_*.py' -v` | Passed, 16 tests |
| Python JSON Schema Draft 2020-12 meta-validation and local candidate example validation | Passed for all 6 schemas and the new local candidate fixture |
| `git diff --check` | Passed |
| `go build -o /home/lephiziel/.cache/altruforge-af06-cli ./cmd/altruforge`; built `run-local --help` and missing-model-authorization probe | Passed; the unauthorized probe failed closed with exit 4 before repository/provider preflight |
| Workspace process fixture with a failing `gh` executable on `PATH` | Passed; local preparation did not launch GitHub CLI |
| Workspace fixture with dirty tracked and untracked source files | Passed; source was unchanged and uncommitted files were excluded from the disposable base snapshot |
| Orchestrator local fixtures | Passed: stop/cancellation, quota pause, close/reopen and resume to candidate-ready without claim/publication transitions, and expiry failure |
| Store migration fixture | Passed: schema-v2 persisted run/checkpoint survived migration and defaulted to `github`; local runs persisted `local` and rejected publication transitions |
| Candidate persistence fixture | Passed: candidate identity, tree/check evidence, independent review, diff path and false publication authorization persisted |
| `markdownlint-cli2 '**/*.md'` | Not run successfully: `markdownlint-cli2` is unavailable in the environment |

## Boundaries

The Codex/Docker local execution and review path was not exercised end to end because AF-06 development uses controlled fixtures and no live model run was authorized. Linux amd64 is the only tested host. Markdown lint remains unverified locally. The local path accepts only one canonical HTTPS GitHub origin and supports one local run at a time; it does not add contributor approval, publication, credential copying, or additional provider support.

## Dependency handoff

AF-07 can build explicit contributor approval on the immutable local candidate identity and must not infer publication rights from `candidate_ready`.

## Review notes

ADR 0007 is proposed for AF-06 review. The integrator should record acceptance in `docs/plan/queue.json` and tracker #86 after PR review; this branch does not update either acceptance record.
