# AF-10 self-use rehearsal evidence

## Scope and decision

This is self-use evidence for AF-10 only. It is not evidence for the independent
adoption pilot in [issue #82](https://github.com/Lephiziel/altruforge/issues/82).

**Decision: HOLD.** The offline source demo and controlled fixtures passed, but
the clean-install, approved-provider, maintainer-selected live task, owner
publication, immutable-result reconciliation, and live Linux executor criteria
remain unverified. No task was activated and no model was invoked. The local
source-demo path made no GitHub writes. The documentation PR for this evidence
record is separate from the owner workflow under evaluation.

## Environment and revisions

- Date: 2026-12-26.
- Host: Linux x86_64 (amd64); `uname -sm`: `Linux x86_64`.
- Branch: `implementation/af-10-rehearsal`.
- Starting runtime source: `8336d8b22c47000e7df1f2be16ba56b18fa5ebfa`
  (`origin/main` after fetch).
- Reported tested runtime source:
  `8336d8b22c47000e7df1f2be16ba56b18fa5ebfa`, the same as the starting commit.
  This PR changes documentation only. No separate pre-test HEAD or binary
  build-info capture is attached to this record; this is the author's source
  attribution, not an independently reproduced execution.
- Go: `go1.27.5-X:nodwarf5 linux/amd64`.
- Git: `2.98.0`.
- Docker CLI: `29.10.2` (author-reported). A daemon platform of
  `linux/x86_64` was also reported, but no separate daemon or image-cache probe
  command/output is attached. Docker readiness and fixture-image availability
  remain unverified in this record.
- GitHub CLI: `2.108.0`.
- Python: `3.14.10`.
- Installed Codex CLI: `0.180.0`, unsupported for this rehearsal. The
  documented approved version is `0.171.0`. No Codex command that starts a
  model turn was run.
- Built demo binary SHA-256:
  `8b7c2ce9918cd1f90eccce7a09658223ec0746a5f4ba944aa3ffb3eac293d9bb`.

The host was not a clean Linux installation. This was an existing development
environment, so setup time from a clean install is **unknown**. AF-08 PR #111
and AF-09 PR #102 are merged. AF-09's PR title refers to qualifying `0.178.0`;
this rehearsal does not treat that as authorization to use it or any later
version and preserves the explicit `0.171.0` constraint.

## Commands and observed outcomes

| Command or scenario | Outcome |
| --- | --- |
| `git fetch origin main` | Passed; refreshed `origin/main` to `8336d8b`. |
| `python3 scripts/plan.py check` | Passed; validated 28 task cards and their dependency graph. |
| `python3 scripts/plan.py ready` and `python3 scripts/plan.py brief AF-10` | Passed from the isolated worktree. AF-10 is unassigned; no AF-10 PR was listed as open. |
| `gh issue view 111 --repo Lephiziel/altruforge --json number,title,state,assignees,url` | Passed; PR #111 is merged. |
| `gh issue view 102 --repo Lephiziel/altruforge --json number,title,state,assignees,url` | Passed; PR #102 is merged. Its version scope is not used to override the 0.171.0 constraint. |
| `gh pr list --repo Lephiziel/altruforge --state open --json number,title,headRefName,author,url` | Passed; no AF-10 PR was open. |
| `go build -o /tmp/opencode/altruforge-af10-bin ./cmd/altruforge` | Passed on Linux amd64. |
| `bash scripts/try-local.sh /tmp/opencode/altruforge-af10-bin` | Passed. Generated a disabled example project under a Unicode/spaced temporary path; validation accepted disabled state and rejected `auto_merge: true`. Script trap removed its temporary project. This demo makes no GitHub API calls. |
| `go test ./internal/cli ./internal/publish ./internal/verify ./internal/executor -count=1` | Passed all four packages. |
| `go test ./internal/cli -run '^TestProcess' -count=1 -v` | Passed process fixtures for local CLI contract, pause/resume, crash recovery, child termination, and cancellation while waiting for publication. |
| `go test ./internal/publish -run 'TestOwnerPublishLostResponseReconcilesWithoutCreatingDuplicate\|TestOwnerPublishCrashRecoveryAfterAmbiguousDraftCreation' -count=1 -v` | Passed controlled owner-route fixtures for lost response and crash recovery. These use fakes; they are not a live publication. |
| `go test ./internal/verify -run '^TestChecksFailurePreventsReview$' -count=1 -v` | Passed controlled failed-check fixture: failure prevents review. This is a genuine simulated check failure, not a live project check. |
| `go test ./internal/executor -run '^TestDockerIntegrationRunAndCancellation$' -count=1 -v` | Skipped because `ALTRUFORGE_DOCKER_INTEGRATION=1` was not set. This invocation exits before Docker or fixture-image checks. Docker readiness and fixture-image availability are unknown from the recorded command. No image was pulled and no live executor integration is claimed. |
| `python3 -m unittest discover -s scripts -p 'test_*.py' -v` | Passed all 16 script tests. |
| `check-jsonschema --version` and documented schema checks | Not run: `check-jsonschema` is not installed. |
| `npx --no-install markdownlint-cli2 docs/evidence/AF-10-self-use.md` | Not run: `markdownlint-cli2` is not installed; `npx` refused the missing package without an install prompt. No package was installed. |

No code-test or source-demo failures were observed. Tooling availability
prevented the documented local schema and Markdown lint checks. The unsupported
installed Codex version and unverified live executor integration are blockers,
not test failures. The live `doctor`, contribution run, owner publication,
upstream CI, and publication-intent reconciliation were not run; upstream status
is **unknown**.

## Human-work measurements

No stopwatch or task timeline was captured, and no live issue was prepared or
reviewed. Do not infer elapsed time from command duration.

| Measure | Observed |
| --- | --- |
| Clean-install setup | Unknown; environment was not a clean install. |
| Issue preparation | Not performed; no maintainer-selected task approval. |
| Active human review | Not performed. |
| Human correction/rework | Not performed. |

## Safety, cleanup, and limitations

- No model turn, provider budget, task lease, issue eligibility change, tag,
  release dispatch, or owner-task publication was used. This evidence record is
  delivered in the separately authorized documentation PR for #94.
- The local demo used a fictional repository and its temporary directory was
  removed by the script. The generated binary was written outside the
  repository to `/tmp/opencode/altruforge-af10-bin`.
- Controlled publisher tests do not establish an upstream PR, upstream CI
  status, or owner authorization. They verify fixture behavior only.
- The live owner workflow requires a separate maintainer decision naming the
  task and budget. Keep it pending until then.
- This record is separate from the external adoption evidence for #82.

## Handoff

Offline local validation is reproducible from the commands above. A maintainer
must separately approve the clean-install/provider setup and the exact live
owner task, scope, and budget before those criteria can be attempted. Phase 1
qualification is **not established** by this record.

## Review status

- Reviewer: ChatGPT, independent documentation review, 2026-12-28.
- Original evidence inspected at `2befa38a4c17ad2579ead32ce33a9efb44369aa3`;
  table-formatting correction: `920fd5d40d16d6f9e159bef97ba2e5b1ecc19f0f`.
- The review checked the source/demo and test definitions, the documentation-only
  diff, and consistency of the reported outcomes. The original host commands
  were not independently rerun by this reviewer.
- Disposition: suitable for recording the partial offline handoff once required
  PR checks pass. AF-10 and Phase 1 qualification remain **HOLD**. This review
  does not establish a live owner publication or live executor result.
