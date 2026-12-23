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

## Completion follow-up on the fresh main base

The earlier sections are historical candidate snapshots. PR #79 was merged at
`c159c0e974f94422df7d96b034e8be3d7cf73125` on 2026-12-23. Its source pin
`81960bd1c403f2d1df2805f0cf14b347df0fdabe` remains the reviewed immutable
coordinator version; no pin rotation was needed for the new caller.

### Host compatibility and no-model walkthrough

On Arch Linux x86_64, Go `go1.27.5-X:nodwarf5`, Docker client/server `29.10.2`,
and GitHub CLI `2.108.0`:

| Command/scenario | Result |
| --- | --- |
| `npm install --prefix "$HOME/.local/share/altruforge/codex-0.171.0" --no-save @openai/codex@0.171.0` then isolated binary `--version` | `codex-cli 0.171.0`; global `codex` remains `0.178.0`. |
| Isolated `codex login status` | Logged in using ChatGPT. No turn started. |
| Built CLI `auth status --json` | GitHub and Codex both authenticated. |
| `doctor --json` with only isolated Codex directory prepended to `PATH` | Exit 0, `ready:true`; verified exact Codex `0.171.0`, account status, Docker resource capability, and active `workspace-only` profile through app-server initialization. No model turn. |
| `GOTOOLCHAIN=go1.27.3 CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ./dist/altruforge ./cmd/altruforge`; install into user-owned `$HOME/.local/bin`; execute `--help` | Passed; the path was confirmed on the user's `PATH`, and no pre-existing executable was overwritten. |
| From `/tmp/mvp16-walkthrough/clean project Ω`, installed CLI `init --repository Lephiziel/altruforge --default-branch main --coordinator` and `validate --path . --json` | Passed. Generated manifest remained disabled and validation returned valid. |
| `auth status --json` and `doctor --json` from that clean project | Passed as above; no model turn. |
| Review generated `.github/workflows/altruforge-coordinator.yml` | Two matching pins to `81960bd…`; only `issue_comment.created` and `pull_request_target.closed`; `cancel-in-progress: false`; no PR-head checkout or user issue-command execution with a write token. |

This is a local source/install/onboarding walkthrough, not a full contribution
run or release artifact.

### Real self-host executor check

The actual `.altruforge/project.yaml` was loaded and its declared executor
profile was resolved on the same host:

| Property | Observation |
| --- | --- |
| Worker image/platform | `docker.io/library/golang:1.27` resolved to `golang@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb`, `linux/amd64`. |
| Network | `allowlist`, exactly `proxy.golang.org` and `sum.golang.org`; policy SHA-256 `a524bfd2527cf10334f42c9a949f9558490de2686deb5d31f903d01af8030a76`. Resolved egress proxy: `ubuntu/squid@sha256:3de2e64f0ca6efdac3e98557607dc0f23050037f3885016d5d5bfcf9950501b8`. |
| Resources | 2 CPUs and 4096 MiB, from the project manifest. Docker client/server `29.10.2`; daemon resource-capability preflight passed. |
| `go test ./...` | **Failed, exit 1** after about 20.5 seconds. Go proxy redirected a required module archive to `storage.googleapis.com`, which the declared allowlist denied. No test suite passed in this worker. |
| `go vet ./...` | **Failed, exit 1** after about 3.2 seconds for the same denied module archive; no vet result was established. |
| Cleanup | Worker containers/networks were removed and the Unicode/spaced temporary workspace was verified absent. No Docker socket was mounted into the worker. |

This is an observed configuration defect, not permission to widen egress.
Maintainer decision required: explicitly approve `storage.googleapis.com` as an
exact host in `allow_hosts` (then rerun both real checks), or approve a
demonstrably compatible dependency-delivery alternative. Until then, the
manifest remains disabled and Linux executor check readiness remains open.

### GitHub settings and current queue

Authenticated admin reads/writes on 2026-12-23 observed:

- Actions repository setting: `enabled: true`, `allowed_actions: all`,
  `sha_pinning_required: false`. The caller and reusable workflow still use
  immutable pins and explicitly minimize job permissions.
- Main ruleset `27914383`, `Protect main — Autonomous Development`: active,
  unchanged; required contexts are `application (ubuntu-latest)`,
  `application (windows-latest)`, `application (macos-latest)`, and
  `Markdown and draft contracts`. PR #79 is merged at
  `c159c0e974f94422df7d96b034e8be3d7cf73125`; those four required checks passed
  on its reviewed head `ddd87640c1c4a70421eb255156c897907eaad69e`.
- Lease ruleset `30280841`, `Protect Altruforge lease state`: active and scoped
  only to `refs/heads/altruforge/leases`; blocks deletion and non-fast-forward
  updates, has no bypass actors, and leaves ordinary fast-forward CAS updates
  available. Readback matched the submitted diff. The lease branch is not yet
  created; no historical lease was changed.
- Private vulnerability reporting API returned `{"enabled":true}` after
  enabling it. `SECURITY.md` now names GitHub's repository Security-tab
  **Report a vulnerability** flow. No report was created and no sensitive data
  was sent.
- Open queue read: #18, #19, #42, and #77 all have no labels; no issue is
  eligible for `agent-ready`. No labels were added. Issue #77 remains
  independent and the completed six-slot series/budget was not repeated.

PR #79's optional Windows executor check failed with the Docker-version timeout
tracked by Issue #42. Its optional Linux executor and macOS executor jobs passed.
This optional Windows result is separate from the four required checks and is
not a Linux-first blocker.

### Proposed release

After all release gates are accepted, the proposed target is `v0.1.0-mvp16`,
Linux amd64 only. The package should contain the CLI and `INSTALL.txt`, with a
matching `.zip.sha256` and `.zip.provenance.json` naming the tagged source
revision and `linux/amd64`. It is unsigned/not notarized. The manual release
workflow must be inspected after tag creation and dispatched only after
review-readiness acceptance; this PR created no tag/release and ran no publish
workflow. RC3 in the earlier section remains its separately rebuilt candidate
evidence, not a public release.

## Resolved executor checks and RC4 (2026-12-23)

### Approved exact-host allowlist and real worker checks

The maintainer explicitly approved adding only `storage.googleapis.com` to the
existing `allowlist`; no wildcard, other Google hostname, executor resource
limit, or network mode changed. This exact hostname is needed because
`proxy.golang.org` redirected Go module archive downloads there. The rule permits
HTTP/HTTPS to this hostname on the executor's standard ports; it does not limit
URL paths, bucket names, or object names on that host.

The reproducible opt-in test runner
`internal/executor/mvp16_configured_checks_test.go` loaded the actual manifest
and ran each configured command in a fresh Docker worker. No host Go/module
cache was mounted. Workspace paths included spaces and Unicode. The runner
checkpointed executor identity before checks, captured exit codes and redacted
output, removed each worker and per-run network, and verified the temporary
workspace was absent.

| Profile/check | Result | Environment and identity |
| --- | --- | --- |
| Self-host `go test ./...` | Passed, exit 0, 122.57 seconds; all packages passed. | Linux/amd64; Docker client/server `29.10.2`; worker `golang@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb`; 2 CPUs, 4096 MiB; network `allowlist`; policy SHA-256 `e03a5a3d17b5fe61c6177840297678ebd0b08cb8bb029c099366c4dcacc16279`; egress proxy `ubuntu/squid@sha256:3de2e64f0ca6efdac3e98557607dc0f23050037f3885016d5d5bfcf9950501b8`. |
| Self-host `go vet ./...` | Passed, exit 0, 49.25 seconds. | Same image/platform/resources/network identity; separate fresh worker. |
| `init`-generated profile `go test ./...` | Passed, exit 0, 8.75 seconds. | Same resolved worker identity and policy; small generated Go fixture with a test. |
| `init`-generated profile `go vet ./...` | Passed, exit 0, 6.58 seconds. | Same identity; separate fresh worker. |
| Cleanup | Passed for both profile runs. | No owned worker containers/networks remained; Unicode/spaced workspaces were confirmed absent. |

Redacted stdout/stderr and the machine-readable identity/check/exit records are
preserved in
[`artifacts/mvp16-executor/selfhost-configured-checks-redacted.log`](artifacts/mvp16-executor/selfhost-configured-checks-redacted.log)
(SHA-256 `3f9a7349b2b3fa572f199aab7316b0230d3e7e96623ce1d4837197dc0c42ca7f`)
and
[`artifacts/mvp16-executor/init-generated-profile-checks-redacted.log`](artifacts/mvp16-executor/init-generated-profile-checks-redacted.log)
(SHA-256 `c4827c54329da8d84065afc6facafe711c72a3715c73c8d782bbb4cdf11910cc`).
The test runner was also exercised under the normal host test suite. An initial
full worker test exposed that a publisher test's localhost HTTP fixture was
being sent to the executor proxy; the test now bypasses the proxy only for
loopback via `NO_PROXY=localhost,127.0.0.1,::1`. No external egress exception
was introduced.

### RC4 local Linux amd64 package

- Candidate source revision: `49b9517f42193313ac794aea6ed79d4aa9803e93`.
- Built on Arch Linux x86_64 with Go `go1.27.3`,
  `CGO_ENABLED=0`, `-trimpath`, and `-buildvcs=false`.
- Artifact: `altruforge_0.1.0-mvp16-rc.4_linux_amd64.zip`, containing the CLI
  and `INSTALL.txt`; extracted-package smoke passed from a Unicode/spaced path.
- SHA-256:
  `5dd42c9a8d1df3592d1d355f9477af28919ca2387fc042ee4479ef4932aef9cd`.
- `sha256sum --check` passed. Provenance names the source revision, Linux/amd64,
  and Go `1.27.3`; `signed: false`, `notarized: false`.
- RC3 evidence above remains unchanged and historical. RC4 is local candidate
  evidence only; no tag, release, upload, or publication workflow was created
  or run.

The self-host manifest is now `enabled: true` only after approval and successful
checks. This permits bounded, explicitly requested runs; it does not authorize
a model turn, unattended operation, or contribution run. The issue queue was
empty at the last read-only inspection. The release-readiness row remains open
until all four required hosted checks pass on final PR #80 HEAD.
