# Events and reports

Events use newline-delimited JSON. Reports use JSON. The [event schema](schemas/event.schema.json) and [report schema](schemas/run-report.schema.json) define their draft shapes. The [local check report schema](schemas/local-check-report.schema.json) defines the standalone `check` command's report; it is not a run report or upstream attestation.

## Events

Each event includes `schema_version`, `run_id`, a monotonically increasing `sequence`, an RFC 3339 UTC timestamp, a type, and structured data.

Types cover state changes, task selection, public agent messages, check completion, budget notices, checkpoints, publication, and errors. Events convey user-relevant progress; they do not expose hidden reasoning.

Persist sequence allocation with state. Replaying a checkpoint must not duplicate committed event identities. Redact or omit credentials, authorization headers, session payloads, and sensitive environment values before persistence.

## Reports

A report identifies the run, outcome, repository, task when selected, immutable base/result/policy references, the canonical result tree digest, attempts, required checks, lease generation, and PR when created. For `awaiting_review`, the result tree digest MUST match the tree digest in the durable passing verifier checkpoint, alongside the pinned base and policy.

`usage.available: false` means measurement is unavailable. Do not infer remaining subscription allowance or fabricate token/cost values.

`awaiting_consent` requires durable passing verification and independent-review evidence, but MUST NOT contain a PR or imply publication consent. `awaiting_review` requires a Draft PR and successful local required checks. Upstream CI can still be pending. Other outcomes must not imply a successful handoff.

## Integrity

`result_tree_digest` is `sha256:` followed by SHA-256 over each leaf file in bytewise path order: 8-byte big-endian path length, UTF-8 slash-separated path bytes, NUL, normalized Git mode (`100644`, `100755`, or `120000`), NUL, 8-byte big-endian content length, and SHA-256 of canonical Git blob bytes. The local verifier hashes raw workspace files independently of the writable Git index; if raw bytes do not match the pinned candidate blob, it may normalize CRLF to LF only when that produces the candidate's authenticated blob ID. The verifier separately fingerprints raw workspace bytes to detect changes across checks. It persists the canonical candidate digest and observed candidate commit SHA. A publisher computes the same digest from the immutable result commit tree and supplies it to report generation; both digest and SHA must match the durable verification record.

Artifact hashes and commit references make evidence traceable, not inherently trustworthy. A contributor controls their local machine. The project independently verifies the result and binds its status to the reviewed commit.

Schema validation alone cannot prove that a command ran, that a lease is current, or that a report came from a trusted verifier.

## Local check report

A local check report binds a resolved full base commit, base-reviewed policy
digest, a content-derived candidate ID and candidate tree digest, changed paths and each
configured check result. The report distinguishes `passed`, `failed`, and
`unavailable` evidence. No unavailable check can satisfy a required check.
Comparative regression evidence, when configured, is separate and does not
change the required-check verdict. The command records a reproducible
`altruforge check --base <full-commit>` invocation.

A local check report is contributor-controlled evidence. Passing checks do not
create a task lease or authorize a claim, push, fork, pull request, or any other
publication operation. Project instructions and discovered CI configuration
are not trusted executable inputs to this command.

Every terminal or paused run receives a schema-valid local report, including blocked, failed, cancelled, and no-work outcomes. Missing check evidence is represented by a null exit code and cannot satisfy a required check. If usage cannot be measured, reports MUST set `available` to false and token count and source to null. Reports remain contributor-controlled; trusted project CI independently verifies the immutable result commit and policy.
