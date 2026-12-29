# Evidence index

The repository has local run-storage implementation evidence, a recorded Linux
task-to-Draft-PR live scenario, and bounded Linux/Windows authentication and
execution research evidence. It does not yet have complete cross-platform
release evidence. Consult each record's limitations before relying on it.

Add evidence records when a task actually runs. A document describing a scenario is not a record that it passed.

[ADR 0005](../adr/0005-linux-amd64-first-release.md) sets Linux amd64 as the first release target. Historical records retain their then-current three-OS gates and task-specific waivers; those statements do not reinstate Windows/macOS live-host blockers for the Linux release. See the accepted [Linux readiness checklist](../release-readiness.md) for the current scope. Other runtime targets remain experimental.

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
| [AF-10 failed-run review contract](AF-10-review-contract-regression.md) | Same-run review history confirms commentary-before-final caused strict JSON decoding to fail; failed candidate and run preserved; no retry or publication |
| [MVP-01 boundary](MVP-01-boundary.md) | Linux and Windows research evidence complete for issue #3 under maintainer-directed macOS waiver; macOS remains experimental |
| [MVP-07 Windows WSL2 live executor](MVP-07-windows-wsl.md) | Local Windows/WSL2 live executor integration passed at PR revision `04206df`; hosted Windows Server timeout tracked in [issue #42](https://github.com/Lephiziel/altruforge/issues/42); not Docker Desktop evidence |
| [MVP-13 native Windows CLI](MVP-13-windows-cli.md) | Native Windows/amd64 application tests, vet, and CLI smoke passed at `b10fc6d`; no Codex/GitHub/Docker live contribution |
| [MVP-13 live Linux handoff](MVP-13-live-linux.md) | Live Linux/amd64 task-to-Draft-PR handoff at `c0c0311` created Draft PR #6 with matching coordinator state; not full cross-platform release evidence |
| [MVP-14 packaging](MVP-14-packaging.md) | Five target packages built and native installation smoke passed on Ubuntu, macOS, and Windows; temporary CI artifacts, no public release |
| [MVP-08 GitHub CAS](MVP-08-github-cas.md) | Live concurrent sibling-ref conflict/retry proof and local protocol tests; no target-project workflow activation |
| [MVP-09 GitHub task selection](MVP-09-selection.md) | Deterministic fixtures, claim-conflict reselection, no-work/event persistence, and live read-only GitHub issue/PR discovery; no live claim |
| [MVP-15 maintainer acceptance](MVP-15-maintainer-acceptance.md) | Bounded Linux pilot accepted. Comparative quality, historical setup and review times, and later regressions remain unknown. |
| [MVP-16 onboarding and release candidate](MVP-16-onboarding-release-candidate.md) | The first worker stopped on a network restriction. Both required checks then passed with the approved exact host. Self-hosting and private reporting are enabled. RC4 remains a local candidate. |
| [MVP-16 handoff](MVP-16-handoff.md) | Completion PR evidence, settings readbacks, acceptance matrix, real executor result, release evidence mapping, and exact maintainer network decision |
| [AF-06 local candidate run](AF-06-local-run.md) | Fixture-backed local mode, persistence migration, recovery boundaries and unverified live provider route |
| [AF-10 clean-host follow-up](AF-10-clean-host-follow-up.md) | Fresh Linux amd64 guest, passing standalone local check and Docker executor fixtures; live owner run awaits explicit task, policy, account, and budget approval |
| [MVP-15 Linux evidence map](MVP-15-linux-mapping.md) | Six-slot results and lifecycle/auth evidence mapped; PR #8 accepted unmerged; exceptions and unknown observations are recorded in the maintainer decision |
| [MVP-15 Linux pilot plan](MVP-15-linux-pilot-plan.md) | Six-slot series preserved at `628.039895896 / 1,800` seconds, without retries; PR #8 accepted unmerged; no strict paired comparison |
| [Windows no-work request 08](windows/no-work-request-20261221-08.md) | Frozen guarded request and live identity preflight; native run not yet observed |

Store public evidence as `docs/evidence/MVP-XX-<topic>.md`. Keep private account artifacts outside the repository.

## Native Windows and WSL2 continuation

See [controlled Windows acceptance](Windows-WSL-acceptance.md) for the
maintainer-provided stand, trusted workflow, bounded requests, and actual
qualification criteria. Adding automation does not complete a release gate.
