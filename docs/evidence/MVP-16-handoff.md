# MVP-16 handoff

## Task and revision

- Task: MVP-16, [Issue #18](https://github.com/Lephiziel/altruforge/issues/18).
- Base: `81960bd1c403f2d1df2805f0cf14b347df0fdabe` (`origin/main`).
- Tested onboarding implementation: `3ab92c6aa539424f5b3155783e3603c513844615`.
- Branch: `implementation/mvp-16-onboarding`.
- Scoped PR: [#79](https://github.com/Lephiziel/altruforge/pull/79), open for maintainer review.
- Exact PR head at initial opening: `8d55e87a60049438ea9b090ca2a443c22fe6f0ba`. This follow-up updates the handoff/task evidence; the final PR head is the branch tip shown by the PR after this commit.

## Resulting behavior

`altruforge init` can create a disabled manifest and instructions using explicit
target identity or configured local origin metadata; `--coordinator` adds the
caller workflow pinned twice to one reviewed immutable revision. It rejects
existing files, write failures, and symlinked destination directories without
claiming a completed setup. Local generation and validation need no Docker,
account, or model.

The Altruforge self-host manifest is more restrictive, remains
`enabled: false`, and has no eligible issues because no open issue currently
has the `agent-ready` label. No issue label or upstream setting was changed.

## Changes

- Added init flags and strict local metadata resolution, disabled manifest
  interpolation, exclusive multi-file writes, cleanup on failure, and symlink
  rejection.
- Added behavior tests for valid generation/validation, disabled default,
  collision preservation, invalid input, write failure, local Git metadata,
  Unicode/spaced paths, same immutable pins, safe workflow events/permissions,
  no untrusted checkout, and no external commands during explicit local init.
  PR review regressions cover credential redaction, GitHub-host-only origin
  discovery, pre-write Git branch validation, and exit code 2 for invalid
  repository/branch configuration.
- Updated the CLI contract, caller example, onboarding/release/platform docs,
  self-hosting candidate policy, evidence index, and stale current-state
  guidance. Added a Linux amd64 release-candidate record.
- Maintained the existing application/package CI matrix and separate manual
  publication workflow.

## Acceptance matrix

| Acceptance | State | Evidence/limitation |
| --- | --- | --- |
| Disabled onboarding generator plus pinned coordinator workflow | **met** | Unit/process tests and Unicode/spaced-path source build/validate walkthrough. |
| Eligible labels, checks, limits, and protected paths explained | **met** | `.altruforge/README.md`; issue inventory found no eligible issue and no label was added. |
| AI/local reports separated from trusted verification | **met** | README, release gate, evidence records; required checks/upstream CI and maintainer review remain authoritative. |
| Enable Altruforge self-hosting after all prerequisites work | **blocked** | Manifest stays disabled; current host `doctor` fails because Codex `0.178.0` differs from exact required `0.171.0`; no new live run or self-host integration was authorized. |
| Current install/usage documentation and evidence links | **partial** | Linux amd64 local release-candidate install smoke passed; no public release URL, full host route, or completed release gate. |
| Release readiness and private reporting/contact confirmed | **blocked** | Checklist remains unchecked. Authenticated private-vulnerability API probe returned 404; no maintainer-confirmed private channel. |

## Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `GOTOOLCHAIN=go1.27.3 go test ./... -count=1` | Arch Linux x86_64 | Passed all Go packages. |
| `GOTOOLCHAIN=go1.27.3 go vet ./...`; `GOTOOLCHAIN=go1.27.3 go mod tidy -diff` | Same | Passed; no module metadata diff. |
| `gofmt -l cmd internal`; `git diff --check` | Same | Passed. |
| Python `unittest discover -s scripts -p 'test_*.py' -v` | Python `3.14.10` | Passed 11 tests. |
| `check-jsonschema` metaschemas and project fixtures | `check-jsonschema 0.40.0` | Passed. |
| `npx --yes markdownlint-cli2 "**/*.md"` | Node/npm on Linux | Passed, 85 Markdown files. |
| Local release candidate package/install smoke and SHA-256 verify | Linux amd64, Go `1.27.3` | Passed; see [candidate record](MVP-16-onboarding-release-candidate.md). Unsigned/not notarized; not a public release. |
| Candidate `doctor --json` | Same host; GitHub CLI/auth and Docker available; Codex `0.178.0` | Exit 4 / `ready:false` because Codex exact `0.171.0` is required. No model invocation. |
| Required GitHub PR checks | GitHub Actions | All four required checks passed on PR HEAD `b93cd6bb797f8639c31cacee42767875e2d8a29e`: Ubuntu, Windows, and macOS application checks plus Markdown/draft contracts. The active main ruleset requires these four checks. |

On the same PR run, the optional Linux executor integration and package matrix
passed. The optional Windows executor integration failed during the final
executor exercise with a 30-second Docker version timeout, tracked by
[Issue #42](https://github.com/Lephiziel/altruforge/issues/42); optional macOS
executor integration had not completed when checked. Neither is one of the
four required PR checks or a Linux MVP-16 blocker.

## Existing evidence reused

- MVP-01 supported auth/execution boundary evidence, within exact host/provider
  limits.
- MVP-08 GitHub CAS/lease evidence and MVP-09 task-selection evidence.
- MVP-12 lost-publication-response/idempotency evidence.
- MVP-13 accepted Linux task-to-Draft-PR record at
  `c0c0311a8c0ae979ef7b8636d484be71a7cd7dc7`.
- MVP-14 packaging evidence and hosted workflow runs
  `50353610330` / `50355987433`.
- MVP-15 modified-scope maintainer acceptance and lifecycle fixes PR #76 merge
  `90d2da5490ddc9a6ac621700ace57db690116f00`.

The six-slot pilot remains at `628.039895896 / 1,800` seconds; no budget or
fixture was reused. No new model run, provider spend, or publication occurred.
Issue #77 remains a separate future comparison and is not an MVP-16 dependency.

## Boundaries and exact future activation change

The only intended manifest activation diff is:

```diff
-enabled: false
+enabled: true
```

Do not make that change in this PR. It would only permit explicitly requested
bounded runs after a separate review; it does not start a model, create a PR,
or enable unattended work. Windows/macOS/Linux arm64 remain experimental.
Windows WSL executor issue #42 remains separate and is not a Linux MVP-16
blocker. Linux release-route integration and all unchecked release criteria
remain independent gates.

## Maintainer decisions/settings remaining

1. Review and accept/reject the scoped PR; keep it open until required checks
   pass. Confirm all four required checks on its final revision.
2. Confirm a private vulnerability reporting channel: enable GitHub private
   vulnerability reporting, or explicitly confirm an alternative private
   channel. Do not request sensitive details publicly.
3. Before any self-hosting activation, confirm current task eligibility and
   checks, obtain exact Codex `0.171.0` runtime/doctor qualification, verify the
   real executor/check path, and review the pinned coordinator caller.
4. Configure/protect `altruforge/leases` against force-push/deletion and confirm
   the GitHub Actions token/repository settings. These settings were inspected
   only where available and were not changed; no lease-state branch protection
   was confirmed.
5. Decide separately whether to proceed with the still-incomplete Linux release
   gate. Do not publish a tag or package until every applicable gate has
   evidence and the release process is explicitly approved.

## Completion-PR follow-up (2026-12-23)

Work starts from fresh `origin/main` at `c159c0e974f94422df7d96b034e8be3d7cf73125`
on `implementation/mvp-16-completion`. The previous untracked local file
`altruforge` was preserved and not modified.

The completion PR adds the tested `.github/workflows/altruforge-coordinator.yml`
caller with two identical reviewed pins to `81960bd1c403f2d1df2805f0cf14b347df0fdabe`.
It listens only to `issue_comment.created` and `pull_request_target.closed`,
uses non-cancelling per-issue/PR concurrency, declares minimal top-level and
job permissions, and does not check out or execute PR head or issue commands.
The base reusable workflow pins Actions and checks out target policy at the
event base and coordinator source separately. New caller execution is deferred:
GitHub loads these event workflows from default-branch content, so an unmerged
caller cannot be live-triggered from this PR branch.

The fresh source build → user-owned `$HOME/.local/bin` install → clean
Unicode/spaced project → `init` → `validate` → `auth status` → `doctor` →
caller-review walkthrough passed on Linux amd64. Codex `0.171.0` was installed
isolated under `$HOME/.local/share/altruforge/codex-0.171.0`; global
`0.178.0` was untouched. `doctor --json` returned `ready:true`, verified
authenticated GitHub/Codex sessions and the active `workspace-only` profile,
and launched no model turn.

The real project-profile Docker check resolved the image and exact digest,
platform, network policy, and 2 CPU/4096 MiB limits. Both declared Go checks
failed closed on the egress proxy's denial of the Go proxy's redirect to
`storage.googleapis.com`; cleanup was verified. The allowlist was not widened.
This specific network decision is the only blocker to check readiness and
activation; `.altruforge/project.yaml` remains `enabled: false`.

GitHub setting readbacks and diffs:

| Setting | Before → after / observed | Result |
| --- | --- | --- |
| Private vulnerability reporting | `enabled:false` → `enabled:true` via `PUT /repos/Lephiziel/altruforge/private-vulnerability-reporting` | Read back `{"enabled":true}`. `SECURITY.md` points to the repository Security-tab reporting flow; no report was submitted. |
| Lease protection | No existing lease branch/rule → ruleset `30280841` for exact ref `refs/heads/altruforge/leases`, rules `deletion` and `non_fast_forward`, no bypass actors | Read back unchanged; normal non-forced CAS updates are allowed. |
| Main protection | Active ruleset `27914383` | Read back unchanged with all four required checks. |
| GitHub Actions | `enabled:true`, `allowed_actions:all`, `sha_pinning_required:false` | Read-only observation; no change. Caller continues to use reviewed immutable pins. |

The read-only open queue contains #18, #19, #42, #77; none has `agent-ready`.
No labels were changed. PR #79 is merged (`ddd87640c1c4a70421eb255156c897907eaad69e`
to `c159c0e974f94422df7d96b034e8be3d7cf73125`); four required checks passed.
Its optional Windows executor failure remains tracked by #42 separately.

Evidence-backed release rows are proposed closed in `release-readiness.md`;
the row combining required CI and real Linux route checks remains open because
the actual configured checks failed on the exact network restriction. RC3's
independently rebuilt binary/package evidence is unchanged by documentation and
caller files. The proposed release target is Linux amd64 `v0.1.0-mvp16`; no tag,
release, or publish workflow was created/run.

### Completion acceptance matrix

| Acceptance | State | Evidence/limitation |
| --- | --- | --- |
| Disabled onboarding generator and real pinned caller | **met** | Clean Unicode/spaced-path source/install walkthrough; caller uses two identical immutable pins. |
| Maintainer choices for labels, checks, limits, and protected paths | **met** | `.altruforge/README.md`; live queue empty, no labels added. |
| AI/local provenance distinct from trusted verification | **met** | Caller, independent checks, upstream CI, and reviewer roles are documented separately. |
| Enable self-hosting after runtime/tasks/checks/integration/settings verified | **blocked** | Real `go test`/`go vet` worker denied a required storage redirect. Exact allowlist choice requires maintainer approval; manifest stays disabled. |
| Current install/usage, limitations, and evidence links | **met for tested Linux source route** | User-owned PATH and clean-project workflow passed; no download or public release is claimed. |
| Private reporting and release readiness | **private reporting met; release gate pending** | PVR enabled/read back. One Linux route-check criterion remains open; no publication is authorized. |

The completion PR description must be updated with its final branch HEAD and
actual CI results after checks finish; do not make a follow-up evidence commit
for each check completion.

## Follow-up: approved allowlist, executor pass, and RC4 (2026-12-23)

The maintainer explicitly approved the exact additional destination
`storage.googleapis.com`, because public Go module archive requests redirect
there. The self-host manifest, `init`'s disabled template, and example manifest
now contain that hostname while retaining `mode: allowlist`, the other two
hosts, 2 CPUs, and 4096 MiB. The executor continues to restrict it to the exact
hostname on standard HTTP/HTTPS ports; this is not a wildcard for other Google
hosts.

`TestMVP16ConfiguredProjectChecks` performed real Docker runs against the
self-host manifest and an `init`-generated profile. On Linux/amd64, Docker
client/server `29.10.2`, and Go worker image digest
`sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb`,
`go test ./...` and `go vet ./...` passed in both profiles. Each check used a
fresh worker with no host dependency cache mounted. The network policy SHA-256
was `e03a5a3d17b5fe61c6177840297678ebd0b08cb8bb029c099366c4dcacc16279`.
The runner recorded redacted output, exit codes, image/platform, policy digest,
and cleanup verification in the linked evidence logs. A test failure found
during the first full run was isolated to a local HTTP fixture inheriting the
forced executor proxy; its test now exempts loopback only, and the complete
suite passed on the host afterward.

Only after these checks passed, `.altruforge/project.yaml` changed to
`enabled: true`. This authorizes neither a model turn nor unattended work; the
queue remains empty and no issue was labeled. No model run, provider spend,
publication, tag, or release was performed.

RC4 was built from candidate source
`49b9517f42193313ac794aea6ed79d4aa9803e93` on Linux amd64 with Go `1.27.3`.
The native extracted-package smoke and checksum verification passed. Its
artifact and digest are recorded in the candidate evidence. RC3 remains
historical. The release-readiness row is still unchecked until all four
required GitHub checks pass on final PR #80 HEAD; the PR description must then
be updated without another evidence commit.
