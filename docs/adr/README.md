# Architecture decisions

| Record | Status | Decision |
| --- | --- | --- |
| [0001](0001-reference-runtime.md) | Accepted | Go reference CLI with durable local state and protocol adapters |
| [0002](0002-specification-and-license.md) | Accepted | Independent draft specification and Apache-2.0 |
| [0003](0003-execution-and-authentication.md) | Accepted for MVP-01 Linux/Windows research; product/macOS gates remain | Supported provider login and observed controlled execution boundaries |
| [0004](0004-github-coordination.md) | Proposed, evidence-gated | GitHub-controlled leases with fenced generations and CAS state updates |

Accepted architecture is not a statement that implementation exists. Evidence-gated records contain a candidate approach and required proof. MVP-01 records the research evidence and macOS issue waiver; product integration/release readiness remain separate gates. [MVP-08](../tasks/MVP-08.md) addresses later execution-runtime implementation.

Use [the template](template.md) when replacing a significant decision. State which record is superseded.
