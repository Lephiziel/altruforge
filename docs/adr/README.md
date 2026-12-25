# Architecture decisions

| Record | Status | Decision |
| --- | --- | --- |
| [0001](0001-reference-runtime.md) | Accepted | Go reference CLI with durable local state and protocol adapters |
| [0002](0002-specification-and-license.md) | Accepted | Independent draft specification and Apache-2.0 |
| [0003](0003-execution-and-authentication.md) | Accepted for MVP-01 research; platform release sequencing amended by ADR 0005 | Supported provider login and observed controlled execution boundaries |
| [0004](0004-github-coordination.md) | Accepted for reference backend. Linux fixture handoff recorded. | GitHub-controlled leases with fenced generations and non-forced CAS state updates |
| [0005](0005-linux-amd64-first-release.md) | Accepted by maintainer direction | Linux amd64 first release; other hosts/architectures remain experimental |
| [0006](0006-distributed-development.md) | Accepted for product direction | Local verification, coordinated workers, distributed execution and optional platform |
| [0007](0007-local-candidate-run.md) | Accepted for AF-06 | Explicit local candidate runs with no publication authority |
| [0008](0008-contributor-publication-consent.md) | Accepted for AF-07 | Explicit contributor publication consent bound to immutable results |

[ADR 0005](0005-linux-amd64-first-release.md) changes the platform sequence in ADRs 0001 and 0003. Their runtime and security decisions still apply. The [Linux amd64 review](../release-readiness.md) accepted the recorded environment. Windows, macOS and Linux arm64 still need separate runtime qualification. The [live fixture](../evidence/MVP-13-live-linux.md) shows how the lease backend from ADR 0004 fits into a contribution.

Use [the template](template.md) when replacing a significant decision. State which record is superseded.
