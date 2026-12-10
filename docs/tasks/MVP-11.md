# MVP-11 Implement independent verification and report generation

Status: implementation complete locally; follow-up review fixes for Git object authentication, digest conformance, bounded scanning, and line-ending checkouts are under validation.
Dependencies: [MVP-03](MVP-03.md), [MVP-07](MVP-07.md), [MVP-10](MVP-10.md)

## Outcome

Make local handoff depend on actual checks, scope compliance, and an independent review session.

## Read first

- [spec/verification.md](../../spec/verification.md)
- [spec/events-and-reports.md](../../spec/events-and-reports.md)
- [spec/schemas/run-report.schema.json](../../spec/schemas/run-report.schema.json)

## Acceptance criteria

- [x] Evaluate changed paths against pinned policy and protect verifier configuration from the working patch.
- [x] Run required checks in the executor and record ID, observed exit status, timeout, and pass/fail metadata.
- [x] Block handoff when any required check fails, times out, or lacks required evidence.
- [x] Use a fresh review context with task/diff/evidence; a review may block but never override a failed required check.
- [x] Generate schema-valid reports for all terminal/paused outcomes; unavailable usage remains explicitly unavailable.
- [x] Treat local reports as contributor-controlled inputs and document trusted upstream checking separately.

## Out of scope

An LLM-only quality certificate and claims that local success means upstream CI or human review passed.

## Required handoff

Negative verifier cases, report fixtures, and command/review evidence tied to immutable references.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Implementation handoff (2026-12-05)

### Task and revision

- Task: MVP-11, [Issue #13](https://github.com/Lephiziel/altruforge/issues/13).
- Branch: `implementation/mvp-11-verification`, based on merged MVP-10 PR #46 (`4a7f4a6`).
- Implementation revision: `b7d75a2` (`fix: bind verification to immutable candidate`); PR #47 head.

### Resulting behavior

- `internal/verify` checks changed paths against pinned policy and hard-protects verifier/runtime policy paths. `GitWorkspace` reads the pinned base and candidate commit with Git tree/object plumbing and compares them to a raw filesystem walk. It rejects ignored and non-ignored untracked files unless they are part of the immutable candidate `HEAD`, does not consult the writable Git index, and does not run `git diff`, checkout, clean filters, or checkout-selected text conversion. Submodules and nested Git metadata fail closed.
- Pinned commit and recursive tree payloads are re-hashed against their expected Git object IDs before they are trusted; blob payloads are likewise checked when rendered into review diffs. File scanning streams bytes into Git and SHA-256 hashers. The report digest uses canonical candidate blob bytes; CRLF-to-LF is accepted only when it reproduces the immutable candidate blob ID. A separate raw-workspace fingerprint detects persistent changes across checks. This handles `autocrlf`, `text/eol` and `-text` checkout cases without executing filters or consulting global conversion configuration.
- `ExecutorRunner` runs pinned project checks in the prepared executor and records ID, exit code if observed, timeout and pass/fail. Failed, timed-out, missing-evidence required checks prevent review/handoff.
- The verifier compares path/diff/tree snapshots before and after each check and rejects source mutations; it rechecks scope immediately before review. Durable evidence includes the pinned base, policy digest, candidate commit SHA, and canonical candidate tree digest. `awaiting_review` reports require those values to match the immutable result metadata, plus PR head SHA equal to result SHA.
- `codex.Reviewer` starts a fresh Codex thread, never resumes the implementation thread, exposes only the review payload (not the implementation workspace), durably records an isolated review reference and requires a strict JSON verdict. Review errors, malformed verdicts and blocking findings fail closed.
- `OrchestratorAdapter` integrates this gate with MVP-10's durable verification checkpoint. The no-work path now persists `no_work` as a terminal state.
- `GenerateReport` builds/validates reports from durable run and verification evidence for all paused/terminal outcomes. Usage remains false/null/null unless measured. Added schema fixtures for failed, paused, blocked, cancelled and no-work outcomes.
- Local reports are contributor-controlled; trusted project CI still checks the exact immutable result and policy.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `go test ./... -count=1`; `go test -race ./... -count=1`; `go vet ./...`; `CGO_ENABLED=0 go build -o /tmp/opencode/altruforge-mvp11 ./cmd/altruforge`; `git diff --check` | Linux amd64 | PASS |
| `go test ./... -count=1`; `go test -race ./... -count=1`; `go vet ./...`; `CGO_ENABLED=0 go build -o /tmp/altruforge-mvp11 ./cmd/altruforge`; `git diff --check` | Linux amd64, after live-review fixes | PASS |
| `go test ./... -count=1`; `go test -race ./... -count=1`; `go vet ./...`; `CGO_ENABLED=0 go build -o /tmp/altruforge-mvp11-followup-20261209 ./cmd/altruforge`; `git diff --check` | Linux amd64, follow-up review fixes | PASS |
| Follow-up verifier regressions: global `core.autocrlf=true`, `text eol=crlf`, `-text` literal CRLF, immutable Git object hash mismatch, normative fixed result-tree digest vector | Linux amd64; local Git repos | PASS |
| End-to-end report identity: LF and CRLF worktrees for one candidate SHA through `Verifier` and `GenerateReport` | Linux amd64; local Git repo and persisted verification-shaped checkpoint | PASS: both checkouts persist the same canonical candidate digest; raw workspace fingerprints differ; reports accept the same immutable tree digest |
| Targeted verifier regressions: `TestGitWorkspaceNeverExecutesConfiguredFilters`, `TestGitWorkspaceDetectsIndexHiddenProtectedChangesBeforeChecks`, and `TestGenerateReportCannotRebindVerifiedCommitAToCommitB` | Linux amd64; local Git repos and outside-workspace marker | PASS: clean/process filter commands not run; assume-unchanged and skip-worktree edits detected; commit B cannot reuse commit A verification |
| `ALTRUFORGE_DOCKER_INTEGRATION=1 go test ./internal/verify -run '^TestDockerIntegrationExecutorRunner$' -count=1 -v` | Linux amd64; Docker Engine client/server 29.10.1; BusyBox `busybox@sha256:73aaf090f3d85aa34ee199857f03fa3a95c8ede2ffd4cc2cdb5b94e566b11662` | PASS: live prepared-executor exit 0 and exit 17 evidence |
| Codex reviewer protocol fixture | Linux amd64, fake app-server and real SQLite | PASS: fresh thread, no resume, empty isolated review directory, namespaced checkpoint and completed side-effect state |
| `/tmp/opencode/mvp11-pr-docs/bin/check-jsonschema --check-metaschema spec/schemas/*.schema.json` | Linux, check-jsonschema 0.40.0 | PASS |
| `/tmp/opencode/mvp11-pr-docs/bin/check-jsonschema --schemafile spec/schemas/project.schema.json examples/project.yaml .altruforge/project.yaml` | Linux, check-jsonschema 0.40.0 | PASS |
| `/tmp/opencode/mvp11-pr-docs/bin/check-jsonschema --schemafile spec/schemas/run-report.schema.json examples/run-report*.json` | Linux, check-jsonschema 0.40.0 | PASS, all terminal/paused fixture cases |
| `/tmp/opencode/mvp11-pr-docs/bin/check-jsonschema --schemafile spec/schemas/event.schema.json examples/event.json`; `/tmp/opencode/mvp11-pr-docs/bin/check-jsonschema --schemafile spec/schemas/task-lease.schema.json examples/task-lease.json` | Linux, check-jsonschema 0.40.0 | PASS |
| `npx --yes markdownlint-cli2@0.23.2 "**/*.md"` | Linux | PASS, 71 files |
| Maintainer review | PR #47, latest reviewed revision `dca58de` | Initial and subsequent findings have targeted fixes in the current worktree; independent re-review pending |
| Follow-up review regressions | Linux amd64; local Git repos | PASS: recursively consumed Git object payloads are authenticated; result digest matches an independent fixed contract vector; scanning is streaming; tested CRLF conversions match candidate identity while preserving literal `-text` bytes and report identity |

### Boundaries and dependency handoff

- The CLI has not yet composed these runtime dependencies; MVP-13 owns user-facing run/report commands. Its verifier builder must source policy/checks from the pinned manifest and executor identity from the durable prepared checkpoint.
- A fresh model review is not human review or a correctness certificate. Reports are structurally validated, not trusted attestations.
- Checks still execute against the mutable project workspace; the verifier rejects persistent path/diff mutations around each check, but does not provide an immutable filesystem snapshot or detect a check that mutates and restores content before it exits. Local verification evidence remains contributor-controlled.
- The publisher/report caller must compute `result_tree_digest` from the immutable result commit tree; report generation requires the result SHA, tree digest, base, and policy to match the durable verification checkpoint. This remains contributor-controlled local evidence, so trusted project CI must independently verify the commit and policy.
- MVP-12 can consume the adapter's verified result and must enforce it before publication. MVP-13 can compose the report API into CLI commands. Cross-platform/live Codex review evidence remains a release gate.
