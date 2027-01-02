# Run storage contract

`internal/store` is the local SQLite persistence boundary for orchestration. Open a store with `store.Open(path)` and close it when the owning process exits. The schema is versioned with SQLite `user_version`; migration 1 creates `runs`, `events`, and `side_effects`, migration 2 adds durable event-operation fingerprints, and migration 3 adds the run `mode` (`github` or `local`, defaulting existing rows to `github`). Newer schemas and unsupported migration paths fail closed with an error. Do not delete or recreate a database after a migration error.

## Runs and transitions

`Create` accepts a `run_<32 lowercase hex>` ID and positive time limit, using the MVP default of two implementation attempts. `CreateWithLimits` and `CreateLocalWithLimits` accept already-resolved effective time and attempt limits. Creation commits identity, mode, limits, `created` state, and the first `run.state_changed` event in one transaction. `Transition` validates states against [the run lifecycle](../spec/run-lifecycle.md) and atomically commits the new state, attempt counter, event, and operation fingerprint. `candidate_ready` is terminal and has no transition to `publishing`; it is valid only for a local-mode run. Entering `implementing` increments attempts and is rejected once the persisted maximum has been reached. State-changing event IDs are stable idempotency keys: exact replay of a committed ID does not apply another transition or append another event; conflicting reuse is rejected.

The review-mode public path is `created → preflighting → selecting → claiming → preparing → implementing → verifying → paused → awaiting_consent → publishing → awaiting_review`. Explicit `publication.mode: legacy_auto` retains the reviewed direct publication path from verification through `publishing`. The local path skips `claiming` and publication, ending at `candidate_ready`. Selection can end in `no_work`, claim conflicts can return to selection, verification can request another implementation attempt, and active states can end in `paused`, `blocked`, `failed`, or `cancelled`. `awaiting_consent` is durable and is not automatically changed by recovery; only explicit submission or cancellation ends the wait. A paused run resumes through `preflighting`, never by silently continuing an interrupted operation. `RecoverInterrupted` transactionally marks unfinished runs paused and emits recovery state events; callers must provide a fresh recovery ID for each recovery operation.

## Events and checkpoints

`Events(ctx, runID, afterSequence)` returns committed events in increasing sequence order. Sequence allocation and event insertion share the state/checkpoint transaction. Event IDs are unique per run, so replay cannot duplicate a committed identity. Event values use schema version `0.1`, UTC timestamps, and the public event type enumeration. Event/checkpoint data must be JSON objects. The store rejects sensitive field names associated with credentials, authorization, secrets, tokens, sessions, cookies, and API keys; callers must also redact sensitive values before storage because a generic store cannot identify every secret from its value alone.

`SaveCheckpoint` atomically stores the checkpoint, a `checkpoint.saved` event, and its operation fingerprint. Persist a checkpoint before beginning an external operation. Replaying an ID succeeds only when the operation and payload match the committed record; conflicting reuse, including reuse across transition and checkpoint operations, fails. Exact replay of an older checkpoint does not overwrite a newer checkpoint.

## External side effects

Call `BeginSideEffect` before issuing an externally visible request. It commits an `intent` row keyed by a stable effect ID; only then may orchestration contact the external system. On recovery, query `SideEffects` and reconcile `intent` or `observed` records against upstream state before retrying. Advance status with `SetSideEffectStatus` to `observed` and then `complete`. An ambiguous timeout remains an intent/observed effect, not proof of failure. The store never retries external operations itself.

Publication-authority recovery uses this journal boundary as well. Its intent
contains the exact old lease generation, task fingerprint, candidate commit/tree
and deterministic coordinator request identity. A committed coordinator grant
is marked `observed` before the checkpoint's selected lease is atomically
replaced; only then is the journal entry marked `complete`. Reopening after a
crash replays the same coordinator identity and either adopts the exact live
grant or fails closed. It never writes coordinator state or SQLite outside
supported store methods, and does not change run state, attempts, or elapsed
execution time.

## Attempts and elapsed time

The attempts counter and elapsed nanoseconds survive reopen and explicit resume. Use `StartActiveInterval` / `StopActiveInterval` around each active interval; Go's monotonic clock component, not an adjustable wall-clock difference, measures elapsed time within a process. The caller persists elapsed time at checkpoints and before orderly pause/resume. A process killed between persistence points cannot yield an exact monotonic duration after restart; the store deliberately does not infer it from wall-clock timestamps. Orchestration must conservatively enforce the remaining limit when accounting for an interrupted interval. This limitation must not be treated as evidence that time-limit enforcement is complete.

## Privacy and durability

The store accepts only explicitly supplied run/event/checkpoint/effect data and has no API for credentials or provider sessions. Do not put credentials, session exports, authorization headers, or sensitive environment values in any supplied payload. SQLite transactions define the commit boundary: after a forced process exit, committed rows are recovered; uncommitted transactions are rolled back by SQLite. A committed in-flight run is not success and should be passed to `RecoverInterrupted` before explicit resume.
