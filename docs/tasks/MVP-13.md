# MVP-13 Implement onboarding and the public CLI contract

Status: implementation and task-level acceptance complete, including a live Linux task-to-Draft-PR handoff and maintainer-waived native macOS evidence; public release certification remains separate.
Dependencies: [MVP-03](MVP-03.md), [MVP-04](MVP-04.md), [MVP-05](MVP-05.md), [MVP-06](MVP-06.md), [MVP-10](MVP-10.md), [MVP-12](MVP-12.md)

## Outcome

Expose a usable first-run and recovery experience around actual implemented behavior.

## Read first

- [spec/cli.md](../../spec/cli.md)
- [docs/product/mvp.md](../../docs/product/mvp.md)
- [docs/platforms.md](../../docs/platforms.md)

## Acceptance criteria

- [x] Implement onboarding/local commands and clearly reject unimplemented run commands; keep help consistent with behavior.
- [x] Doctor identifies missing Git, account tools, compatible agent/executor, and required capabilities before work starts.
- [x] Auth setup uses supported flows; status/logs never expose credentials; logout respects user-owned global sessions.
- [x] Projects can be selected locally without a mandatory hub; init produces a disabled manifest.
- [x] JSON mode and exit codes work without a TTY; progress and final output are clear on all host OS families.
- [x] Stop/resume/status work with persisted run IDs and reflect actual termination/hand-off state.

The implementation handoff, task-level validation, and remaining release
limitations are recorded below. Passing MVP-13 task acceptance does not certify
the complete public host matrix or release packaging.

## Out of scope

A graphical app, installer claims without artifacts, and a central account service.

## Required handoff

CLI scenarios for first run, missing dependencies, no work, quota pause, interruption, recovery, and Draft PR handoff.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Implementation handoff (2026-12-14)

### Task and revision

- Task: MVP-13, [Issue #15](https://github.com/Lephiziel/altruforge/issues/15).
- Branch: `implementation/mvp-13-cli-onboarding`.
- Base: refreshed `origin/main` after MVP-12 PR #48 was confirmed merged.
- PR: [#49](https://github.com/Lephiziel/altruforge/pull/49) (Draft).

### Resulting behavior

- Cobra exposes onboarding, persisted status, and runtime commands. `run`,
  `resume`, and `stop` now compose production adapters, but are not
  release-certified pending lifecycle and required-host evidence.
- `init` exclusively creates a disabled manifest and starter instructions,
  refusing to overwrite an existing manifest. `validate` validates the
  manifest and referenced instructions without executing project code.
- `auth github` delegates to GitHub CLI's browser sign-in, `auth codex`
  delegates to Codex's login flow, and `auth status` discards subprocess
  output while reporting only status. Logout directs contributors to the
  owning account tool and does not remove shared sessions.
- Project selections are stored locally with restrictive file permissions.
  `status` reads the durable SQLite run store and does not output checkpoints.
- JSON output is available for documented non-interactive commands. Invalid
  command syntax returns exit code 2; an unavailable run capability returns 4.
  JSON errors include a structured error object and supported detail payload.
- `doctor` checks Git/GitHub CLI presence and GitHub auth, exact supported
  Codex CLI version and login status, plus Docker Engine resource controls.
  It does not report ready until the active workspace-only profile and host
  isolation can be verified.
- `status` additionally reports persisted Draft PR URL and upstream-check
  state when that metadata exists in the publication checkpoint.
- `run` performs trusted default-branch policy preflight, checks Codex/GitHub/
  Docker prerequisites, selects and leases an eligible issue, prepares the
  pinned contributor workspace and executor, runs Codex, verifies the
  workspace, and attempts idempotent Draft PR publication.
- Lease acquisition uses the contributor's issue-comment request to the
  trusted coordinator and verifies the returned lease from read-only
  authoritative state. The local contributor path does not write the upstream
  coordinator state branch. The lease policy digest remains the trusted
  project-policy digest; contributor time/attempt limits are enforced separately
  by taking the stricter runtime limits.
- `resume` loads a persisted run and revalidates the trusted project, lease,
  executor identity, and workspace before continuing. `stop` writes a local
  cancellation request and waits for an active owner to release the runtime
  lock. A paused publication continuation remains resumable after cancellation
  so ambiguous publication effects can still be reconciled.
- A previously verified run resumes at publication reconciliation without
  consuming another implementation attempt. The selected issue snapshot and
  digest are persisted before the lease request; incremental Codex references
  survive the final checkpoint merge. A successful Codex edit is finalized as a
  single-parent immutable candidate commit from raw workspace files before
  verification.
- Quota pauses preserve their resume phase: selection can restart from its
  trusted preflight input, while independent-review quota resumes verification
  without repeating implementation.
- Candidate finalization forces an empty trusted Git hooks directory for every
  host-side Git command. Recovery reconciles a durable selected-candidate and
  lease intent against the authoritative active grant before rediscovering
  tasks, and the runtime lock records its owning run ID so stop requests cannot
  target an unrelated active run.
- The runtime uses a cross-process local lock. Interrupt signals are propagated
  through the run context; cancellation is not reported as complete until the
  orchestrator persists its terminal outcome.

### Changes

- Added the initial command tree and local onboarding, project, auth, doctor,
  and durable status commands in `internal/cli`.
- Added ordered run listing in `internal/store`.
- Updated `spec/cli.md` and the public README to distinguish composed behavior
  from release-certified behavior.
- Added CLI tests for disabled init/no-overwrite, generated-manifest validation,
  persisted run status, local project selection, JSON failure output and exit
  codes, shared-session logout behavior, handoff metadata filtering, help, and
  dependency-failing run behavior. Added trusted preflight, authenticated
  GitHub identity, stop-waiting, and task-claim transition coverage.
- Added regressions covering all seven PR review findings: contributor
  coordinator protocol, safe ranker thread checkpoints, immutable candidate
  snapshots, retained implementation thread references, publication-only retry,
  truthful stop confirmation, and quota pause classification.
- Follow-up review regressions now cover source candidate finalization,
  cancellation of a live paused publication continuation, phase-aware selection
  and review-quota recovery, and project-policy lease identity independent of
  contributor runtime limits. Additional regressions cover disabled workspace
  Git hooks, recovery after a granted-lease crash window, and run-specific stop
  behavior with the global runtime lock.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux amd64, local Go toolchain | PASS |
| `go test -race ./... -count=1` | Linux amd64, local Go toolchain | PASS |
| `go vet ./...` | Linux amd64, local Go toolchain | PASS |
| `git diff --check` | Linux amd64 | PASS |
| `go mod tidy -diff` | Linux amd64, local Go toolchain | PASS |
| `GOOS=windows GOARCH=amd64 go build -o /home/lephiziel/.cache/opencode/altruforge-mvp13-windows.exe ./cmd/altruforge` | Linux amd64 cross-build | PASS (compile only; not Windows execution evidence) |
| `GOOS=darwin GOARCH=arm64 go build -o /home/lephiziel/.cache/opencode/altruforge-mvp13-darwin ./cmd/altruforge` | Linux amd64 cross-build | PASS (compile only; not macOS execution evidence) |
| `GOOS=windows GOARCH=amd64 go build ... ./cmd/altruforge` | Linux cross-build | PASS (compile only; not Windows execution evidence) |
| `GOOS=darwin GOARCH=arm64 go build ... ./cmd/altruforge` | Linux cross-build | PASS (compile only; not macOS execution evidence) |
| `go build -o /home/lephiziel/.cache/opencode/altruforge-mvp13 ./cmd/altruforge` | Linux amd64, local Go toolchain | PASS |
| CLI unit scenarios | Linux amd64 | PASS: init, no-overwrite, validate generated manifest, durable status after reopen, local selection, JSON response, help consistency, argument exit code |
| `/home/lephiziel/.cache/opencode/altruforge-mvp13 doctor --json` | Linux amd64, non-interactive | PASS: emits structured tool/capability results and exit code 4 while required capabilities remain unverified |
| CLI test suite on macOS/Windows CI | GitHub Actions | Previous run exposed a non-portable config-path test (`XDG_CONFIG_HOME` is not honored by Go's native `UserConfigDir` on those hosts); a cross-platform explicit XDG override is now used and re-run evidence is pending |
| Windows/macOS CLI execution | Not run | Not verified |
| Full contribution scenarios (no work, quota, interruption, recovery, Draft PR) | Not run | Not verified: composition is present, but there is no end-to-end execution evidence |
| GitHub/Codex login or live runtime | Not run | Not verified; local Codex CLI is `0.174.0`, while the adapter requires `0.171.0` |
| `python -m unittest discover -s scripts -p 'test_*.py' -v` | Linux amd64 | PASS: 4 app-server probe tests |
| Documentation workflow schema and Markdown checks | Linux amd64 | Not run: `check-jsonschema` and `markdownlint-cli2` are not installed |

The rows marked Not run describe the 2026-12-14 revision; later validation and
the live Linux handoff are recorded below.

## Follow-up review handoff (2026-12-16)

- Disabled workspace-controlled Git hooks for all verifier/finalizer Git
  plumbing, including `update-ref`, by forcing a private empty hooks directory.
- Reconciled a persisted candidate/lease intent against the authoritative
  coordinator grant before task rediscovery, restoring the same lease and
  claiming lifecycle state after a crash. A claim still pending at the first
  recovery read also restores the claiming lifecycle when its idempotent
  request eventually receives a grant.
- Recorded the owning run ID in separate protected metadata outside the
  cross-process lock's locked byte range. `stop` now targets only that owner
  and returns promptly for a paused run when another run owns the global lock.
- Added regressions for a host-side `reference-transaction` hook, the granted
  lease crash window with real SQLite and coordinator state, and stop against
  an unrelated lock owner, plus a pending-grant retry after selection recovery.
- Validation on Linux amd64: `go test ./... -count=1`,
  `go test -race ./... -count=1`, `go vet ./...`, `git diff --check`, and
  `go mod tidy -diff` passed. Windows amd64 and macOS arm64 cross-builds passed;
  they are compile-only and not native execution evidence.
- At that revision these fixes did not change the MVP-13 release boundary:
  full contribution lifecycle and native Windows/macOS scenarios remained
  unverified; see the 2026-12-18 live acceptance below.

### Codex profile doctor follow-up (2026-12-16)

- Added `Agent.VerifyProfile`, which starts the supported Codex app-server,
  initializes the protocol, starts a thread in the current working directory,
  and verifies the returned active permission profile is exactly
  `workspace-only`. It does not start a model turn.
- `doctor` now performs this check only when the exact supported Codex version
  and authentication are available. It reports a generic failure detail and
  remains not-ready if the profile cannot be verified.
- Added regression coverage for the required profile, an unexpected profile,
  and a missing profile; verified the check does not start a model turn.
- Linux amd64 live `doctor --json` passed with `ready: true` using Codex CLI
  `0.171.0`, authenticated GitHub/Codex sessions, and Docker Engine `29.10.1`.
- Exact command: `PATH="$HOME/.local/share/altruforge/codex-0.171.0/node_modules/.bin:$PATH" go run ./cmd/altruforge doctor --json`.
- Validation after this change: `go test ./... -count=1`,
  `go test -race ./... -count=1`, `go vet ./...`, and `git diff --check`
  passed on Linux amd64; `go mod tidy -diff` and Windows amd64/macOS arm64
  cross-builds also passed. Cross-builds are compile-only evidence.

### Native Windows follow-up and macOS task waiver (2026-12-16)

- Maintainer direction waives native macOS execution evidence for MVP-13 task
  acceptance, consistent with the earlier MVP-01 issue waiver. This does not
  change public release platform requirements.
- Ran the exact PR revision `b10fc6dd40ef879ece7018928621d5bb1b588d34` in the
  available `windows11-dev` VM. Native `go test ./... -count=1` and
  `go vet ./...` passed. A built Windows CLI successfully initialized and
  validated a project in a Unicode/spaced path and returned persisted status
  JSON. Full environment details and commands are in
  [native Windows CLI evidence](../evidence/MVP-13-windows-cli.md).
- The Windows VM lacks GitHub CLI, Codex CLI, and Docker. Its `doctor --json`
  correctly failed closed with exit code 4 and identified those missing
  dependencies. No Windows live contribution or executor scenario is claimed.
- A follow-up attempt to enable WSL2 in the maintainer VM left Windows unable
  to boot normally. WinRE Startup Repair failed, and System Restore reported
  that no restore points are available. An external libvirt disk snapshot was
  created before further recovery attempts; it has not been restored. The
  original virtual-disk boot order is configured again. See the Windows
  evidence record for the hosted executor diagnostic.

### Boundaries (2026-12-16 revision)

> Historical boundaries at that revision. Task-level acceptance was completed
> by the live Linux handoff recorded below; public release limits remain.

- **MVP-13 was not complete at this revision.** `doctor` verifies account readiness, the pinned
  Codex CLI version, Docker resource controls, and the active
  `workspace-only` profile reported by Codex app-server. This profile check
  does not independently prove host-specific isolation on Windows and macOS.
- `run`, explicit `resume`, and `stop` are composed but have not passed the
  required lifecycle scenarios. `stop` relies on the active CLI process
  observing the cancellation request; it cannot independently terminate an
  orphaned process after a host crash.
- `status` reads durable states, but does not independently establish that a
  worker process is still alive or has terminated.
- JSON/exit behavior has local unit evidence, a successful live Linux
  `doctor --json` check, and native Windows CLI smoke evidence. macOS execution
  is waived for this task by maintainer direction. Required CLI end-to-end
  contribution scenarios remain unverified.
- Runtime progress/plan announcements and task-to-Draft-PR report presentation
  have not been verified against the complete CLI contract.
- Runtime adapters delegate API requests to `gh api` without reading or copying
  its credential. Complete lifecycle evidence, including quota pause,
  interruption, crash recovery, no-work, and Draft PR handoff, remains
  outstanding. Live publication and native host matrix runs are not claimed.
- A pre-existing untracked root file named `altruforge` was present before
  validation. An initial generic `go build ./cmd/altruforge` wrote the new
  binary to that path. Its prior content was not recorded and cannot be
  restored from this work session. The file remains untracked; subsequent
  builds used `/home/lephiziel/.cache/opencode` because the environment's
  `/tmp/opencode` directory is root-owned and not writable by this user.

### CLI acceptance follow-up (2026-12-17)

- Added stderr progress milestones for run start, preflight, selection,
  no-work, selected-task, and explicit resume. JSON stdout remains machine
  readable and contains no progress text.
- Added subprocess CLI acceptance tests. Local onboarding and failure cases
  cover Unicode/spaced paths, JSON, argument exit 2, missing dependency exit 4,
  and suppression of credential-marker output. Deterministic external-boundary
  fixtures exercise quota pause → explicit resume, abrupt parent-process
  termination → durable checkpoint → explicit recovery, and `stop` against a
  blocked Codex app-server child. The stop test checks the `cancelled` durable
  state, `termination_confirmed: true`, and on Linux confirms the child PID is
  no longer alive. These controlled fixtures do not claim a live Codex turn,
  real worker container, or live publication.
- Added `scripts/mvp13_acceptance.sh` to repeat the process suite, selected
  orchestration regressions, full Go tests, vet, CLI build, and Unicode/spaced
  path onboarding smoke test. An optional repository argument runs a live
  no-work check and saves stdout, stderr, and persisted status JSON under the
  printed evidence directory.
- Validation on Linux amd64 with Go 1.27.5:
  `./scripts/mvp13_acceptance.sh` passed, including all process scenarios,
  `go test ./... -count=1`, `go vet ./...`, CLI build, and onboarding smoke.
  The race-instrumented crash-recovery and stop/child-termination subprocess
  cases also passed individually.
  `GOOS=windows GOARCH=amd64 go test ./internal/cli -run '^$' -exec=true`
  passed as compile-only evidence; it does not substitute for native Windows
  test execution. Native Windows CI for the new process tests remains pending.
- Live no-work command used the built CLI against the user-authorized
  `SkinyFlash/test` repository with GitHub CLI auth and Codex CLI 0.171.0:
  Reproducible command:
  `PATH="$HOME/.local/share/altruforge/codex-0.171.0/node_modules/.bin:$PATH" GH_CONFIG_DIR="$HOME/.config/gh" ./scripts/mvp13_acceptance.sh SkinyFlash/test`.
  It returned exit 3 for run `run_57b16ebd99344c38aae3451456fc312c`;
  `status --json` showed that run in durable `no_work` state. Stdout, stderr,
  and status are saved under
  `/home/lephiziel/.cache/opencode/mvp13-acceptance.Y3Ku8u`. No credentials
  were present in the output.
- Live task-to-Draft-PR remains blocked: `SkinyFlash/test` has two open Draft
  PRs (#3 and #5), at its configured limit of two, and its two `agent-ready`
  fixture issues (#1 and #4) are already represented by those PRs. No live
  publication was attempted. A newly eligible fixture issue and one available
  PR slot are still required.

### PR #49 review follow-up (2026-12-18)

- Kept the fixture stubs first on `PATH` while preserving the host `PATH`
  after them for stub-enabled child processes. This lets Git for Windows find
  its shell and helper runtime when the fixture delegates to the absolute Git
  executable, while `gh`, `codex`, `docker`, and `git` still resolve to the
  deterministic boundary stubs. The missing-dependency case still uses an
  intentionally empty `PATH`.
- Strengthened `TestProcessAcceptanceStopConfirmsChildTermination` to require
  the documented cancellation exit code `130` and to verify child termination
  on both Unix and Windows. Unix uses a signal-0 liveness check; Windows uses
  `OpenProcess(SYNCHRONIZE)` with a zero-timeout `WaitForSingleObject`. The
  Windows helper is cross-compiled only until native Windows CI runs it.
- Added `TestProcessAcceptanceCrashRecoveryPreservesSelectedTaskAndClaim`.
  It kills the production CLI after task selection, durable `github_task_lease`
  intent, and claim comment submission while the authoritative grant is still
  pending. An explicit CLI `resume` against seeded authoritative lease state
  preserves the run, task, candidate digest, base commit, policy digest, and
  holder; completes the single claim effect without resubmitting the comment,
  recording another `task.selected` event, or persisting publication intent.
  This is a controlled external-boundary fixture, not a live GitHub or Codex
  claim.
- Fixed `scripts/mvp13_acceptance.sh` to create a private parent directory
  under `${XDG_CACHE_HOME:-${HOME}/.cache}/altruforge/acceptance` before
  `mktemp`, so a clean host without an existing cache directory works.
- Validation on Linux amd64 with Go 1.27.5:
  `go test ./internal/cli -run '^TestProcessAcceptance' -count=1 -v`,
  `go test ./... -count=1`, `go test -race ./... -count=1`,
  `go vet ./...`, `go mod tidy -diff`, and `git diff --check` passed.
  `./scripts/mvp13_acceptance.sh` passed with a fresh temporary `HOME` and
  `XDG_CACHE_HOME`. `GOOS=windows GOARCH=amd64 go test ./internal/cli
  -run '^$' -exec=true` passed as compile-only evidence. Native Windows CI ran
  the updated process tests on commit `c042fbe` in Go application run
  [50301516253](https://github.com/Lephiziel/altruforge/actions/runs/50301516253):
  `application (windows-latest)` passed, along with the Ubuntu and macOS
  application jobs. The run's `executor-integration-windows` job failed in the
  pre-existing WSL timeout tracked by Issue #42; that is separate from these
  CLI process fixtures.
- At that revision the live authenticated task-to-Draft-PR handoff remained
  unverified for the reason recorded above. This follow-up addressed the review
  findings; the live failure and resolution are recorded in the next section.

### Live Linux acceptance and independent-review fix (2026-12-18)

- The first live attempt built from `443388a` against `SkinyFlash/test`
  selected issue #1 and ran implementation and the required check, but exited
  `5` with `verification_failed` (run
  `run_0ac06e471d30419e9c3488d5e9e4413e`). The independent reviewer received
  only the issue title, not its body or acceptance criteria, so it blocked the
  otherwise correct `README.md` marker as unsupported. The failed run's lease
  was released through the trusted coordinator before retrying.
- Fixed `runtimeVerifier` to pass the complete selected task scope to the
  independent reviewer: task ID, issue number, title, issue body, and extracted
  acceptance criteria. Added `TestReviewTaskIncludesIssueBodyAndAcceptanceCriteria`
  and validated `go test ./... -count=1`, `go test -race ./... -count=1`,
  `go vet ./...`, `go mod tidy -diff`, `git diff --check`, and
  `./scripts/mvp13_acceptance.sh` on Linux amd64 with Go 1.27.5. Commit
  `c0c0311a8c0ae979ef7b8636d484be71a7cd7dc7` contains the fix.
- Rebuilt from that commit and ran the live command on Linux amd64 with Go
  `1.27.5`, Git `2.56.1`, GitHub CLI `2.108.0`, Codex CLI `0.171.0`,
  Docker client/server `29.10.2`, and `doctor --json` returning `ready: true`:
  `altruforge projects add SkinyFlash/test`, then
  `altruforge run SkinyFlash/test --max-duration=20m --max-attempts=1 --json`.
  It exited `0` with run `run_b0de8cdafb6c47babbd6a7743ac66e06`, durable state
  `awaiting_review`, and Draft PR
  [#6](https://github.com/SkinyFlash/test/pull/6).
- PR #6 is open and draft, changes only `README.md`, and has head
  `d914134e438b5af6572f375ad4bb3a61832c4e76` on base
  `6bbd113b14286c49027edae4211e44d52345c049`. Its body includes stable
  run/task markers, scope, required check evidence (`fixture-check` passed),
  immutable result/tree/base/policy references, limitations, and the AI
  assistance disclosure. The coordinator's `altruforge/leases` state records
  PR #6 under lease `lease_a44331ad5ec33a69fc8a12f6f531c30e`, generation 5,
  with no active leases or reservations. Claim and publish workflow runs
  [#50344327786](https://github.com/SkinyFlash/test/actions/runs/50344327786)
  and [#50344604480](https://github.com/SkinyFlash/test/actions/runs/50344604480)
  completed successfully.
- Local run outputs are under
  `/home/lephiziel/.cache/altruforge/acceptance/live-20261218-215753`
  (`run.json`, `run.stderr`, `doctor.json`, and the local run store). The full
  record is [MVP-13 live Linux handoff evidence](../evidence/MVP-13-live-linux.md).
- Limits: live execution evidence is Linux amd64 only. Native Windows
  application tests passed in CI and the VM CLI smoke is recorded separately,
  but Windows live executor execution remains blocked by Issue #42; native
  macOS execution evidence is waived for MVP-13 task acceptance only. Public
  release validation, packaging, and the complete host matrix remain separate
  gates.

### Dependency handoff

- MVP-14 can rely on the command entry point, local onboarding build, and the
  recorded Linux task-to-Draft-PR integration, but still owns packaging and
  release validation for the supported host matrix.
- MVP-15 remains blocked on additional cross-platform end-to-end evidence and
  the separate Windows/macOS release gates; the task-level Linux live evidence
  is recorded above.

### Review notes

- PR #49 is kept in Draft for final maintainer review. Task-level acceptance
  criteria now have local process, native CI, and live Linux evidence recorded
  above; this is not public release certification. Issue #15 closure remains a
  maintainer decision.
