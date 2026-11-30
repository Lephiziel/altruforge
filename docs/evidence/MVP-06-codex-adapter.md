# MVP-06 Codex adapter handoff

## Task and revision

- Task: [MVP-06](../tasks/MVP-06.md), issue [#8](https://github.com/Lephiziel/altruforge/issues/8).
- Base: `2870fd3` (`origin/main`), including merged MVP-01 (#38) and MVP-04 (#37).
- Provider evidence relied on: [MVP-01 boundary record](MVP-01-boundary.md), especially its Linux/Windows Codex CLI `0.171.0`, JSON-RPC v2, strict `workspace-only` profile, and thread interruption/resume observations.

## Implemented behavior

`internal/agent/codex` implements the small Codex app-server v2 stdio JSON-RPC subset used by Altruforge: initialize/initialized, thread/start, thread/resume, turn/start, user-visible `item/agentMessage/delta`, turn/completed, and turn/interrupt. It requires exactly Codex CLI `0.171.0` and rejects any thread response that does not identify the active `workspace-only` profile. It does not override the configured profile with a weaker thread sandbox; approvals are set to `never`, so sandbox denials fail closed instead of escalating to project code.

The adapter accepts an already-resolved positive run budget and enforces it with a deadline. Cancellation persists an interruption intent before `turn/interrupt`, observes a bounded terminal response, and returns a non-success cancellation result. A successful turn requires a matching thread ID, turn ID, and `completed` terminal status. Partial/malformed JSON, oversized lines, unsupported version/profile, unexpected process death, authentication errors, and quota errors do not produce success. Provider error payloads and non-agent events (including reasoning/tool events) are not exposed. The process environment is allowlisted; provider auth remains provider-owned and is never read or copied by Altruforge.

The adapter persists only the opaque `thr_...` reference and phase through `StoreCheckpointWriter`. Thread-start intent is recorded before creating a thread. An unresolved intent blocks an automatic second start; recovery must reconcile it rather than risk silently creating duplicate sessions. Resume accepts only a validated persisted thread reference. This API is not yet wired into run orchestration.

## Protocol/version matrix

| Surface | Supported | Evidence / limit |
| --- | --- | --- |
| Codex CLI | exactly `0.171.0` | Runtime version gate; other versions fail closed. |
| App-server transport | stdio JSONL; JSON-RPC v2 message schema | MVP-01 generated/exercised v2 schema on Linux and Windows with CLI `0.171.0`; app-server is documented experimental. |
| Required methods | initialize, initialized, thread/start, thread/resume, turn/start, turn/interrupt | Contract fixture plus deterministic fake-server tests. Missing/changed method behavior fails closed. |
| Required permission profile | active `workspace-only` | Must be provisioned in provider-owned Codex config; response checked on start and resume. The profile's host-file/environment enforcement evidence is limited to the MVP-01 Linux and Windows environments. |
| Windows | MXC route observed in MVP-01 | This Go adapter has not yet run natively on Windows. |
| macOS | unsupported/unverified for this handoff | MVP-01's macOS issue waiver does not certify macOS. Public release readiness still requires native macOS evidence. |

## Validation

| Command or scenario | Environment | Result |
| --- | --- | --- |
| `go test ./internal/agent/codex ./internal/store` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS; contract fixture, start/resume, safe checkpoint round-trip, required profile, version gate, error redaction, malformed/truncated JSONL, process death, terminal failure, and cancellation intent/interrupt ordering. |
| Non-reading stdin peer regression: a 256 KiB JSON-RPC request through `io.Pipe` with a 20 ms deadline | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS after review fix; `call` returns `context.DeadlineExceeded` within one second and closes the transport so the blocked write is released. |
| `codex --version`; `codex login status` | Linux amd64 | `codex-cli 0.171.0`; logged in using ChatGPT. |
| Live adapter fail-closed check with the host's default Codex configuration | Linux amd64 | Rejected before `turn/start` because `workspace-only` was not active. This confirms an ordinary/default profile is not silently accepted. |
| Budgeted live smoke: `timeout --signal=INT --kill-after=3s 60s codex exec --sandbox read-only --json --ephemeral --skip-git-repo-check -C <worktree> 'Reply with exactly MVP06_LIVE_SMOKE_OK. Do not call tools, inspect files, or provide anything else.'` | Linux amd64, Codex CLI `0.171.0`, existing ChatGPT login | PASS in one turn; exact response `MVP06_LIVE_SMOKE_OK`, 12 output tokens, 16,701 input tokens (7,040 cached). This validates provider availability only; it does **not** exercise the Go adapter or app-server. No API key or paid API fallback was configured. |
| `CODEX_HOME=<temporary strict-profile home> ALTRUFORGE_CODEX_LIVE=1 go test ./internal/agent/codex -run '^TestLiveAppServerSmoke$' -count=1 -v` | Linux amd64, Codex CLI `0.171.0`; temporary CODEX_HOME with the MVP-01 `workspace-only` profile and a symlink to the existing provider-owned `auth.json` (no credential copy/read); ephemeral Git workspace | PASS; Go adapter completed one live app-server v2 turn in 6.195 seconds under a 40-second run budget. Prompt requested a fixed response and no tools. Temporary CODEX_HOME/workspace removed. Token usage was not exposed by the adapter; subscription usage may apply. |
| `go test ./...`, `go vet ./...`, `go test -race ./...`, `CGO_ENABLED=0 go build ./cmd/altruforge`, `git diff --check` | Linux amd64, Go 1.27.4-X:nodwarf5 | PASS after review fix. |

## Boundaries and follow-up

This adapter task's fixtures and unit tests exercise protocol success and failure handling without consuming provider usage. The separately budgeted live-provider smoke exercised both Codex CLI `exec` and the Go app-server adapter. The adapter has only been run natively on Linux; Windows and macOS native adapter tests remain outstanding. MVP-01 research prototypes are not product runtime evidence. Do not claim complete product isolation, end-to-end recovery, run orchestration, or public macOS support from this package. The required `workspace-only` provider profile must be provisioned outside the project workspace before use.

## Dependency handoff

MVP-10 can build against the normalized `Agent.Run` API and `internal/store` checkpoint integration, while retaining the limits above. It must arrange trusted Codex config provisioning, run-level policy/budget resolution, and reconciliation of unresolved thread-start intents before retry. Native cross-platform adapter evidence remains outstanding; MVP-01's macOS waiver does not remove the public release gate.
