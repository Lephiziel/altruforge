# MVP-06 Implement the Codex agent adapter

Status: implemented in [PR #40](https://github.com/Lephiziel/altruforge/pull/40); maintainer review pending.
Dependencies: [MVP-01](MVP-01.md), [MVP-02](MVP-02.md), [MVP-04](MVP-04.md)

## Outcome

Provide a normalized agent interface using the supported app-server route proven by MVP-01.

## Read first

- [docs/adr/0003-execution-and-authentication.md](../../docs/adr/0003-execution-and-authentication.md)
- [docs/security/authentication.md](../../docs/security/authentication.md)
- [spec/events-and-reports.md](../../spec/events-and-reports.md)

## Acceptance criteria

- [x] Pin/document the supported protocol subset and detect incompatible provider versions or missing required capabilities.
- [x] Support initialization, session start, user-relevant events, completion, interruption, and explicit resume where supported.
- [x] Handle partial/truncated/malformed messages, process death, auth errors, quota exhaustion, and cancellation without a false success.
- [x] Keep provider-owned credentials outside worker-readable storage and never expose raw auth/session payloads or hidden reasoning.
- [x] Persist safe provider session references separately from secrets and honor the effective run budget.
- [x] Run adapter contract fixtures plus a separately recorded budgeted live-provider smoke.

See [MVP-06 Codex adapter handoff](../evidence/MVP-06-codex-adapter.md) for protocol/version evidence, live-provider smoke results, validation, and limitations. The live app-server smoke requires a separately provisioned strict `workspace-only` profile and is opt-in to avoid accidental provider usage in routine tests.

## Out of scope

Claude parity, building a new model tool loop, and paid API fallback.

## Required handoff

Adapter contract results, supported version/capability matrix, and the exact evidence relied on from MVP-01.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.
