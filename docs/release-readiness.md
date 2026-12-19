# First public MVP release gate

A release is a maintainer decision supported by evidence. The first release targets the documented Linux amd64 route under [ADR 0005](adr/0005-linux-amd64-first-release.md). The requirements below remain unchecked until their evidence is accepted. Windows, macOS, and Linux arm64 are experimental; their unavailable live hosts do not block the first Linux release or imply that they have passed runtime qualification.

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
