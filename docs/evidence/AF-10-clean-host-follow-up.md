# AF-10 clean-host follow-up and approval packet

## Status and scope

This is a new, supplemental observation for AF-10 #94. It does not revise or
replace the historical [self-use record](AF-10-self-use.md). The task remains
open and **HOLD**. This follow-up completes the feasible clean-host and offline
preparation only; it does not qualify the live owner workflow or Phase 1.
It is self-use evidence only and remains separate from the external adoption
pilot in #82.

No model turn, task claim, issue-label change, owner publication, Draft PR, tag,
or release dispatch occurred. The proposed task and activation diff below are
review material only.

## Clean disposable Linux amd64 environment

- Fresh guest: Ubuntu Server 24.04.5 LTS, Linux amd64, kernel
  `6.8.0-155-generic`, launched under QEMU/KVM. The guest came from the official
  `noble-server-cloudimg-amd64.img`; its SHA-256 matched the publisher's
  `SHA256SUMS`: `8b30889c4dd7210ebb9a875fb57ea0a678064afcbeea2c73fc921352dacf8757`.
- The guest was a first-boot cloud image with a new temporary SSH key, isolated
  home, no copied host GitHub/Codex sessions, and no shared project checkout.
  QEMU forwarded SSH only on host loopback. No credential or Docker socket was
  mounted into a worker.
- Source: `https://github.com/Lephiziel/altruforge`, detached at merged
  `origin/main` SHA
  `c0166869cf6722c72fcab03a09fba5a6e07d6f37`.
- The host worktree used for this follow-up was clean at that SHA before
  documentation edits. The guest source clone was clean before tests; the
  standalone check candidate intentionally added only
  `docs/AF-10-disposable-local-check.md`. A separate temporary local proposal
  repository contained the simulated policy activation and one disposable
  `README.md` edit. Neither candidate was pushed.
- Toolchain: Go `1.27.5 linux/amd64`; Git `2.43.0`; GitHub CLI `2.108.0`;
  Docker client/server `29.10.2`; Codex CLI `0.171.0`; system Node.js
  `18.19.1`; isolated documentation-tool Node.js `22.24.0`; npm `9.2.0`;
  Python `3.12.3`.
- The CLI was built in the guest with
  `go build -o "$HOME/.local/bin/altruforge" ./cmd/altruforge`.
  `go version -m` reported Go `1.27.5`, Linux/amd64,
  `vcs.revision=c0166869cf6722c72fcab03a09fba5a6e07d6f37`, and
  `vcs.modified=false`. Binary SHA-256:
  `e6652ec1a9576771acf5855490e6162d3ba1a73dbe17ec0f23f61ba5222aee83`.

The clean-host timing window began at `2026-12-28 10:08:40 +05:00`, before
downloading and provisioning the guest. The initial environment/toolchain and
source-demo readiness checkpoint was `10:17:32 +05:00`, an agent elapsed
interval of **8m52s**. This interval includes VM boot, package installation,
source checkout, CLI build, demo, and readiness probe; it is not an active-human
measurement. A later continuation began at `11:13:48 +05:00` and completed at
`11:19:03 +05:00` (**5m15s agent elapsed**) for rechecking authorization,
provider/Docker status, the standalone check, and fixtures. It did not repeat
guest provisioning. These are elapsed wall-clock windows, not active-human
measurements; intervals between checkpoints are not attributed to setup work.

| Human-work measure | Observation |
| --- | --- |
| Setup | No active human minutes were measured; the guest setup interval above is agent elapsed time. |
| Issue preparation | No issue was created or prepared for activation. The proposed text below is not an activated issue; human minutes are unknown. |
| Active review | No task result was reviewed; minutes are unknown. |
| Correction/rework | No task result required correction; minutes are unknown. |

## Authentication and doctor

Supported command surfaces were checked without supplying credentials or
starting a model:

- `gh auth login --help` documented the supported browser flow.
- `codex login --help` documented `codex login --device-auth`.
- `altruforge auth status --json` exited 0 and reported both GitHub and Codex
  as unauthenticated.
- `gh auth status --hostname github.com` exited 1: not logged in.
- `codex login status` exited 1: `Not logged in`.
- `altruforge doctor --json` exited 4. Git, gh, Codex CLI/version, Docker CLI,
  and Docker daemon resource controls were available; GitHub auth, Codex auth,
  and the authenticated `workspace-only` app-server profile were unavailable.
  No model turn was attempted.

Authentication is the remaining setup blocker for a real run. Do not copy the
host sessions into the guest. Complete the documented browser/device sign-in in
the guest under the account owner's control, then rerun `auth status` and
`doctor`; stop if the exact version/profile is not reported ready.

## Standalone local-only verification

The source demo was run from the fresh guest:

```sh
bash scripts/try-local.sh "$HOME/.local/bin/altruforge"
```

It passed all three steps: generated a fictional disabled project in a
Unicode/spaced temporary path, validated the disabled policy, and rejected
`auto_merge: true`. Its trap removed the temporary project.

The standalone local check was then run on a disposable candidate, not merely
`init`/`validate`. The candidate added one untracked file under `docs/`. A
temporary `PATH` guard would fail and log if `gh` or `codex` were invoked. Both
guards remained untouched.

```sh
altruforge check --base c0166869cf6722c72fcab03a09fba5a6e07d6f37 --json
```

Exit 0; report status `passed`; required `tests` and `vet` each exited 0;
`publication_authorized` was false. Report identities:

- Policy: `sha256:f712b5c2a37bf0c7d1afb633d3b6aac3ec3e60586ffef6915801a3fddf4ccedc`
- Candidate: `sha256:bfec85dae3a618933ac8be3bdbed85f6e26fefb5cac06b6c5e49abb2fd9dbc67`
- Candidate tree: `sha256:847ae8b02087410a55d2bc4bc78fd8623ad4bbd0f99ed6c6d453952a999cc5f0`
- Changed path: `docs/AF-10-disposable-local-check.md`
- Agent elapsed for this check: 141 seconds.

On the continuation, the same check first exited **2** because Python unit-test
bytecode under `scripts/__pycache__/` was inside the candidate scope. Only those
generated `.pyc` files in the disposable guest checkout were removed. The
rerun exited **0** and reported status `passed`, `publication_authorized=false`,
and `tests`/`vet` exit 0. `gh` and `codex` guards remained untouched. The
candidate report identities were:

- Policy: `sha256:f712b5c2a37bf0c7d1afb633d3b6aac3ec3e60586ffef6915801a3fddf4ccedc`
- Candidate: `sha256:abcd857de9f73f1af5cc5fbda704d32706d27c00e927e9cc4705b03bd1f9979c`
- Candidate tree: `sha256:271f4e7da487dc39dec61267d4cbed3ca5ff6644d0726f77340809b79f622a3e`
- Changed paths: `docs/AF-10-disposable-local-check.md`,
  `docs/evidence/AF-10-clean-host-follow-up.md`, and
  `docs/evidence/README.md`.
- Agent elapsed: 131 seconds.

The check was repeated against a local-only, disposable commit containing the
proposed activation manifest diff below. The commit was not pushed and has no
GitHub remote. A separate disposable README edit was checked:

- Fixture base commit: `daad66561761a5b59579bd10f5cd6670949da51b`
- Result: `passed`, exit 0; required `tests` and `vet` both exited 0;
  `publication_authorized=false`; `gh` and `codex` guards were not invoked.
- Predicted policy digest for the exact proposed manifest content:
  `sha256:94aa3dc4b03ac3f5236728d9b2ec6c26fd37e80d6cdd0c5aa761e2518282ce2f`.
- This digest was produced in a local proposal fixture, not from an activated
  main-branch policy. Recompute it against the actual merged activation base
  before any run; a mismatch means stop and seek approval again.

## Process, failure, recovery, and executor fixtures

All commands below ran in the fresh guest against the clean source SHA, using
controlled fixtures. They did not select a task or contact the forge.

- `go test ./internal/cli ./internal/publish ./internal/verify ./internal/executor -count=1`
  — PASS, all four packages.
- `go test ./internal/cli -run '^TestProcess' -count=1 -v`
  — PASS: local CLI contract, pause/resume, crash recovery, child termination,
  and cancellation while waiting for publication; continuation rerun exit 0,
  six tests passed.
- `go test ./internal/agent/codex -run 'TestCancellationInterruptsAndPersistsBeforeNonSuccess|TestWireCallCancellationUnblocksBlockedWrite' -count=1 -v`
  — PASS: durable interrupt ordering and cancellation of a blocked app-server
  write; continuation rerun exit 0, two tests passed. Fixture only, no Codex
  login/model turn.
- `go test ./internal/publish -run 'TestPublishLostResponseReconcilesWithoutCreatingDuplicate|TestOwnerPublishLostResponseReconcilesWithoutCreatingDuplicate|TestOwnerPublishCrashRecoveryAfterAmbiguousDraftCreation|TestPublishLostResponseRecoveryCanCompleteAfterStartupPause|TestPublishLostResponseDoesNotRecreatePRClosedBeforeRetry' -count=1 -v`
  — PASS: fork and owner lost-response/restart reconciliation fixtures; fakes
  only, no live branch or PR; continuation rerun exit 0, five tests passed.
- `go test ./internal/verify -run '^TestChecksFailurePreventsReview$' -count=1 -v`
  — PASS: controlled required-check failure blocks review; continuation rerun
  exit 0, one test passed.
- `go test ./internal/cli -run '^TestSubmitAndCancelRaceWithFakeForgeInBothOrders$' -count=1 -v`
  — PASS: controlled submit/cancel race in both orders; continuation rerun
  exit 0.
- `ALTRUFORGE_DOCKER_INTEGRATION=1 go test ./internal/executor -run '^TestDockerIntegrationRunAndCancellation$' -count=1 -v`
  — PASS on Linux amd64; test duration 36.49 seconds. The actual Docker Engine
  exercised digest resolution/checkpoint, worker execution, denied and
  allow-listed egress, cancellation, and cleanup. Continuation rerun exited 0
  in 26.25 seconds.

Docker was reachable at `29.10.2/29.10.2`. The current configured worker image
was pulled and resolved as:

```sh
docker info --format 'server={{.ServerVersion}} os={{.OSType}} arch={{.Architecture}}'
docker pull docker.io/library/golang:1.27
docker image inspect docker.io/library/golang:1.27 --format 'id={{.Id}} os={{.Os}} arch={{.Architecture}} digests={{json .RepoDigests}}'
docker pull docker.io/ubuntu/squid:6.13-25.04_edge
docker image inspect docker.io/ubuntu/squid:6.13-25.04_edge --format 'id={{.Id}} os={{.Os}} arch={{.Architecture}} digests={{json .RepoDigests}}'
```

- `docker.io/library/golang:1.27` →
  `golang@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a`
- Integration fixture images after execution:
  `busybox@sha256:850f8d5ddea5167d5818f023fbbf809d9dcffc9d3c844e597e26b27b401ab7d5`,
  `golang@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa`,
  and proxy
  `ubuntu/squid@sha256:3de2e64f0ca6efdac3e98557607dc0f23050037f3885016d5d5bfcf9950501b8`.

All inspected images were `linux/amd64`. After the integration test,
`docker ps -a` was empty and only the standard `bridge`, `host`, and `none`
networks remained. No daemon socket was mounted into worker containers.
The continuation readiness probe reported Docker client/server `29.10.2`,
daemon OS `linux`, architecture `x86_64`, and zero remaining containers.

## Repository documentation checks

After adding this supplemental record and the index link, the following
documentation checks passed in the guest:

- `PATH="$HOME/.local/node-v22/bin:$PATH" npm exec --yes --package markdownlint-cli2@0.25.0 -- markdownlint-cli2 "**/*.md"`
  — exit 0; 127 Markdown files, zero issues.
- `check-jsonschema --check-metaschema spec/schemas/*.schema.json`
  — exit 0.
- The project, run-report, local-candidate, event, and task-lease example
  schema checks from `.github/workflows/documentation.yml` — exit 0.
- `python3 -m unittest discover -s scripts -p 'test_*.py' -v`
  — exit 0; 16 tests passed.
- `python3 scripts/plan.py check` — exit 0; 28 task cards validated.
- `git diff --check` — exit 0.

The Go package, process, fixture, and Docker integration commands above also
returned exit 0. The explicitly failed setup/readiness probes and their
corrections are listed below.

## Observed failures and friction

- The first guest SSH connection timed out during the cloud-init boot window
  (exit 255); a later connection after boot passed.
- On the continuation, `altruforge check --base
  c0166869cf6722c72fcab03a09fba5a6e07d6f37 --json` first exited **2** because
  generated Python bytecode in `scripts/__pycache__/` violated candidate scope.
  The check correctly failed closed. After removing only the generated cache
  files from the disposable guest checkout, the same command exited **0** and
  passed both required checks (details above).
- The first checksum command piped a checksum record to `sha256sum` without
  check mode (exit 1). The official expected hash and downloaded image were
  then compared directly and matched.
- The first source build was run from the home directory rather than the cloned
  module (exit 1, no `go.mod`). Re-running from the checkout passed.
- One auth-status probe used an incorrect relative binary path (exit 127);
  the corrected absolute path returned the expected unauthenticated status.
- A non-login SSH probe did not source the isolated user PATH, so bare `codex`
  was not found (exit 127); sourcing the guest profile made the exact
  `codex login status` command run and report `Not logged in`.
- The first Markdown lint run used Node.js `18.19.1`; `markdownlint-cli2
  0.25.0` requires Node.js 22 and failed with an unsupported-engine warning and
  syntax error. A checksum-verified Node.js `22.24.0` was installed in the
  guest user's isolated directory, after which the lint check was rerun.
- That first lint run also identified table parsing errors where Go test
  regular-expression alternation pipes were embedded in table cells. The
  command/result records were changed to list items; the lint check was rerun.
- `doctor` exited 4 because the clean guest has no GitHub/Codex sessions and
  consequently cannot confirm the authenticated `workspace-only` profile.
- PR #114's GitHub `executor-integration-windows` job failed (check run
  `161527126624`, conclusion `failure`): the Windows-to-WSL Docker CLI query
  exceeded 30 seconds before the run store opened. The immediate direct WSL
  diagnostic then showed Docker Engine `29.1.3` active and returned exit 0.
  This is a separate Windows-host CI observation, not a Linux guest test
  failure; it remains unresolved and the PR is not fully green.
- No source demo, local check, controlled Go fixture, or opt-in Linux executor
  test failed. The skipped-executor limitation from the 2026-12-26 historical
  record is superseded only for this new clean-guest observation.

The local demo removed its temporary directory. Executor fixtures cleaned their
containers and temporary networks. The disposable candidates and the VM contain
only temporary local test data. No live GitHub write occurred.

## Proposed approval packet

**No exact live-run approval was found.** At the time of this check, #94 was
open, unassigned, and had no comments. The merged #113 review was an automated
documentation review, not maintainer approval of an owner task, scope, or
budget. There were no open issues labeled `agent-ready`. The proposal below is
not an issue, has not been labeled, and is not authorized to run.

The continuation re-read the full current #94 body and comments and PR #114's
reviews/comments. #94 still requires a separate maintainer decision for the
live task and budget and has no comments; PR #114 has no maintainer approval.
Its only review entry says the automated reviewer could not review due to
insufficient quota. The current conversation authorizes non-model preparation
and explicitly keeps the live run pending exact maintainer approval. None of
these sources authorizes activation or a provider turn.

### Proposed fresh task text

**Title:** Document standalone local verification in the README

```markdown
The README explains a local candidate run but does not show how to independently
check an existing change without selecting work or invoking a model.

Document the standalone `altruforge check` path in `README.md`. Keep this as a
documentation-only change; do not modify runtime behavior, project policy,
issue labels, coordinator configuration, or publication settings.

## Acceptance Criteria

- Show how to build the CLI and run `altruforge check --base <full-commit-sha>`
  against a local change, including the optional JSON report.
- Explain that the base-pinned manifest controls candidate scope and required
  checks, and that Docker isolation must be available.
- Explain passed, failed, and unavailable check outcomes.
- State that `check` makes no GitHub request, does not invoke a model, claim a
  task, or publish; a local pass is not an upstream attestation or publication
  authorization.
- Keep the change limited to `README.md`.

**Allowed task write paths:** `README.md` only. The base-pinned manifest,
coordinator workflows, task/issue eligibility, and publication settings are
read-only for the task; the separate, reviewed activation diff below is not
part of the task implementation.

## Independent Checks

- The base-pinned project checks `go test ./...` and `go vet ./...` pass in the
  controlled executor.
- The required GitHub “Markdown and draft contracts” check passes on the
  resulting task PR.
```

This is a proposed new issue body, not a created or selected issue. If approved,
the maintainer must create it and make only this issue eligible using the
already-configured `agent-ready` label. The current open queue had no such
issues.

### Repository and pins

- Repository/account: public `Lephiziel/altruforge`; proposed owner account
  `Lephiziel`. Before any write, Altruforge must freshly resolve numeric user
  and repository-owner identities and push permission and fail closed unless
  they agree.
- Current pre-activation source SHA:
  `c0166869cf6722c72fcab03a09fba5a6e07d6f37`.
- Current unmodified policy digest, measured by the passing local check:
  `sha256:f712b5c2a37bf0c7d1afb633d3b6aac3ec3e60586ffef6915801a3fddf4ccedc`.
- Proposed activation policy digest from the local fixture:
  `sha256:94aa3dc4b03ac3f5236728d9b2ec6c26fd37e80d6cdd0c5aa761e2518282ce2f`.
  It must be independently re-read from the actual merged policy before a run.
- Proposed worker: `linux/amd64`,
  `golang@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a`.
  Proposed allow-list proxy:
  `ubuntu/squid@sha256:3de2e64f0ca6efdac3e98557607dc0f23050037f3885016d5d5bfcf9950501b8`.
- Coordinator caller and `integration_sha`:
  `81960bd1c403f2d1df2805f0cf14b347df0fdabe`.
  Reusable workflow action pins: checkout
  `3d3c42e5aac5ba805825da76410c181273ba90b1` and setup-go
  `d8cbb8045d7f43706b9177cceb36c1f91a6644d5`.
- The exact post-activation main commit does not exist yet. The local fixture
  commit `daad66561761a5b59579bd10f5cd6670949da51b` is not a GitHub/base
  revision. The eventual merged activation SHA must be recorded before launch;
  any policy digest or pin mismatch voids this packet.

### Required maintainer-reviewed activation diff

Apply only through a separately reviewed change to the trusted default-branch
manifest. This diff is proposed and has **not** been applied:

```diff
 limits:
-  max_duration_seconds: 1800
-  max_attempts: 2
+  max_duration_seconds: 900
+  max_attempts: 1
 publication:
   mode: review
+  target: owner
   draft: true
   auto_merge: false
```

Leave `enabled: true`, required/excluded labels, path grants, the existing
single-lease/single-open-PR limits, branch prefix, network policy, checks, and
coordinator pins unchanged. Do not add any task label until the exact task and
activation are approved. After approval, create and label only the proposed
issue, then verify it is the only eligible issue.

### Provider and budget request

Request permission for exactly one supervised run with:

- Codex CLI `0.171.0`, ChatGPT sign-in, model `gpt-6-luna`, reasoning `medium`,
  and the documented `workspace-only` profile. The proposed config hash
  reference is `sha256:233d44fceec9a494ec3759c1072ac88df41b1da0632d2692eab5b73e9ff1eea0`;
  the guest currently has no config/session. Reconfirm exact effective config
  and hash after supported login; do not silently substitute a model/profile.
- No `OPENAI_API_KEY`, API billing, or billing fallback. Use only the account
  owner's existing ChatGPT subscription allowance. The historical MVP-15
  allowance does not apply.
- One task-selection/ranking pass, one implementation attempt, and one
  independent-review pass; no retries. The one-attempt limit is enforceable;
  the runtime does not provide a precise subscription-dollar or total-token
  guarantee. Requested paid API spend is exactly **$0**. Stop if another
  provider pass is needed or quota/auth is unclear.
- A hard runtime cap of **15 minutes (900 seconds)** via the policy and
  `--max-duration=15m`, with `--max-attempts=1`.
- `publication.mode: review`, owner target, `draft: true`, `auto_merge: false`,
  and at most one Draft PR. Submission occurs only after reviewing the exact
  immutable result and a separate explicit submit consent.

### Stop, cleanup, and reconciliation

Stop before or during a run if the exact approved task is not the sole eligible
issue; the merged source/policy/config/image/coordinator pins differ; the
authenticated account-owner identity or push rights are ambiguous; doctor or
`workspace-only` is not ready; scope or candidate changes outside `README.md`;
any required check fails or is unavailable; a worker mutates the candidate;
auth/quota is unclear; credentials appear in worker/report output; an attempt
or review would need retry; or the 900-second limit is reached.

On stop, preserve the run ID and durable publication intent. Inspect status and
reconcile the same run's branch, task marker, and Draft PR against the exact
immutable result before any retry. Never create a new run to resolve an
ambiguous write, never update an existing branch to a different result, and
never merge. Keep any created Draft PR open for maintainer review. If no PR was
created, leave lease cleanup to the coordinator's documented reconciliation or
expiry; do not make manual upstream state changes.

## Approval request

Maintainer: please approve or decline this exact proposed task text, the
activation diff, provider/model/config and 15-minute/one-attempt/one-Draft-PR
budget. Approval would be conditional on verifying the actual post-merge base
SHA and policy digest match the approved content, completing supported auth in
the guest, and confirming the fresh `workspace-only` doctor result. If any
condition differs, no live run starts without renewed approval.

Until that explicit approval is recorded, stop here. AF-10 remains open and
AF-11 remains blocked.
