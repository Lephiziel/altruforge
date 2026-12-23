# Testing strategy

For planned work, see the [task-specific validation](plan/README.md), [distributed design](design/distributed-development.md) and [evaluation protocol](product/evaluation.md). Keep single-run recovery tests as a compatibility suite when adding local, owner or multi-worker modes.

Before claiming a new concurrency limit, inject lost responses, delayed closures, stale worker generations, cancelled siblings and a combined regression. Record the observed worker count, host topology, peak resource use, review queue occupancy, duplicate effects and cleanup. Label simulated results and live results separately.

Tests must demonstrate the behavior promised by the selected task and the draft contracts. Keep normal tests offline with deterministic clocks, temporary repositories, and controlled provider/forge fixtures.

| Surface | Required evidence |
| --- | --- |
| Project validation | Unknown fields/versions, malformed YAML, duplicate keys, invalid paths, incompatible capabilities, and disabled project |
| Policy | Allow/deny precedence, protected configuration, stricter combined limits, and untrusted text attempting to broaden authority |
| Store and state | Crash recovery, migration behavior, transition rules, event ordering, and replay without duplicate side effects |
| Agent adapter | Success, malformed or truncated messages, unsupported versions, interruption, quota/auth failures, and explicit resume |
| Executor | Resource limits, image pinning, workspace boundaries, environment filtering, and complete termination |
| Coordinator | Concurrent claims, CAS conflict retries, expiry, renewal, replay, stale generations, and revoked access |
| Selection | Deterministic eligibility, closed/assigned/excluded issues, missing acceptance criteria, and no eligible work |
| Verification | Required check failure, timeout, missing evidence, scope violations, and independent review findings |
| Publication | Lost response, duplicate request, existing PR reconciliation, stale lease, changed base, and immutable result references |
| CLI | Stable exit codes, JSON mode, no secret leakage, budget notification, and clean interruption |
| Platforms | Actual execution, spaced/Unicode paths, and non-interactive operation on each supported release route; initially Linux amd64 under ADR 0005 |

## Layers

Unit tests cover rules and state. Adapter contract tests check capability behavior. Integration tests use real Git, SQLite, subprocesses, and the executor. End-to-end tests use a dedicated repository and account, never an unsuspecting upstream project.

Live provider tests are opt-in and budgeted. Record the provider/runtime versions and actual environment. The [evidence index](evidence/README.md) records accepted Linux live and controlled process results with their limits; reuse them where applicable rather than treating an old bootstrap disclaimer as current status.

The [first-release scope](adr/0005-linux-amd64-first-release.md) does not require unavailable Windows/macOS live hosts for Linux MVP-15 acceptance. Keep native application/package CI for those targets and retain historical evidence, without counting it as a complete contribution run. Apply the same runtime qualification requirements before promoting any experimental target later.

## Evaluating contribution quality

Use a small, preselected set of real tasks with explicit acceptance criteria. Compare with the same coding tool and a similar budget. Include unsuccessful runs, review corrections, setup time, and later regressions.

For a bug fix, a regression should fail against the original behavior and pass with the fix where practical. A second model's agreement is supporting review, not proof.

## Required CI evolution

The workflows check documents/contracts, native Go application tests on three OS families, executor integrations, and the declared package matrix. Preserve configured required checks. Executor and live-provider evidence remain separate jobs or recorded release checks; they must not be represented by an unrelated green badge or treated as full contribution evidence on experimental hosts.
