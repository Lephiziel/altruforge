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
| [MVP-07 Windows WSL2 live executor](MVP-07-windows-wsl.md) | Local Windows/WSL2 live executor integration passed at PR revision `04206df`; hosted Windows Server timeout tracked in [issue #42](https://github.com/Lephiziel/altruforge/issues/42); not Docker Desktop evidence |
| [MVP-13 native Windows CLI](MVP-13-windows-cli.md) | Native Windows/amd64 application tests, vet, and CLI smoke passed at `b10fc6d`; no Codex/GitHub/Docker live contribution |
| [MVP-08 GitHub CAS](MVP-08-github-cas.md) | Live concurrent sibling-ref conflict/retry proof and local protocol tests; no target-project workflow activation |
| [MVP-09 GitHub task selection](MVP-09-selection.md) | Deterministic fixtures, claim-conflict reselection, no-work/event persistence, and live read-only GitHub issue/PR discovery; no live claim |

Store public evidence as `docs/evidence/MVP-XX-<topic>.md`. Keep private account artifacts outside the repository.
