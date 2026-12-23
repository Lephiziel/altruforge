# First public MVP release gate

The first release targets Linux amd64 under [ADR 0005](adr/0005-linux-amd64-first-release.md).
Windows, macOS, and Linux arm64 remain experimental. MVP-15 was accepted with
modified scope; that closes its bounded evidence-pilot task only and does not
silently waive any release requirement.

The table below records each criterion, immutable evidence, environment,
result, and limitation. Review accepted the recorded Linux amd64 evidence for
implementation `55214a4a548595324d4219458ff6b75d4c8751b2` after its four
required checks passed. Independent Go 1.27.3 checks also reproduced RC4's
recorded ZIP checksum exactly. Normal branch protection still applies to every
subsequent PR revision. Checklist acceptance is distinct from approval to create
a tag or publish a release.

- [x] MVP-01 supported Linux amd64 authentication/execution and provider versions
- [x] Required Go/contract CI and actual Linux amd64 release-route checks pass
- [x] Full Linux task-to-Draft-PR scenario
- [x] Full-job cancellation, crash/restart recovery, and idempotent publication
- [x] Concurrent claims and stale lease-generation fencing
- [x] Checks controlled outside agent self-assessment
- [x] Worker credential and unrelated personal-file boundary
- [x] Quota/auth/isolation fail closed; no API billing fallback
- [x] Several bounded, reviewed contributions including recorded failures
- [x] Supported versions, limitations, installation, and recovery documented
- [x] Checksummed, source-referenced binaries with actual packaging tests
- [x] Usable private security reporting process configured

## Required evidence

| State | Criterion | Immutable evidence | Environment/versions | Result and limitations |
| --- | --- | --- | --- | --- |
| [x] | MVP-01 records supported Linux amd64 authentication/execution and provider versions. | [MVP-01](evidence/MVP-01-boundary.md); [MVP-13 live run](evidence/MVP-13-live-linux.md), `c0c0311a8c0ae979ef7b8636d484be71a7cd7dc7`; current doctor output recorded in [MVP-16 candidate](evidence/MVP-16-onboarding-release-candidate.md). | Arch Linux x86_64; Codex CLI `0.171.0`; Docker Engine `29.10.2`; current host doctor also verified GitHub CLI auth and `workspace-only`. | **Accepted for the recorded scope.** The exact historical route is Arch Linux x86_64, not every Linux distribution. Doctor/profile check made no model turn. |
| [x] | Required Go/contract CI and the Linux amd64 release-route checks pass. | All four required checks passed on reviewed implementation `55214a4a548595324d4219458ff6b75d4c8751b2`: [Go application run](https://github.com/Lephiziel/altruforge/actions/runs/51351405534) and [Markdown/contracts run](https://github.com/Lephiziel/altruforge/actions/runs/51351405646). Actual self-host and `init`-generated executor runs are recorded in the [MVP-16 candidate](evidence/MVP-16-onboarding-release-candidate.md) with redacted logs. | Four required hosted checks: Ubuntu, Windows, macOS, Markdown/contracts. Self-host executor: Linux amd64, Docker `29.10.2`, Go image digest below. | Both configured checks now pass under the maintainer-approved exact-host allowlist, and the manifest is enabled for bounded explicit runs. **Accepted for the recorded implementation and executor profile.** No model or contribution run was started. |
| [x] | A full Linux task-to-Draft-PR scenario passes. | [MVP-13 live handoff](evidence/MVP-13-live-linux.md), immutable source `c0c0311a8c0ae979ef7b8636d484be71a7cd7dc7`; [MVP-15 maintainer acceptance](evidence/MVP-15-maintainer-acceptance.md). | Recorded Arch Linux amd64 and the six-slot bounded pilot. | **Accepted for the recorded scope.** Draft PR #8 remains open/unmerged and its original upstream-check field remains `unknown`; no broad quality claim. |
| [x] | Cancellation terminates the full job; crash/restart does not duplicate publication. | MVP-15 Linux Docker stop/recovery artifacts and merged PR #76 at `90d2da5490ddc9a6ac621700ace57db690116f00`; MVP-12 lost-response result is linked from [MVP-15 mapping](evidence/MVP-15-linux-mapping.md). | Linux amd64, Go `1.27.5`, Docker Engine `29.10.2`; controlled lifecycle fixtures; PR #76 required CI passed. | **Accepted for the recorded scope.** Fixtures are not a new live contribution or publication scenario; existing lost-response evidence is reused. |
| [x] | Concurrent claims and stale lease generations cannot both publish as authorized work. | [MVP-08 live GitHub CAS](evidence/MVP-08-github-cas.md); [MVP-09 selection](evidence/MVP-09-selection.md); active lease ruleset `30280841` read back on 2026-12-23. | GitHub API/repository ruleset; non-forced CAS conflict/retry and generation fencing. | **Accepted for the recorded scope.** The lease ruleset blocks deletion and non-fast-forward updates only, with no bypass actors; normal fast-forward CAS updates remain allowed. No new claim race was run. |
| [x] | Required checks are controlled outside agent self-assessment. | MVP-11 verification implementation; PR #79 required checks at merged revision `c159c0e974f94422df7d96b034e8be3d7cf73125`; main ruleset `27914383`. | GitHub Actions; active main ruleset requires Ubuntu, Windows, macOS application checks and Markdown/draft contracts. | **Accepted for the recorded scope.** Both self-host command checks passed under the approved network policy recorded in row 2. |
| [x] | Worker code cannot read contributor credentials or unrelated personal files. | [MVP-01 boundary](evidence/MVP-01-boundary.md); MVP-07 executor integration and MVP-15 real-Docker lifecycle artifacts. | Codex `0.171.0` `workspace-only` profile on recorded Linux; Docker worker tests on Linux amd64. | **Evidence-backed within recorded routes.** Does not generalize to unqualified OS/provider versions; no host credential or Docker socket is mounted into a worker. |
| [x] | Quota, auth, and unavailable isolation fail clearly; no silent API billing fallback exists. | MVP-01/06/13 records and [MVP-15 Linux mapping](evidence/MVP-15-linux-mapping.md); current Docker network denial in the [candidate record](evidence/MVP-16-onboarding-release-candidate.md). | Controlled auth/quota fixtures and Linux executor; Codex is the only supported provider route. | **Accepted for the recorded scope.** Quota exhaustion is controlled fixture evidence, not an induced real quota response. The historical executor denial failed closed. No API billing fallback was configured or used. |
| [x] | Several bounded contributions received maintainer review, including failures. | Accepted MVP-15 six-slot series and disposition; reviewed/merged MVP-10, MVP-12, MVP-14 records in [the Linux mapping](evidence/MVP-15-linux-mapping.md). | Six recorded slots: total `628.039895896 / 1,800` seconds; reviewed records include failures and later maintainer fixes. | **Accepted for this criterion's recorded scope.** No strict paired comparison, statistical superiority, phase-separated timings, or regression window is claimed. Issue #77 is independent and is not required here. |
| [x] | Supported versions, limitations, installation, and recovery are documented. | [MVP-16 candidate/walkthrough](evidence/MVP-16-onboarding-release-candidate.md), [platform matrix](platforms.md), [release procedures](releases.md), README. | Linux amd64 first route; Codex `0.171.0`; recorded Arch live route; Go `1.27.3` build instructions. | **Accepted for the recorded scope.** Source build is currently the usable route; no public package/download exists. Experimental platforms remain explicitly unqualified. |
| [x] | Release binaries have checksums, source references, and actual packaging tests. | RC3 historical evidence and RC4 candidate source `49b9517f42193313ac794aea6ed79d4aa9803e93`; SHA-256 and package smoke in [MVP-16 candidate](evidence/MVP-16-onboarding-release-candidate.md); MVP-14 workflow runs `50353610330` / `50355987433`. | Go `1.27.3`; Linux amd64 native package smoke; latest candidate `0.1.0-mvp16-rc.4`. | **Accepted for the recorded scope.** RC4 is unsigned/not notarized and temporary; SHA-256 is integrity evidence, not a signature. |
| [x] | A usable private security reporting process is configured. | GitHub private vulnerability reporting endpoint read back as `{"enabled":true}` on 2026-12-23; updated [SECURITY.md](../SECURITY.md). | GitHub repository setting; authenticated admin API. | **Enabled and read back.** No report was created and no sensitive data was sent. The supported path is the repository Security tab's **Report a vulnerability** flow. |

## Linux route evidence and reviewer acceptance

The self-host manifest declares `proxy.golang.org`, `sum.golang.org`, and the
maintainer-approved exact host `storage.googleapis.com`. A real worker resolved
`docker.io/library/golang:1.27` to
`golang@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb`
for `linux/amd64`, with 2 CPUs, 4096 MiB, and the declared allowlist network.
The historical failed attempt above preceded approval of the exact host and is
retained as failure evidence. On 2026-12-23 the maintainer explicitly approved
`storage.googleapis.com`; the exact host was added without a wildcard or any
other Google host. Both real checks subsequently passed, as did both checks
using an `init`-generated project profile. See the resolved executor evidence
and RC4 record below. The manifest is enabled for bounded, explicitly requested
runs only; no model or contribution run was started. The four required checks
passed on reviewed implementation `55214a4a548595324d4219458ff6b75d4c8751b2`;
the combined execution/CI criterion is accepted for that recorded scope.

The reviewed coordinator caller is present in the completion PR but cannot
execute from the unmerged branch: GitHub loads `issue_comment` and
`pull_request_target` workflows from the default branch. The caller uses the
already-reviewed immutable coordinator SHA and existing coordinator/lease
evidence; do not create a fixture issue until the caller is merged and a
bounded, model-free live fixture is specifically necessary.

## Release contents and publication procedure

The first proposed release is `v0.1.0-mvp16` for **Linux amd64**, after the
four required PR checks pass on the final HEAD and reviewers accept this
evidence. The
separately rebuilt RC4 is evidence, not the final tag or published package.
The manual package workflow creates:

- `altruforge_v0.1.0-mvp16_linux_amd64.zip` containing the executable and
  `INSTALL.txt`;
- matching `.zip.sha256` and `.zip.provenance.json` sidecars with source
  revision and target;
- unsigned provenance; no signature or notarization is claimed.

After reviewer acceptance, a maintainer must create the reviewed `v0.1.0-mvp16`
tag, inspect the Linux amd64 native packaging/smoke jobs and all generated
sidecars, confirm the release-readiness gate, then manually dispatch the
publication workflow. Do not publish experimental Windows/macOS/Linux arm64
artifacts as supported runtimes. No tag or release was created and no publish
workflow was run for this PR.

### Proposed release notes

#### Altruforge v0.1.0-mvp16 — Linux amd64 first release

- Adds a Go CLI for project-owned contribution policy, bounded local runs,
  independent verification, and Draft-PR handoff.
- Adds disabled-by-default project onboarding with a pinned GitHub coordinator
  caller, strict local validation, and explicit maintainer-controlled activation.
- Provides a Linux amd64 source/build route with checksums and source provenance
  for the package after the release gate passes.
- Requires Git, Docker Engine, GitHub CLI, and Codex CLI `0.171.0`; authenticate
  through the supported `gh auth login` and `codex login` flows.
- Windows amd64, macOS amd64/arm64, and Linux arm64 are experimental, not
  qualified full contribution routes. The Linux runtime evidence is bounded to
  its recorded Arch Linux x86_64 versions; no all-distributions claim is made.
- Packages are unsigned and not notarized. SHA-256 is an integrity check, not a
  signature. The release is unavailable until a maintainer completes the
  separate publication procedure above.

## Historical state

Evidence records retain their historical snapshots, including PR #79's earlier
open/blocked status and the 2026-12-22 API 404 probe. The current task and
security status are updated separately; the historical 404 is not evidence that
private reporting is unavailable.
