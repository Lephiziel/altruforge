# Architecture decisions

| Record | Status | Decision |
| --- | --- | --- |
| [0001](0001-reference-runtime.md) | Accepted | Go reference CLI with durable local state and protocol adapters |
| [0002](0002-specification-and-license.md) | Accepted | Independent draft specification and Apache-2.0 |
| [0003](0003-execution-and-authentication.md) | Accepted for MVP-01 Linux/Windows research; product/macOS gates remain | Supported provider login and observed controlled execution boundaries |
| [0004](0004-github-coordination.md) | Accepted for reference backend; end-to-end integration unverified | GitHub-controlled leases with fenced generations and non-forced CAS state updates |

Accepted architecture is not a statement that every product integration exists. MVP-01 records the research evidence and macOS issue waiver; product integration/release readiness remain separate gates. MVP-08 accepts the reference GitHub lease backend based on live CAS and protocol evidence; end-to-end workflow activation remains unverified.

Use [the template](template.md) when replacing a significant decision. State which record is superseded.
