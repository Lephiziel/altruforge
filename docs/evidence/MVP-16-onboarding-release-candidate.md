# MVP-16 onboarding and Linux amd64 release-candidate evidence

## Revisions and artifact

- Base: `81960bd1c403f2d1df2805f0cf14b347df0fdabe` (origin/main, merge PR #78).
- Onboarding implementation candidate: `3ab92c6aa539424f5b3155783e3603c513844615`.
- Generated coordinator pins: both `uses` and `integration_sha` are
  `81960bd1c403f2d1df2805f0cf14b347df0fdabe`. This is a reviewed existing
  immutable source revision, not a future merge SHA.
- Local package: `altruforge_0.1.0-mvp16-rc.3_linux_amd64.zip` (release
  candidate only; not uploaded as a release).
- SHA-256: `59b022e8d36f09b9c0ffc327102608cd03493c7e7219daaf1284516b70e1b175`.
- Provenance records source `3ab92c6aa539424f5b3155783e3603c513844615`,
  Linux/amd64, Go `go1.27.3`, `signed: false`, and
  `notarized: false`.

## Environment and local validation

- Host: Arch Linux x86_64.
- Go: `go1.27.3` for the RC and test run; Git: `2.56.1`.
- Python: `3.14.10`; contract tooling: `check-jsonschema 0.40.0`.
- No model call, provider spend, live contribution run, or publication was
  performed for MVP-16.

| Command/scenario | Result |
| --- | --- |
| `GOTOOLCHAIN=go1.27.3 go test ./... -count=1` | Passed on Linux amd64; all Go packages. |
| `GOTOOLCHAIN=go1.27.3 go vet ./...` | Passed. |
| `GOTOOLCHAIN=go1.27.3 go mod tidy -diff` | Passed; no metadata changes. |
| `gofmt -l cmd internal`; `git diff --check` | Passed; no unformatted files or whitespace errors. |
| `python -m unittest discover -s scripts -p 'test_*.py' -v` | Passed, 11 tests. |
| `check-jsonschema --check-metaschema spec/schemas/*.schema.json`; project schema against `examples/project.yaml` and `.altruforge/project.yaml` | Passed. |
| `npx --yes markdownlint-cli2 "**/*.md"` | Passed, 85 Markdown files. |
| `GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0 go build -trimpath -buildvcs=false -o altruforge ./cmd/altruforge` | Passed with Go `1.27.3` on Linux amd64, matching the release workflow build mode. |
| `GOTOOLCHAIN=go1.27.3 go run ./scripts/releasepack -binary altruforge -output dist -revision 3ab92c6aa539424f5b3155783e3603c513844615 -version 0.1.0-mvp16-rc.3 -target-os linux -target-arch amd64` | Passed; extracted package smoke executed from generated Unicode/spaced path. |
| `sha256sum --check altruforge_0.1.0-mvp16-rc.3_linux_amd64.zip.sha256` | Passed; digest above. |
| `go test ./internal/cli -run '^TestInit' -count=1` | Passed; includes credential-redaction, GitHub-host restriction, Git-ref validation-before-write, and exit-code-2 regressions. |
| Candidate `altruforge init --path "$path" --repository Lephiziel/altruforge --default-branch main --coordinator` and `validate --path "$path" --json`, with `PATH=/nonexistent` and path `project Ω with spaces` | Passed. Manifest stayed disabled and valid; generated workflow had two identical pins. No Git, Docker, GitHub CLI, or Codex executable was available through `PATH`. |
| RC3 `altruforge doctor --json` on this host | Correctly exited `4`, `ready:false`: current Codex CLI is `0.178.0`, but supported exact version is `0.171.0`. GitHub CLI/auth and Docker Engine checks were available. No model was invoked. |
| `go test ./internal/coordinator -count=1` | Passed as part of the full Go suite; fixtures only, not a new live coordinator integration. |

## PR review regression fixes

The follow-up implementation at
`3ab92c6aa539424f5b3155783e3603c513844615` addresses the four reproduced
onboarding defects:

1. Origin parsing returns redacted constant diagnostics; synthetic credential
   markers in malformed/no-path URLs are never echoed.
2. Automatic repository inference recognizes GitHub HTTPS, SSH, git, and SCP-style
   URLs only. An unknown host requires `--repository owner/name`.
3. Default branches are checked as Git branch refs (including rejection of
   `bad..branch`) before any target files/directories are written. Validation
   does not invoke Git, so explicit init still works with Git absent.
4. Invalid repository/branch configuration returns CLI exit code `2`.

`go test ./internal/cli -run '^TestInit' -count=1` passed with these regressions.

Python unit tests and the local package are not release attestation. The local
candidate package and provenance were retained outside the repository; no
account/session data is included. This is a local Linux amd64 build/install
smoke, not a hosted release workflow artifact or a published release.

## Reproducible maintainer walkthrough

Use the actual PR candidate source revision above. The example builds locally;
there is no public download URL.

```sh
git clone https://github.com/Lephiziel/altruforge.git
cd altruforge
git fetch origin implementation/mvp-16-onboarding
git checkout 3ab92c6aa539424f5b3155783e3603c513844615
GOTOOLCHAIN=go1.27.3 go version
GOTOOLCHAIN=go1.27.3 go test ./... -count=1
GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ./altruforge ./cmd/altruforge
```

### Local onboarding (no accounts, Docker, or model)

From a project root, either state target identity explicitly or allow init to
read `remote.origin.url` and `refs/remotes/origin/HEAD` from local Git metadata:

```sh
./altruforge init --repository OWNER/REPO --default-branch BRANCH --coordinator
./altruforge validate --path . --json
```

Review `.altruforge/project.yaml`, `.altruforge/instructions.md`, and
`.github/workflows/altruforge-coordinator.yml`. The generator does not activate
the project, change GitHub settings, or run a model. Conflicts and write errors
are reported; existing files are not overwritten.

### Configure project policy

1. Replace the sample allow/deny paths and instructions with a narrow scope.
   Denied paths win; keep workflows, `.altruforge`, credentials, licensing, and
   publication policy protected.
2. Select a required label as the maintainer's explicit eligibility signal and
   exclusions for unsafe/ambiguous work. Do not apply the eligible label to
   tracker, research, closed, or broad sets of issues.
3. Configure real project checks as argument arrays with timeouts; keep them
   `required: true`. Select an executor image/platform/network/resource profile
   that the runtime can resolve and verify. Set active lease, open PR, duration,
   attempt, and execution budgets conservatively.
4. Run `./altruforge validate --path .`. No project scripts run during validate.

### Prerequisites and supported sign-in

Install Git, Docker Engine with resource controls, GitHub CLI, and Codex CLI
`0.171.0`. Use only the owning tools' supported sign-in flows:

```sh
gh auth login
codex login
./altruforge auth status --json
./altruforge doctor --json
```

Do not pass credentials into a worker or use an API billing fallback.
`doctor` is a prerequisite/capability check, not a full isolation certification.
On the candidate host, `doctor` reported Codex `0.178.0` and exited `4` because
the required exact CLI version is `0.171.0`; therefore this walkthrough did not
proceed to a model run.

### Coordinator and GitHub settings

The generated caller pins the reusable workflow and source to the same reviewed
commit. Review
[`lease-coordinator.yml` at that revision](https://github.com/Lephiziel/altruforge/blob/81960bd1c403f2d1df2805f0cf14b347df0fdabe/.github/workflows/lease-coordinator.yml)
and the caller diff. The workflow listens only to `issue_comment.created` and
`pull_request_target.closed`; it serializes by issue/PR with
`cancel-in-progress: false`. Its reusable job alone receives
`contents: write`, `issues: write`, and `pull-requests: read`. The reusable
workflow checks out target policy at the event base and reviewed coordinator
source with `persist-credentials: false`; it never checks out or executes a PR
head, issue command, project script, or target project action with the write
token.

Before enabling the caller in a target project, permit GitHub Actions and
protect `altruforge/leases` against force-push and deletion. Review the
repository-level token settings and branch rules for the state branch; the
coordinator requires repository-scoped GitHub API write authority and that
authority is limited to the trusted pinned job. Verify the integration with the
coordinator's tests and a maintainer-controlled disposable repository before
relying on live lease state. MVP-16 did not change GitHub settings or perform
such a new live integration.

### Separate activation and explicit run

Activation is a separate reviewed change to the project manifest:

```diff
-enabled: false
+enabled: true
```

This line edit does not start a run, create a PR, or authorize unattended
contributions. After the maintainer has confirmed runtime, eligible tasks,
checks, integration, and GitHub settings, a contributor still explicitly runs:

```sh
./altruforge run OWNER/REPO --max-duration=30m --max-attempts=1 --json
./altruforge status --json
./altruforge status RUN_ID --json
./altruforge stop RUN_ID --json
./altruforge resume RUN_ID --json
```

`stop` requests process-tree termination. Resume is explicit and applies only
to a paused run. For ambiguous PR publication, reconcile the exact run/task
markers and coordinator reservation before retrying; never create a second PR
because a response was lost. Maintainers inspect the Draft PR, required
upstream CI, checks, and changes before deciding whether to merge. AI review and
local reports are not trusted upstream attestation and cannot replace required
commands or maintainer review.

## Self-hosting queue and settings observed

Read-only GitHub inspection on 2026-12-22 found open issues #18, #19, #42, and #77,
all without labels. No issue was eligible under required label
`agent-ready`; no label was added. Issue #77 remains a separate future
comparison, while #42 tracks the experimental Windows WSL executor issue.
Closed MVP tasks are not eligible. The self-host manifest remains
`enabled: false`, has `max_active_leases: 1`, `max_open_pull_requests: 1`,
independent review, required Go tests/vet, narrow path policy, and
`auto_merge: false`.

An active main-branch ruleset (ID `27914383`) was observed with the required
four checks: application (Ubuntu), application (Windows), application (macOS),
and Markdown/draft contracts. Direct branch-protection lookup returned 404;
the active ruleset is the observed main protection. No lease-state branch
protection was confirmed or changed.

The authenticated private-vulnerability-reporting API probe returned 404.
Neither that private feature nor a maintainer-confirmed private channel is
established. Do not include sensitive details in public issues.

## Boundaries

- No full self-hosting run, new model attempt, provider spend, release/tag,
  workflow publication, GitHub setting change, or manifest activation occurred.
- The package candidate is unsigned and not notarized. SHA-256 detects
  mismatches but is not a digital signature or trusted attestation.
- The accepted MVP-15 Linux task-to-Draft-PR/lifecycle evidence is reused within
  its stated scope. Fixtures are not represented as a new live run.
- Windows, macOS, and Linux arm64 remain experimental. The optional WSL
  executor issue #42 is not a Linux MVP-16 blocker; Linux release-route
  integration and remaining release gates stay independently tracked.
- MVP-15 accepted scope leaves strict paired comparison, historical phase
  timings, and a regression window unknown. Issue #77 is not an MVP-16
  dependency.
