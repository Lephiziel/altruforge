# MVP-13 live Linux task-to-Draft-PR evidence

## Task and revision

- Task: [MVP-13](../tasks/MVP-13.md), issue [#15](https://github.com/Lephiziel/altruforge/issues/15).
- Tested revision: `c0c0311a8c0ae979ef7b8636d484be71a7cd7dc7`
  (`fix(cli): include task criteria in independent review`).
- Date: 2026-12-18.
- Review: pending maintainer review; this is operator-observed live evidence,
  not an independent human review.

## Environment

- Linux `7.3.9-arch1-1` x86_64 (`linux/amd64` host).
- Go `go1.27.5-X:nodwarf5 linux/amd64`.
- Git `2.56.1`.
- GitHub CLI `2.108.0`, authenticated as `Lephiziel`.
- Codex CLI `0.171.0`, authenticated, using the active `workspace-only` profile.
- Docker Engine client/server `29.10.2`.
- Disposable public fixture repository `SkinyFlash/test` on its opted-in
  fixture policy: allowed path `README.md`, required `agent-ready` label,
  required check `fixture-check` (`go version`), Docker executor
  `golang:1.27`, `max_active_leases: 1`, `max_open_pull_requests: 2`, and
  Draft-only publication.
- Trusted coordinator workflow pinned to Altruforge commit
  `54a02efb2a1be8c00f71dfb41d443c29771082d3` and the fixture repository's
  `altruforge/leases` state branch.

## Scenario

The disposable issue
[`SkinyFlash/test#1`](https://github.com/SkinyFlash/test/issues/1) was edited
to contain an exact acceptance criterion:

> README.md contains the exact line: `altruforge-mvp13-linux-acceptance`

An earlier live attempt from `443388a` failed before publication with exit
code `5` (`verification_failed`, run
`run_0ac06e471d30419e9c3488d5e9e4413e`): the independent reviewer received
only the issue title, so it blocked the new marker as unsupported. The fix in
`c0c0311` passes the complete selected task scope (task ID, issue number,
title, body, and extracted acceptance criteria) to the reviewer. Its lease was
released through the trusted coordinator before retrying.

Exact live commands from the repository checkout on the tested revision:

```sh
export PATH="$HOME/.local/share/altruforge/codex-0.171.0/node_modules/.bin:$PATH"
export GH_CONFIG_DIR="$HOME/.config/gh"
export OUT="$HOME/.cache/altruforge/acceptance/live-$(date +%Y%m%d-%H%M%S)"
mkdir -p "$OUT" "$OUT/config"
export XDG_CONFIG_HOME="$OUT/config"

go build -o "$OUT/altruforge" ./cmd/altruforge
"$OUT/altruforge" doctor --json > "$OUT/doctor.json"
"$OUT/altruforge" projects add SkinyFlash/test

"$OUT/altruforge" run SkinyFlash/test --max-duration=20m --max-attempts=1 --json \
  > "$OUT/run.json" 2> "$OUT/run.stderr"
```

## Observation

- `doctor --json` exited `0` with `"ready":true` and all recorded checks
  available.
- `run` exited `0` and produced run
  `run_b0de8cdafb6c47babbd6a7743ac66e06` in durable state
  `awaiting_review` with PR
  [#6](https://github.com/SkinyFlash/test/pull/6).
- Stdout progress was written to stderr; stdout JSON remained machine
  readable:

```json
{"pull_request":{"draft":true,"number":6,"upstream_checks":"unknown","url":"https://github.com/SkinyFlash/test/pull/6"},"run_id":"run_b0de8cdafb6c47babbd6a7743ac66e06","schema_version":"0.1","state":"awaiting_review"}
```

- Persisted `status --json` reported the same run as `awaiting_review` with
  the PR URL, elapsed time ~148 seconds, and no credential material.
- Draft PR #6 is open (`isDraft: true`), changes only `README.md`, and has:
  - head/result commit `d914134e438b5af6572f375ad4bb3a61832c4e76`;
  - base `6bbd113b14286c49027edae4211e44d52345c049` (`main`);
  - stable body markers `altruforge-run:run_b0de8cdafb6c47babbd6a7743ac66e06`
    and `altruforge-task:github:SkinyFlash/test#1`;
  - scope, required check evidence (`fixture-check`: passed, exit 0),
    limitations, immutable tree/base/policy references, and AI assistance
    disclosure.
- The trusted coordinator recorded PR #6 in
  `.altruforge/lease-state.json` on `altruforge/leases` under lease
  `lease_a44331ad5ec33a69fc8a12f6f531c30e`, generation 5, with matching
  result commit. `leases` and `reservations` were empty after publication.
- The coordinator claim, publish, and earlier release workflow runs completed
  successfully:
  - release: [run 50343877940](https://github.com/SkinyFlash/test/actions/runs/50343877940);
  - claim: [run 50344327786](https://github.com/SkinyFlash/test/actions/runs/50344327786);
  - publish: [run 50344604480](https://github.com/SkinyFlash/test/actions/runs/50344604480).

## Validation

| Command or scenario | Environment | Result |
| --- | --- | --- |
| `go test ./... -count=1` | Linux amd64, Go 1.27.5 | PASS |
| `go test -race ./... -count=1` | Linux amd64, Go 1.27.5 | PASS |
| `go vet ./...` | Linux amd64, Go 1.27.5 | PASS |
| `go mod tidy -diff` | Linux amd64, Go 1.27.5 | PASS |
| `git diff --check` | Linux amd64 | PASS |
| `./scripts/mvp13_acceptance.sh` with fresh temporary `HOME` and `XDG_CACHE_HOME` | Linux amd64, Go 1.27.5 | PASS (deterministic process fixtures) |
| Live `doctor --json`, project add, and task-to-Draft-PR `run` against `SkinyFlash/test` | Linux amd64 with authenticated GitHub/Codex and Docker | PASS: PR #6, `awaiting_review`, exit 0 |
| Native Windows CI application tests including process acceptance | GitHub Actions on commit `c042fbe` | PASS; Windows live executor remains blocked by Issue #42 |
| Native macOS execution evidence | Not run | Waived by maintainer for MVP-13 task acceptance only |

## Artifacts

- Local private run directory:
  `/home/lephiziel/.cache/altruforge/acceptance/live-20261218-215753`
  containing `run.json`, `run.stderr`, `doctor.json`, the built CLI, and the
  local SQLite run store. It is intentionally outside the repository.
- Failed review-context run directory:
  `/home/lephiziel/.cache/altruforge/acceptance/live-20261218-214359`.
- Public result: [Draft PR #6](https://github.com/SkinyFlash/test/pull/6).
- Trusted publication record: `altruforge/leases` branch,
  `.altruforge/lease-state.json` (`published["6"]`).

## Limitations

- This records one live Linux amd64 task-to-Draft-PR scenario on a disposable
  public fixture. It does not certify public release readiness across the
  complete Windows/macOS/Linux matrix, packaging, or all lifecycle branches.
- The fixture check only runs `go version`; upstream CI review of the Draft PR
  was not observed, and the report correctly records `upstream_checks: unknown`.
- Windows native application tests and VM CLI smoke are separate evidence;
  Windows live executor execution remains blocked by Issue #42.
- The macOS execution waiver applies only to MVP-13 task acceptance and does
  not change public release platform requirements.
- The independent review is a fresh model review session, not human approval.
  Maintainer review and merge decisions remain authoritative.
