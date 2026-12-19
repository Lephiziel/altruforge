# ADR 0005 Linux amd64 for the first public release

Status: accepted by maintainer direction.
Date: 2026-12-19.

## Context

The maintainer has no available Windows or macOS host for authenticated full
contribution runs. Linux amd64 has recorded Codex/executor boundary evidence
and a real CLI task-to-Draft-PR handoff. Cross-platform application and package
CI exists, but does not replace authenticated end-to-end execution evidence.
Requiring unavailable hosts blocks evaluation on the available route.

## Decision

Target the documented Linux amd64 route for the first public MVP. Keep Windows,
macOS, and Linux arm64 experimental until their own runtime qualification is
recorded. This changes release sequencing; it does not mark untested platforms
as passing or claim that all Linux distributions are verified.

MVP-15 and the first release gate require the Linux route, contribution-quality
evaluation, maintainer review, and the existing safety/recovery requirements.
They do not require live runs on unavailable Windows/macOS hosts. Reuse already
accepted Linux evidence within its recorded versions and limits.

Preserve the application/package CI matrix and built artifacts. Package/native
smoke results remain evidence for those tested surfaces only. Public support
statements and any experimental downloads must identify their qualification
status explicitly. No public release is authorized by this decision alone.

This supersedes only the simultaneous three-OS first-release requirement in
ADR 0001 and ADR 0003. Their language/runtime choices, authentication rules,
credential boundaries, and historical research observations remain unchanged.
Do not weaken isolation, introduce API billing, bypass required checks, or
fabricate evidence to complete a task.

## Alternatives

- Wait for Windows/macOS hosts: preserves simultaneous qualification but blocks
  the available Linux evaluation indefinitely.
- Treat CI packages or cross-builds as full runtime evidence: rejected because
  they do not exercise supported account login and the contribution lifecycle.
- Release the available Linux route first: selected, with experimental targets
  and remaining Linux gates stated explicitly.

## Consequences

MVP-15 can proceed on Linux without procuring hosts or repairing the Windows VM.
It remains incomplete until its task evaluation and other outstanding criteria
are met. Existing evidence records and closed-task waivers remain historical;
their then-current three-OS gate wording is interpreted under this sequencing
decision rather than reinstating unavailable-host blockers.

## Evidence and reconsideration

See the MVP-13 live Linux handoff, MVP-14 packaging evidence, and platform matrix.
The live handoff was observed on Arch Linux x86_64; Ubuntu application CI does
not establish the same complete route there. Record exact supported versions
and configurations before release.

Promote each experimental host/architecture only after actual account setup,
isolation, Unicode/spaced paths, full-job cancellation/recovery, and a complete
task-to-Draft-PR scenario have been recorded and reviewed for that route. Host
availability can trigger that work later without blocking the first release.
