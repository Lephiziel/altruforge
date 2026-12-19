# Architecture decisions

| Record | Status | Decision |
| --- | --- | --- |
| [0001](0001-reference-runtime.md) | Accepted | Go reference CLI with durable local state and protocol adapters |
| [0002](0002-specification-and-license.md) | Accepted | Independent draft specification and Apache-2.0 |
| [0003](0003-execution-and-authentication.md) | Accepted for MVP-01 research; platform release sequencing amended by ADR 0005 | Supported provider login and observed controlled execution boundaries |
| [0004](0004-github-coordination.md) | Accepted for reference backend; end-to-end integration unverified | GitHub-controlled leases with fenced generations and non-forced CAS state updates |
| [0005](0005-linux-amd64-first-release.md) | Accepted by maintainer direction | Linux amd64 first release; other hosts/architectures remain experimental |

Accepted architecture is not a statement that every product integration exists. ADR 0005 amends the simultaneous platform scope in ADRs 0001/0003 for the first release; it leaves their security/runtime decisions and historical evidence intact. Unmet Linux release gates remain open, while Windows/macOS live qualification is deferred rather than counted as passing. MVP-08 accepts the reference GitHub lease backend based on live CAS and protocol evidence; later task handoffs record integration evidence.

Use [the template](template.md) when replacing a significant decision. State which record is superseded.
