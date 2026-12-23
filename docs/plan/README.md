# Engineering backlog

[Program tracker #86](https://github.com/Lephiziel/altruforge/issues/86) · [Roadmap](../roadmap.md) · [Agent guide](../agents/START_HERE.md) · [Completed MVP](../tasks/README.md)

Each link below opens a task with its starting files, boundaries, acceptance criteria and validation. The IDs are engineering work packages. They do not enroll tasks in the Altruforge runtime. Start with **one** ready card per isolated branch. Check GitHub for work in progress before assigning it.

```sh
python3 scripts/plan.py check
python3 scripts/plan.py ready
python3 scripts/plan.py brief AF-01
```

The Python 3 helper reads the local checkout only. It prints a complete English prompt for a task with recorded prerequisites. Exit 3 means the task is blocked or already accepted. Invalid input exits 2. No model, account, CLI build or GitHub token is required. You can also read a card directly without Python.

## Phase 1 · One local change

| Task | Outcome | Requires | GitHub |
| --- | --- | --- | --- |
| [AF-01](AF-01.md) | Make Draft PRs readable at a glance | None | [#85](https://github.com/Lephiziel/altruforge/issues/85) |
| [AF-02](AF-02.md) | Preview an eligible queue without claiming work | None | [#83](https://github.com/Lephiziel/altruforge/issues/83) |
| [AF-03](AF-03.md) | Compare a regression on the base and candidate | None | [#87](https://github.com/Lephiziel/altruforge/issues/87) |
| [AF-04](AF-04.md) | Check a local change without a model | AF-01, AF-02, AF-03 | [#88](https://github.com/Lephiziel/altruforge/issues/88) |
| [AF-05](AF-05.md) | Suggest onboarding settings from repository files | AF-02 | [#89](https://github.com/Lephiziel/altruforge/issues/89) |
| [AF-06](AF-06.md) | Prepare a local candidate without a GitHub fork | AF-04, AF-05 | [#90](https://github.com/Lephiziel/altruforge/issues/90) |
| [AF-07](AF-07.md) | Bind contributor approval to an immutable result | AF-06 | [#91](https://github.com/Lephiziel/altruforge/issues/91) |
| [AF-08](AF-08.md) | Support a maintainer-owned branch for an approved task | AF-07 | [#92](https://github.com/Lephiziel/altruforge/issues/92) |
| [AF-09](AF-09.md) | Qualify a second Codex CLI version | AF-03 | [#93](https://github.com/Lephiziel/altruforge/issues/93) |
| [AF-10](AF-10.md) | Rehearse the local workflow on Altruforge | AF-08, AF-09 | [#94](https://github.com/Lephiziel/altruforge/issues/94) |

## Phase 2 · Five local workers

| Task | Outcome | Requires | GitHub |
| --- | --- | --- | --- |
| [AF-11](AF-11.md) | Validate a versioned task graph | AF-10 | Planned |
| [AF-12](AF-12.md) | Propose a reviewable plan from one goal | AF-11 | Planned |
| [AF-13](AF-13.md) | Separate execution, waiting and publication capacity | AF-11 | Planned |
| [AF-14](AF-14.md) | Run isolated tasks concurrently on one host | AF-13 | Planned |
| [AF-15](AF-15.md) | Detect conflicting tasks before dispatch | AF-11 | Planned |
| [AF-16](AF-16.md) | Verify the combined candidate on a fresh base | AF-14, AF-15 | Planned |
| [AF-17](AF-17.md) | Repair failed integrations within the original budget | AF-12, AF-16 | Planned |
| [AF-18](AF-18.md) | Qualify the five-worker local route | AF-17 | Planned |

## Phase 3 · Distributed contributors

| Task | Outcome | Requires | GitHub |
| --- | --- | --- | --- |
| [AF-19](AF-19.md) | Define worker registration and expiring assignments | AF-18 | Planned |
| [AF-20](AF-20.md) | Qualify one additional agent adapter | AF-18 | Planned |
| [AF-21](AF-21.md) | Reverify a remote candidate at the project boundary | AF-19 | Planned |
| [AF-22](AF-22.md) | Recover work across host loss and delayed publication | AF-21 | Planned |
| [AF-23](AF-23.md) | Measure distributed runs at ten and twenty workers | AF-20, AF-22 | Planned |

## Phase 4 · Optional platform

| Task | Outcome | Requires | GitHub |
| --- | --- | --- | --- |
| [AF-24](AF-24.md) | Display graph progress and review capacity | AF-23 | Planned |
| [AF-25](AF-25.md) | Pilot an optional GitHub App on a test project | AF-23 | Planned |
| [AF-26](AF-26.md) | Publish an opt-in directory of eligible projects | AF-24, AF-25 | Planned |
| [AF-27](AF-27.md) | Show opt-in contribution credit and outcomes | AF-26 | Planned |
| [AF-28](AF-28.md) | Decide whether to expand the public platform | AF-27 | Planned |

## How the queue moves

1. The [queue](queue.json) records the phase, GitHub issue, prerequisite IDs and accepted PR URL for each card. A null acceptance means the task is still open. The helper validates the graph and URL shape offline. It cannot certify GitHub state or check human approval.
2. Before assigning work, confirm the issue scope and merged evidence for every prerequisite. Check active PRs for overlapping edits. Use [the dispatch guide](../agents/START_HERE.md) for shared files and coordination.
3. After acceptance, the integrator records the merged evidence PR URL in `accepted` on the corresponding entry and checks the item in #86. Batch independent status changes in one small follow-up. Do not have parallel implementation branches mark themselves accepted.
4. To split a card, add a new stable ID and Markdown file, update dependent entries and this index, and run `python3 -m unittest discover -s scripts -p 'test_*.py'`. Promote a planned card to a GitHub issue when it approaches execution. Fill in its number here and in the queue.
5. The [external pilot](https://github.com/Lephiziel/altruforge/issues/82), [quality study](https://github.com/Lephiziel/altruforge/issues/77) and [Windows investigation](https://github.com/Lephiziel/altruforge/issues/42) keep separate evidence. Phase 4 requires an affirmative pilot decision even when code prerequisites pass.
