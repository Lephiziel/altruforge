# MVP-13 Implement onboarding and the public CLI contract

Status: partial implementation; release acceptance remains blocked.
Dependencies: [MVP-03](MVP-03.md), [MVP-04](MVP-04.md), [MVP-05](MVP-05.md), [MVP-06](MVP-06.md), [MVP-10](MVP-10.md), [MVP-12](MVP-12.md)

## Outcome

Expose a usable first-run and recovery experience around actual implemented behavior.

## Read first

- [spec/cli.md](../../spec/cli.md)
- [docs/product/mvp.md](../../docs/product/mvp.md)
- [docs/platforms.md](../../docs/platforms.md)

## Acceptance criteria

- [x] Implement onboarding/local commands and clearly reject unimplemented run commands; keep help consistent with behavior.
- [ ] Doctor identifies missing Git, account tools, compatible agent/executor, and required capabilities before work starts.
- [x] Auth setup uses supported flows; status/logs never expose credentials; logout respects user-owned global sessions.
- [x] Projects can be selected locally without a mandatory hub; init produces a disabled manifest.
- [ ] JSON mode and exit codes work without a TTY; progress and final output are clear on all host OS families.
- [ ] Stop/resume/status work with persisted run IDs and reflect actual termination/hand-off state.

The implementation handoff and limitations are recorded below. This task must
remain open until the unmet criteria and required scenarios are verified.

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

- Cobra now exposes the documented CLI surface. Help describes onboarding and
  local project/run-status commands; `run`, `resume`, and `stop` fail explicitly
  rather than claiming that a contribution was started, recovered, or stopped.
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

### Changes

- Added the initial command tree and local onboarding, project, auth, doctor,
  and durable status commands in `internal/cli`.
- Added ordered run listing in `internal/store`.
- Updated `spec/cli.md` and the public README to distinguish available behavior
  from commands that remain unavailable.
- Added CLI tests for disabled init/no-overwrite, generated-manifest validation,
  persisted run status, local project selection, JSON failure output and exit
  codes, shared-session logout behavior, handoff metadata filtering, help, and
  unsupported commands.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux amd64, local Go toolchain | PASS |
| `go test -race ./... -count=1` | Linux amd64, local Go toolchain | PASS |
| `go vet ./...` | Linux amd64, local Go toolchain | PASS |
| `GOOS=windows GOARCH=amd64 go build ... ./cmd/altruforge` | Linux cross-build | PASS (compile only; not Windows execution evidence) |
| `GOOS=darwin GOARCH=arm64 go build ... ./cmd/altruforge` | Linux cross-build | PASS (compile only; not macOS execution evidence) |
| `go build -o /home/lephiziel/.cache/opencode/altruforge-mvp13 ./cmd/altruforge` | Linux amd64, local Go toolchain | PASS |
| CLI unit scenarios | Linux amd64 | PASS: init, no-overwrite, validate generated manifest, durable status after reopen, local selection, JSON response, help consistency, argument exit code |
| `/home/lephiziel/.cache/opencode/altruforge-mvp13 doctor --json` | Linux amd64, non-interactive | PASS: emits structured tool/capability results and exit code 4 while required capabilities remain unverified |
| CLI test suite on macOS/Windows CI | GitHub Actions | Previous run exposed a non-portable config-path test (`XDG_CONFIG_HOME` is not honored by Go's native `UserConfigDir` on those hosts); a cross-platform explicit XDG override is now used and re-run evidence is pending |
| Windows/macOS CLI execution | Not run | Not verified |
| Full contribution scenarios (no work, quota, interruption, recovery, Draft PR) | Not run | Blocked: CLI does not yet compose the runtime adapters |
| GitHub/Codex login or live runtime | Not run | Not verified |

### Boundaries

- **MVP-13 is not complete.** `doctor` now tests account readiness, the pinned
  Codex CLI version, and Docker resource controls, but cannot prove the active
  Codex workspace-only profile or host-specific isolation. It therefore reports
  that the full runtime is not ready.
- Production `run`, explicit `resume`, and full-job `stop` are unavailable.
  `status` reads durable states, but does not by itself establish active
  process termination or publication handoff.
- JSON/exit behavior has local unit evidence only. Windows and macOS execution
  and all required CLI end-to-end scenarios remain unverified.
- Runtime adapters now delegate API requests to `gh api` without reading or
  copying its credential. Production run/resume composition, stop propagation
  to the complete executor/provider job, and end-to-end lifecycle evidence
  remain outstanding.
- A pre-existing untracked root file named `altruforge` was present before
  validation. An initial generic `go build ./cmd/altruforge` wrote the new
  binary to that path. Its prior content was not recorded and cannot be
  restored from this work session. The file remains untracked; subsequent
  builds used `/home/lephiziel/.cache/opencode` because the environment's
  `/tmp/opencode` directory is root-owned and not writable by this user.

### Dependency handoff

- MVP-14 can rely on the command entry point and local onboarding build, but
  cannot claim a usable packaged contribution runtime from this work.
- MVP-15 remains blocked on production CLI composition and cross-platform
  end-to-end evidence.

### Review notes

- The PR must remain draft until the unchecked criteria and required scenarios
  are met. Do not describe this partial command surface as a completed MVP.
