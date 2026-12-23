# Development

For post-MVP work, read the [task index](plan/README.md) and [assignment guide](agents/START_HERE.md). From the repository root, `python3 scripts/plan.py check` validates the engineering graph and `python3 scripts/plan.py ready` lists locally unblocked work. These commands do not call the runtime.

## Current checkout

The repository contains an implemented Go CLI and composed contributor lifecycle: supported sign-in checks, project validation, task selection and leases, durable run state, Codex execution, Docker verification, cancellation/recovery, and Draft PR publication. A Linux amd64 task-to-Draft-PR scenario and lifecycle evidence are recorded in the MVP-13/15 handoffs. MVP-16 adds local disabled-by-default onboarding and a pinned caller workflow. The [Linux checklist](release-readiness.md) is complete and the [self-host policy](../.altruforge/README.md) is enabled. Tagged publication is separate. See the [CLI contract](../spec/cli.md), [platform matrix](platforms.md), and [MVP-16 candidate record](evidence/MVP-16-onboarding-release-candidate.md).

An earlier independently reviewed source commit was `65f0d894d40db5d34c48d403a1efd8e3fc430c27` with tree `2df63d0ba0c1d1fd9dba9dc3262ae77b6efd1912`. It passed 12/12 mandatory isolated offline checks before and after exceptional operator-maintenance local integration, and received fresh independent external APPROVED review. This is not an autonomous Harness approval or remote merge.

The module and application CI select Go 1.27.3, Cobra v1.10.2, and `modernc.org/sqlite` v1.60.1. The three-OS GitHub Actions matrix checks dependency metadata, formatting, vet, tests, race tests, and a build with CGO disabled.

## Development commands

With Go 1.27.3 and dependencies available, run from repository root:

```sh
go mod download
go vet ./...
go test ./...
go test -race ./...
go build ./cmd/altruforge
go run ./cmd/altruforge --help
```

Race checks require a native C toolchain with `CGO_ENABLED=1`. A CGO-free release-style build can use:

```sh
CGO_ENABLED=0 go build ./cmd/altruforge
```

Check formatting with `gofmt -l cmd internal`: output means failure. Apply formatting with `gofmt -w cmd internal`.

## Behavior and regression checks

### MVP-03 project manifest

`internal/manifest.Load` performs strict YAML parsing and runtime validation, reads instruction contents from the caller's pinned checkout, and returns an effective policy with a SHA-256 digest and base commit reference. Policy fields treated as sets are sorted before hashing. Path allow rules require a match, deny rules override them, and protected policy/runtime paths cannot be granted. A disabled manifest remains inspectable but `CanStartContribution` returns false. This package does not resolve a commit or launch a run; callers must supply the checkout corresponding to the immutable base identifier.

The offline rejection suite covers duplicate keys, aliases, merge keys, custom tags, unknown fields, unsupported schema versions, duplicate check IDs, incompatible network policy, multiple documents, byte/depth limits, and symlink escape. Run it with `go test ./internal/manifest -count=1`.

### MVP-09 GitHub task selection

`internal/task` lists public GitHub issues through `gh`, filters them with trusted project labels and explicit Acceptance Criteria, removes active leases, unresolved reservations, tracked/open harness PRs, and closed or un-actionable issues, then selects and claims a single candidate. `oldest_first` is deterministic. `agent_ranked` uses a bounded injected ranker and fails explicitly if unavailable or if it returns an issue outside the eligible subset. Selection and lease-claim intent are persisted before the coordinator side effect. See the [task selection contract and limitations](task-selection.md).

The read-only GitHub source integration can be exercised with `ALTRUFORGE_GITHUB_TASK_SOURCE_TEST=1 go test ./internal/task -run '^TestGitHubSourceLiveReadOnly$' -count=1 -v`. This inspects issue and PR metadata only; it does not claim a lease or activate a workflow.

The command supports root help, `--help`, and `-h`. Unsupported commands are rejected. Because Cobra's help callback cannot return an error, `Execute` joins the underlying help-output error with the command execution error.

`TestRootHelpPropagatesWriteError` checks the underlying writer-error identity on all supported help paths. In a disposable regression experiment, the normal test passed, changing `return errors.Join(root.Execute(), helpErr)` to `return root.Execute()` failed as expected, and restoring byte-identical source passed again. The targeted command is:

```sh
go test ./internal/cli -run '^TestRootHelpPropagatesWriteError$' -count=1
```

`TestSQLitePersistence` exercises `database/sql` and the real `modernc.org/sqlite` driver in a temporary Unicode/spaced directory, checking data before and after closing and reopening the database. Both test files are covered by passing native Go CI on three operating systems.

## Observed verification

- [Go application push run 44931960163](https://github.com/Lephiziel/altruforge/actions/runs/44931960163): **PASS** on Ubuntu, Windows and macOS for source SHA `65f0d894`.
- [Go application PR run 44932106464](https://github.com/Lephiziel/altruforge/actions/runs/44932106464): **PASS** on Ubuntu, Windows and macOS for the same SHA.
- [Documentation/contracts PR run 44932106438](https://github.com/Lephiziel/altruforge/actions/runs/44932106438): **PASS** in the separate documentation workflow for the same SHA.
- Pinned offline executor: **12/12 mandatory checks PASS** before and after the local maintenance integration. The receipts remain in the operator's local evidence store and are not part of the public GitHub CI logs.
- Independent external reviewer: **APPROVED** for the exact candidate and evidence, not an approved Harness review transition.
- A subsequent documentation-only commit must pass its own GitHub Actions checks before that revision can be marked passing.

The repository's required application checks and the separate documentation/draft-contract workflow are maintained independently; see [CONTRIBUTING.md](../CONTRIBUTING.md) and [release readiness](release-readiness.md).

## Scope and limitations

Do not commit runtime databases, workspace clones, run logs, credentials, or provider sessions. A local passing test or report does not certify every host, isolation route, provider version, or upstream check. Reuse accepted evidence only within its recorded environment and claim.

PR #20 is merged and [Issue #4](https://github.com/Lephiziel/altruforge/issues/4) is closed. MVP-01 research evidence is complete under its issue-only macOS waiver; product runtime integration and public macOS release evidence remain separate gates.
