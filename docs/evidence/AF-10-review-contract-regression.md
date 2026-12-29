# AF-10 failed-run review-contract evidence

This evidence records the single authorized #116 run and the review adapter
failure diagnosed afterward. It does not change or reclassify that run, its
candidate, lease, or publication state.

## Run record

| Field | Observed value |
| --- | --- |
| Run | `run_56f362d2c4454dd081e9fb3a09f675cf` |
| State | `failed` (`verification_failed`) |
| Attempt count | 1 of 1 |
| Task | `Lephiziel/altruforge#116`, “Document standalone local verification in the README” |
| Base | `20cc4939b41be7e9d75f906c3f41ca69abf934fd` |
| Candidate commit | `b3ddedbd8a85cdb25621c747b5839b09d476f5cb` |
| Candidate tree | `b0eb5073a759cf54c022f03449d559dc8efe2a0b` |
| Reported candidate tree digest | `sha256:e79d9421f02584b6a9dced1fbbbb06939f8fe513c70d15e2dbf7d676bf54d1c0` |
| Changed paths | `README.md` only |
| Checks | Required `tests` and `vet`: passed, exit code 0, neither timed out |
| Review result | Invalid verdict; run failed closed |
| Publication | No task-result PR; no consent digest was generated |

Two elapsed-time observations are intentionally kept separate:

- The launch wrapper measured **304 seconds** from invocation through process
  exit.
- The persisted run store reports **296.142338472 seconds** of run elapsed
  time, from `2026-12-29T02:18:59.745851520Z` through
  `2026-12-29T02:23:55.892912275Z`.

These are different measurements; this report does not treat them as
interchangeable.

## Redacted status and checkpoint

The run store is `~/.config/altruforge/runs.sqlite` on the prepared guest.
It was read in SQLite read-only mode. The relevant persisted fields are:

```json
{
  "run_id": "run_56f362d2c4454dd081e9fb3a09f675cf",
  "state": "failed",
  "attempts": 1,
  "max_attempts": 1,
  "elapsed_seconds": 296.142338472,
  "limit_seconds": 900,
  "mode": "github",
  "resume_phase": "verification",
  "review_checkpoint_state": "session",
  "review_thread_id": "01a2bf9c-2a82-7e91-bba5-ab34f61b0807",
  "base_sha": "20cc4939b41be7e9d75f906c3f41ca69abf934fd",
  "policy_digest": "sha256:597f6c757e151cf91fd219a177511ea35d0d0c47e7e8455b34b3df395c012d81",
  "candidate_sha": "b3ddedbd8a85cdb25621c747b5839b09d476f5cb",
  "candidate_tree_digest": "sha256:e79d9421f02584b6a9dced1fbbbb06939f8fe513c70d15e2dbf7d676bf54d1c0",
  "checks": [
    {"id": "tests", "required": true, "passed": true, "exit_code": 0, "timed_out": false},
    {"id": "vet", "required": true, "passed": true, "exit_code": 0, "timed_out": false}
  ],
  "review": {"blocked": false, "summary": ""},
  "terminal_event": {"state": "failed", "reason": "verification_failed"}
}
```

The empty review summary is not a successful verdict: the review adapter
returned an error before a valid result could be recorded.

The complete 20-event sequence, with checkpoint payloads reduced to
`{"saved":true}` and task selection reduced to non-secret identity metadata,
was:

| Seq. | UTC time | Event | Redacted payload |
| ---: | --- | --- | --- |
| 1 | 02:18:59.745851520 | `run.state_changed` | `created` |
| 2 | 02:18:59.747720573 | `budget.notice` | 900 seconds; 1 attempt |
| 3 | 02:18:59.749413908 | `checkpoint.saved` | saved |
| 4 | 02:18:59.750662295 | `run.state_changed` | `preflighting` |
| 5 | 02:18:59.751964290 | `run.state_changed` | `selecting` |
| 6 | 02:19:03.980205879 | `checkpoint.saved` | saved |
| 7 | 02:19:07.063960485 | `checkpoint.saved` | saved |
| 8 | 02:19:07.068069043 | `run.state_changed` | `claiming` |
| 9 | 02:19:07.070065160 | `task.selected` | issue 116; attempt 1 |
| 10 | 02:20:13.500169919 | `checkpoint.saved` | saved |
| 11 | 02:20:19.092049179 | `checkpoint.saved` | saved |
| 12 | 02:20:19.093980490 | `run.state_changed` | `preparing` |
| 13 | 02:20:19.095134195 | `run.state_changed` | `implementing` |
| 14 | 02:20:19.554422920 | `checkpoint.saved` | saved |
| 15 | 02:21:22.159219173 | `checkpoint.saved` | saved |
| 16 | 02:21:22.161310723 | `run.state_changed` | `verifying` |
| 17 | 02:21:22.162886042 | `checkpoint.saved` | saved |
| 18 | 02:23:32.610765825 | `checkpoint.saved` | saved |
| 19 | 02:23:55.887696797 | `checkpoint.saved` | saved |
| 20 | 02:23:55.891782801 | `run.state_changed` | `failed`; `verification_failed` |

Intermediate durable checkpoints and the run-scoped ranking, implementation,
and review side-effect records were present. Their raw payloads are omitted
because they include private provider references and task material.

## Candidate patch

The exact base-to-candidate README patch is preserved in
[`artifacts/af10-run-116-candidate.patch`](artifacts/af10-run-116-candidate.patch).
Its Git identities were independently read from the immutable guest candidate
repository. This engineering change does not edit that candidate.

## Existing reviewer history and confirmed cause

The checkpoint identifies review thread
`01a2bf9c-2a82-7e91-bba5-ab34f61b0807`. Using the pinned Codex CLI 0.171.0
app-server, the existing thread was read through the supported read-only
`thread/read` method with `includeTurns: true`. No `thread/start`,
`thread/resume`, `turn/start`, or model request was made.

The response contained exactly one completed turn:

- Turn `01a2bf9c-2b08-7260-abc5-5fff81db06f6`.
- Item `msg_09695c204b1b0a4a016b3319a835a887d2ac0c1a9c2a50cb0a`,
  phase `commentary`, 175 UTF-8 bytes: “I’ll compare the README change with
  the local checkout and the stated check evidence, focusing on scope and
  whether the documented `check` behavior matches the CLI contract.”
- Item `msg_09695c204b1b0a4a016b3319bab62887d2b950428f996275cb`,
  phase `final_answer`, 330 UTF-8 bytes:

  ```json
  {"blocked":false,"summary":"The supplied diff adds the standalone check instructions in README.md and meets the stated documentation criteria. Supplied local evidence reports required go test and go vet checks passed. The Markdown and draft contracts check and later publication requirements are not assessed at this local gate."}
  ```

The read response’s thread, turn, and item identities were correlated. The
final answer is valid JSON and independently satisfies the reviewer’s strict
verdict shape. In the pinned adapter, however, `Agent.Run` forwarded all
`item/agentMessage/delta` text without retaining item identity or phase, and
`Reviewer.Review` concatenated that text before decoding. The commentary
therefore preceded the valid JSON in the decoder input, producing
`Codex returned an invalid review verdict`. This confirms the live run’s
failure cause, rather than merely showing a synthetic reproduction.

The generated protocol schema from the same pinned Codex CLI 0.171.0 declares
`turn/start`'s optional `outputSchema`, described as constraining the final
assistant message. The focused fix sends a strict schema there and still
validates the selected final item locally. It selects only one completed
`agentMessage` item with phase `final_answer` from the exact active
thread/turn; commentary is not part of decoder input. Missing, duplicate,
uncorrelated, malformed, oversized, or invalid verdicts remain errors.

The original review text above contains only the review of this README
candidate. Credentials, authentication data, local paths, and unrelated
checkpoint fields are not included.

## Config and trust observation

The approved initial Codex config was 600 bytes with SHA-256
`0c2a9141f6f3fab8b02c63ae7b71f94daf20502d4af6ad288339283aa06ba06f`.
The post-run config snapshot, rechecked after read-only history recovery, had
SHA-256 `4412c6313a39ffa42965eac8b65158c7837a41a70b9031bea8147eed8f830274`.
The observed semantic difference is one additional project trust table for
the run's implementation workspace, with only `trust_level = "trusted"`:

```toml
[projects."/home/af10/.config/altruforge/workspaces/run_56f362d2c4454dd081e9fb3a09f675cf"]
trust_level = "trusted"
```

No other field difference was observed in the final config comparison. The
two trust records already present in the approved initial config remained
unchanged. No separate ranking- or review-directory trust record was present
in the final config snapshot; because the review temp directory is removed
after the phase, this evidence does not infer a persisted trust record for it.

## Outcome boundary

The historical run remains failed and consumed. Its candidate remains
unchanged. The issue remains without `agent-ready`. This evidence does not
authorize another run, resume, candidate mutation, publication, AF-10
acceptance, or AF-11 work.
