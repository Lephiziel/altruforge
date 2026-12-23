# First public MVP release gate

A release is a maintainer decision supported by evidence. The first release targets the documented Linux amd64 route under [ADR 0005](adr/0005-linux-amd64-first-release.md). The requirements below remain unchecked until their evidence is accepted. Windows, macOS, and Linux arm64 are experimental; their unavailable live hosts do not block the first Linux release or imply that they have passed runtime qualification.

MVP-15 was accepted with modified scope; that acceptance does not complete
release gates. ADR 0005 supersedes only simultaneous Windows/macOS full-run
requirements. It does not waive Linux isolation, recovery, contribution review,
checks, reporting, or packaging evidence.

## Required evidence

- [ ] MVP-01 records the supported Linux amd64 authentication/execution route and provider version matrix.
- [ ] Required repository Go/contract CI checks and Linux amd64 release-route integration checks pass.
- [ ] A full task-to-Draft-PR scenario passes on the documented Linux amd64 route, with accepted evidence reusable from MVP-13.
- [ ] Cancellation terminates the full job; crash/restart does not duplicate publication.
- [ ] Concurrent claims and stale lease generations cannot both publish as authorized work.
- [ ] Required checks are controlled outside agent self-assessment.
- [ ] Worker code cannot read contributor credentials or unrelated personal files.
- [ ] Quota, auth, and unavailable-isolation failures stop clearly; no silent API billing fallback exists.
- [ ] Several bounded contributions have received maintainer review, including records of failed attempts.
- [ ] Supported versions, known limitations, install instructions, and recovery steps are documented.
- [ ] Release binaries have checksums, source revision references, and actual packaging tests.
- [ ] A usable private security/contact process is configured before soliciting sensitive reports.

## Evidence mapping for this candidate

| Criterion | Immutable evidence | Environment/versions | Result | Limitations |
| --- | --- | --- | --- | --- |
| Linux amd64 authentication/execution and provider matrix | [MVP-01](evidence/MVP-01-boundary.md); [MVP-13 live run](evidence/MVP-13-live-linux.md) at `c0c0311a8c0ae979ef7b8636d484be71a7cd7dc7` | Linux `7.3.9-arch1-1`, Go `1.27.5`, Git `2.56.1`, GitHub CLI `2.108.0`, Codex CLI `0.171.0`, Docker `29.10.2` | Partial; unchecked | Exact live route is Arch Linux x86_64; not a claim for Ubuntu or every distribution. |
| Required Go/contract CI and Linux route integration | [MVP-14](evidence/MVP-14-packaging.md), run `50353610213`; this PR's checks | Hosted Ubuntu/macOS/Windows; Go `1.27.3` | Existing evidence partial; this PR pending | Hosted CI does not establish integration on the self-hosted project configuration. |
| Full Linux task-to-Draft-PR | [MVP-13 live run](evidence/MVP-13-live-linux.md); [MVP-15 acceptance](evidence/MVP-15-maintainer-acceptance.md) | Recorded Arch Linux amd64; six-slot Linux pilot | Observed/accepted modified scope; unchecked | Pilot PR #8 remains open/unmerged and `upstream_checks` is unknown. |
| Cancellation, crash recovery, idempotent publication | MVP-15 acceptance references lifecycle evidence and PR #76 merge `90d2da5490ddc9a6ac621700ace57db690116f00`; [MVP-12](tasks/MVP-12.md) | Linux process fixtures/controlled scenarios; PR #76 four required checks passed | Evidence exists; unchecked | Fixtures are not a new live run; check scope must be accepted. |
| Lease concurrency and stale generations | [MVP-08](evidence/MVP-08-github-cas.md), [MVP-09](evidence/MVP-09-selection.md) | Coordinator fixtures, live CAS proof, read-only issue/PR discovery | Partial; unchecked | No self-host caller activation or protected lease branch evidence. |
| Checks independent from agent assessment | [MVP-11](tasks/MVP-11.md), MVP-13 record | Linux implementation/verification route | Partial; unchecked | Self-host checks in its declared Docker executor require explicit confirmation. |
| Credential and personal-file boundary | MVP-01 and MVP-13 records | Environments/versions listed in those records | Partial; unchecked | Do not generalize bounded Codex evidence beyond recorded configurations. |
| Quota/auth/isolation failures fail closed; no API billing fallback | MVP-01, MVP-13, [MVP-15 Linux map](evidence/MVP-15-linux-mapping.md) | Recorded controlled Linux/Windows scenarios | Partial; unchecked | MVP-16 authorizes no model calls or provider spend. |
| Several bounded contributions and failures reviewed | [MVP-15 six-slot pilot](evidence/MVP-15-linux-pilot-plan.md) and acceptance | Six slots, total `628.039895896 / 1,800` seconds | Modified-scope accepted; unchecked | No strict paired comparison, separate phase timings, or regression window. Issue #77 is independent. |
| Versions, limitations, installation, recovery | MVP-14, MVP-13, and [MVP-16 record](evidence/MVP-16-onboarding-release-candidate.md) | Temporary packages and exact Arch Linux live versions | Partial; unchecked | No public artifact/download; host support remains bounded. |
| Checksums, source revision, package test | [MVP-14](evidence/MVP-14-packaging.md), runs `50353610330` / `50355987433` | Go `1.27.3`; native Linux amd64 package smoke on hosted Ubuntu | Package evidence passed; unchecked release gate | Temporary artifacts only; checksums are not signatures. No signed provenance. |
| Private security/contact route | MVP-16 record: authenticated GitHub endpoint probe | Repository API returned 404 for private vulnerability reporting endpoint (2026-12-22) | Blocked | Private reporting and a maintainer-confirmed private channel remain unverified. No sensitive details in public issues. |

This table does not mark checklist items complete. Do not remove a release
requirement to make publication pass. Resolve any incompatible criterion with an
explicit maintainer-reviewed amendment.

## Release contents

Publish only actual build artifacts. Do not register a package, publish an installer, or advertise a download that has not been built and tested. Documentation must state the verified host and build-target matrix.

MVP-14 owns packaging and release automation. Existing Windows/macOS application and packaging CI remains in place. Experimental artifacts must be identified as such; they do not certify supported runtime routes. Experimental-host integration gaps such as Issue #42 remain tracked separately from Linux release acceptance.

The [CLI package workflow](../.github/workflows/release.yml) builds and smoke-tests
native packages on Ubuntu, macOS, and Windows. It records a SHA-256 checksum and
unsigned provenance beside each archive. Publication is a separate manual
dispatch on a `v*` tag; the workflow refuses publication while any item in this
checklist is unchecked. Passing package CI does not satisfy the runtime evidence
items above or authorize a maintainer to mark them complete.

## Evidence format

Use [the evidence index](evidence/README.md). Each record includes revision, OS/architecture, dependency versions, command or scenario, observed result, artifacts, limitations, and reviewer. Redact all credentials and account/session secrets.
