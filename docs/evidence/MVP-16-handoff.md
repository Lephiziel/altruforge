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
| Required GitHub PR checks | GitHub Actions | On prior HEAD `0b6a82a`, all four required checks passed. The PR-review fixes are being pushed in this follow-up and require a fresh run on the new HEAD. The active main ruleset requires the Ubuntu, Windows, macOS application checks and Markdown/draft contracts. |

The prior PR #79 run `51089045655` also showed the optional Windows executor
integration failing during the final executor exercise; its log confirms a
30-second Docker version timeout, tracked by [Issue #42](https://github.com/Lephiziel/altruforge/issues/42).
This is not a required check or a Linux MVP-16 blocker. The optional macOS
executor integration was pending on that run.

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
