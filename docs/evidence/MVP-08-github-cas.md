# MVP-08 GitHub task-lease evidence

## Task and revision

- Task: [MVP-08](../tasks/MVP-08.md), [GitHub issue #10](https://github.com/Lephiziel/altruforge/issues/10)
- Branch: `mvp-08-lease-coordinator`
- Tested source commit: `03ed8ac73edc0d0eec41f352fb69b7cadaa5c4b2` (`fix: harden GitHub lease coordination review findings`)
- Environment: GitHub.com repository `Lephiziel/altruforge`; Linux x86_64; Go `go1.27.4-X:nodwarf5`; GitHub CLI `2.105.0`.

## Resulting behavior

The trusted coordinator stores grants on `altruforge/leases`, uses non-forced GitHub ref updates as CAS, retries sibling conflicts, fences by monotonically increasing generation, and persists idempotency results. Protocol tests cover actor binding, expiry, revocation, stale generations, issue-origin validation, capacity reservation, publication checks, and reconciliation. A reusable workflow and target-project opt-in template are provided; neither activates a privileged workflow in this repository.

## Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux x86_64, Go 1.27.4 | Passed all packages after review fixes. |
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

Observed PASS on GitHub.com. The final test run created disposable branch `refs/heads/altruforge/cas-proof-a522583449a569eb` and launched two independent Git Data API CAS updates concurrently from parent `2359d289b1f51f68acbb79707394fbcca157c68d`. Writer A advanced the ref to `eddfa9bbebd3ba8a67ce78bc310f669a1f49bf47`; writer B's sibling update was rejected as non-fast-forward. Writer B reread the new head and retried as descendant `ff28e626aa2bc9b560885ba392173326a5d94816`. The final ref contained both writes.

On that same live GitHub backend/ref, the test also concurrently replayed one claim request and verified both callers received the same generation-1 lease; rejected renewal by a different actor; rejected a second claim that exceeded reserved PR capacity; installed an expired lease using the GitHub server timestamp and rejected its renewal; reconciled the expired reservation; granted generation 2 and rejected generation 1; and revoked an actor and rejected its later claim. These checks passed against actual persisted GitHub state, not only the in-memory test backend. The test cleanup deleted the temporary branch; a subsequent GitHub API lookup returned not found.

## Review fixes

Code review found and fixed several fail-closed/race issues: incomplete persisted state could be normalized into an empty state (resetting fencing); user-authored comments could spoof coordinator reply markers; reply recovery searched only the first comment page; reconciliation accepted the first PR when multiple PRs had the same run/task markers; and PR-close events racing publication could leave a closed PR tracked as open. State is now strictly validated, reply recovery paginates and requires a bot-authored exact marker, duplicate matching PRs fail closed, and a matching in-flight PR close uses a lease-bound tombstone that is removed on release/reconciliation. Regression tests cover these cases. The opt-in workflow now serializes events per issue/PR.

### PR #43 follow-up

At revision `d936f8b`, four additional review findings were fixed with regression coverage:

- Ancestry comparison now uses the immutable submitted result commit SHA, not the mutable PR branch. The test asserts the exact SHA-to-SHA comparison request.
- Successful publication requests persist their normalized request payload. The issue-comment handler replays a matching saved publication after lease consumption, reconciles the reply, and still rejects a replay after the actor is revoked. This is exercised through `ProcessIssueComment` with an authoritative persisted GitHub-state fixture.
- Publishing a different PR consumes related lease-bound close tombstones along with its reservation; a regression test checks persisted-state validity and confirms a closed PR cannot itself be published.
- Renewal resets `issued_at` to the authority's current time, keeping a maximum 24-hour renewal within the persisted duration invariant. A regression test advances authority time before renewing for 86400 seconds.

Validation at `d936f8b`:

| Command | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux x86_64, Go 1.27.4 | Passed all packages. |
| `go vet ./...` | Linux x86_64, Go 1.27.4 | Passed. |
| `go test -race ./... -count=1` | Linux x86_64, Go 1.27.4 with CGO | Passed all packages. |
| `npx --yes markdownlint-cli2@0.23.2 "**/*.md"` | Linux x86_64 | Passed; 0 Markdown issues. |
| `git diff --check` | Linux x86_64 | Passed. |

These are local regression checks; the live credentialed GitHub CAS experiment was not repeated for this follow-up.

## Boundaries and remaining verification

- The evidence proves GitHub's actual concurrent non-forced ref behavior, retry path, and listed lease-engine scenarios against a live disposable GitHub ref. New review fixes for malformed state, reply reconciliation, duplicate PR markers, and close/publication races are covered by local tests; issue-comment Actions workflow deployment was not performed or executed in GitHub Actions.
- The live integration scenario ran only on Linux. The ordinary Go CI matrix is configured for Windows, macOS, and Linux, but this revision has no successful Actions run yet.
- The repository's own project manifest remains disabled; no privileged workflow is installed here. A target maintainer must opt in, review both immutable SHA pins, configure the required permissions, and protect the state branch.
- The local contribution run lifecycle does not yet acquire or consume coordinator grants. MVP-09 can implement eligible selection using this coordinator; publication/orchestration remain separate tasks.
- No independent PR reviewer has reviewed this local branch. The live temporary branch was removed and no GitHub issue or PR was changed.

## Dependency handoff

MVP-09 is unblocked by MVP-08 plus its existing MVP-03 and MVP-05 dependencies. MVP-12 remains blocked on MVP-10 and MVP-11. A complete end-to-end runtime and cross-platform Actions evidence remain release gates.

## Review notes

ADR 0004 now accepts the reference GitHub backend based on the live CAS observation and protocol tests, while explicitly leaving workflow activation and full product integration unverified.
