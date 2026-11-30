# MVP-08 GitHub task-lease evidence

## Task and revision

- Task: [MVP-08](../tasks/MVP-08.md), [GitHub issue #10](https://github.com/Lephiziel/altruforge/issues/10)
- Branch: `mvp-08-lease-coordinator`
- Tested source commit: `c8d7b8f44ffdab090946658449938f36759786c9` (`feat: implement authoritative GitHub leases (MVP-08)`)
- Environment: GitHub.com repository `Lephiziel/altruforge`; Linux x86_64; Go `go1.27.4-X:nodwarf5`; GitHub CLI `2.105.0`.

## Resulting behavior

The trusted coordinator stores grants on `altruforge/leases`, uses non-forced GitHub ref updates as CAS, retries sibling conflicts, fences by monotonically increasing generation, and persists idempotency results. Protocol tests cover actor binding, expiry, revocation, stale generations, issue-origin validation, capacity reservation, publication checks, and reconciliation. A reusable workflow and target-project opt-in template are provided; neither activates a privileged workflow in this repository.

## Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux x86_64, Go 1.27.4 | Passed all packages. |
| `go vet ./...` | Linux x86_64, Go 1.27.4 | Passed. |
| `go test -race ./...` | Linux x86_64, Go 1.27.4 with CGO | Passed all packages. |
| `CGO_ENABLED=0 go build -o /tmp/opencode/altruforge-mvp-08-bin ./cmd/altruforge` | Linux x86_64, Go 1.27.4 | Passed. |
| `go mod tidy`; `git diff --exit-code -- go.mod go.sum` | Linux x86_64, Go 1.27.4 | Passed; dependency metadata unchanged. |
| `npx --yes markdownlint-cli2@0.23.2 "**/*.md"` | Linux x86_64 | Passed; 0 Markdown issues. |
| `check-jsonschema --check-metaschema spec/schemas/*.schema.json` and all four fixture checks from `CONTRIBUTING.md` | Python 3.14, `check-jsonschema 0.39.0` | Passed; lease fixture validates with the added `base_ref`. |
| `python3 -m unittest discover -s scripts -p 'test_*.py' -v` | Linux x86_64, Python 3.14 | Passed 4 tests. |
| Parse both workflow YAML files with `ruamel.yaml` | Python 3.14 | Passed. No `actionlint` or live Actions execution was performed. |

### Live GitHub concurrency scenario

Command (token value is sourced from the authenticated GitHub CLI and is not logged):

```sh
ALTRUFORGE_GITHUB_CAS_TEST=1 \
ALTRUFORGE_GITHUB_OWNER=Lephiziel \
ALTRUFORGE_GITHUB_REPOSITORY=altruforge \
ALTRUFORGE_GITHUB_TOKEN="$(gh auth token)" \
go test ./internal/coordinator -run '^TestGitHubNonForcedRefCAS$' -count=1 -v
```

Observed PASS on GitHub.com. The test created disposable branch `refs/heads/altruforge/cas-proof-c1ef435c2b719025` and launched two independent Git Data API CAS updates concurrently from parent `3c28c1c937763c0f9a1d487c7ff05eba7c992017`. Writer B advanced the ref to `ba8b392636087c6e5611e55a3ed07491c2184c88`; writer A's sibling update was rejected as non-fast-forward. Writer A reread the new head and retried as descendant `f58b843eede9a34cbe401da3aa5c92a8c9a1b4ad`. The final ref contained both writes. The test cleanup deleted the temporary branch; a subsequent GitHub API lookup returned not found.

## Boundaries and remaining verification

- The evidence proves GitHub's actual concurrent non-forced ref behavior and retry path. Protocol behavior outside that path is covered by Go tests; the issue-comment workflow was not deployed to a separate target project or executed in GitHub Actions.
- The live integration scenario ran only on Linux. The ordinary Go CI matrix is configured for Windows, macOS, and Linux, but this revision has no successful Actions run yet.
- The repository's own project manifest remains disabled; no privileged workflow is installed here. A target maintainer must opt in, review both immutable SHA pins, configure the required permissions, and protect the state branch.
- The local contribution run lifecycle does not yet acquire or consume coordinator grants. MVP-09 can implement eligible selection using this coordinator; publication/orchestration remain separate tasks.
- No independent PR reviewer has reviewed this local branch. The live temporary branch was removed and no GitHub issue or PR was changed.

## Dependency handoff

MVP-09 is unblocked by MVP-08 plus its existing MVP-03 and MVP-05 dependencies. MVP-12 remains blocked on MVP-10 and MVP-11. A complete end-to-end runtime and cross-platform Actions evidence remain release gates.

## Review notes

ADR 0004 now accepts the reference GitHub backend based on the live CAS observation and protocol tests, while explicitly leaving workflow activation and full product integration unverified.
