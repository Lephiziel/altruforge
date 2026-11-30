# Evidence index

The repository has local run-storage implementation evidence and bounded Linux/Windows authentication/execution research evidence. It has no integrated runtime or cross-platform end-to-end evidence. Consult each record's limitations before relying on it.

Add evidence records when a task actually runs. A document describing a scenario is not a record that it passed.

| Field | Required content |
| --- | --- |
| Task and revision | MVP ID and immutable tested commit |
| Environment | Host OS/architecture, agent, executor, and relevant tool versions |
| Scenario | Exact commands or reproducible steps |
| Observation | Passed, failed, blocked, or not run |
| Artifacts | Redacted logs, reports, test output, or CI URL |
| Limitations | Untested behavior, manual steps, and unsupported combinations |
| Review | Reviewer and date |

## Records

| Record | Status |
| --- | --- |
| [MVP-01 boundary](MVP-01-boundary.md) | Linux and Windows research evidence complete for issue #3 under maintainer-directed macOS waiver; product/macOS release gates remain open |
| [MVP-08 GitHub CAS](MVP-08-github-cas.md) | Live concurrent sibling-ref conflict/retry proof and local protocol tests; no target-project workflow activation |

Store public evidence as `docs/evidence/MVP-XX-<topic>.md`. Keep private account artifacts outside the repository.
