# Product brief

Help people coordinate, verify and integrate software changes from distributed coding agents while maintainers control the work they accept.

## The job

A maintainer has a backlog of small fixes or a larger migration. Several people can help with their own tools. The maintainer has time to review only a few changes each day. The project needs to decide which changes can proceed independently, which results still match the current base and what deserves human attention.

The first useful action should also work for one developer with an existing diff. That is the next product milestone. The [available source preview](../../README.md#try-it-locally) covers one contributor, an opted-in public project and one bounded Codex run.

## Who comes first

| Participant | Value | Authority |
| --- | --- | --- |
| Developer or small team using coding agents | Check a local change and prepare a reviewable candidate | Owns the workspace, account, budget and submission decision |
| Maintainer with a repeatable Go workload | Plan related tasks, bound review load and see combined checks | Owns policy, task approval, protected checks and merges |
| Volunteer contributor | Offer a bounded run with an existing tool on their own machine | Chooses the project, grants usage and can stop |
| Project reviewer | Reproduce the change and see unresolved risks | Accepts, requests changes or declines |
| Researcher | Replay failure cases and compare controlled conditions | Owns a separate protocol, budget and evidence record |

Start with public Go libraries and CLIs with working tests, explicit rules for AI-assisted contributions and an available reviewer. Separate maintainer-driven use from volunteer enrollment in all adoption reports.

## One example

A Go CLI has three independent commands that parse a duration incorrectly. The maintainer supplies examples and a fixed check for each. A future planner identifies shared parsing code, proposes a prerequisite and splits the remaining independent work. The maintainer approves the plan and a review limit of two.

Workers prepare immutable candidates. One passes its own tests but fails when combined with the new parser. The project sends only the affected work back for repair. The reviewer receives a bounded set of changes with the original failing cases, candidate outcomes and outstanding risks. Project CI checks the exact proposed result. A maintainer still decides what lands.

This example describes the [target architecture](../design/distributed-development.md). Today's [recorded example](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8) covers one issue.

## Product principles

- Keep local checks useful with externally authored code. A contributor should be able to try verification without switching coding tools.
- Keep project-defined evidence reproducible. State exactly what passed, what failed and what was never observed.
- Stop admission when review or storage capacity is exhausted. More available workers alone cannot justify more work.
- Preserve explicit opt-in, supported sign-in, project-owned policy, independent checks and human merge control. No pooled credentials, automatic quota spending or automatic merge.
- Keep the open specification usable without a mandatory hosted service. Additional agents, project discovery and contribution credit remain optional.

## Success

Measure [accepted changes per active human hour](evaluation.md), repeat use, cost, corrections and regressions. An accepted change is a predeclared useful outcome. Splitting a patch into more PRs must not inflate the measure. Follow the [roadmap](../roadmap.md) and [program tracker](https://github.com/Lephiziel/altruforge/issues/86).
