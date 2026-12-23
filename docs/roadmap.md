# Roadmap

[Engineering backlog](plan/README.md) · [Tracker #86](https://github.com/Lephiziel/altruforge/issues/86) · [Design](design/distributed-development.md) · [Measurement](product/evaluation.md)

Increase the number of accepted changes per hour of human work while keeping review load, cost and recovery under project control.

The [Linux amd64 MVP](https://github.com/Lephiziel/altruforge/issues/19) is the implemented baseline. The [first six slots](evidence/MVP-15-linux-pilot-plan.md#results-addendum) yielded one Draft PR from three assisted attempts. One stopped before model invocation and one produced no change. The direct attempts also had failures. This small pilot established a handoff and did not establish superiority. Tagged publication stays a [separate decision](release-readiness.md).

## Delivery gates

| Phase | Deliverable | Evidence required to advance |
| --- | --- | --- |
| 1 · [One developer](plan/AF-01.md) | Readable PRs, preview, local checks, guided setup, owner workflow and explicit submission | [AF-10](plan/AF-10.md) records a clean local check, a failed check, an owner handoff and restart evidence. Show the real amount of human work. |
| 2 · [One host](plan/AF-11.md) | Approved dependency graph, conflict analysis, independent workers, bounded review queue and combined checks | [AF-18](plan/AF-18.md) replays one, two and five workers with crashes, stale work and a two-review limit. No lost result or excess publication. |
| 3 · [Independent hosts](plan/AF-19.md) | Expiring assignments, another adapter evaluation, untrusted result transfer and project-side verification | [AF-23](plan/AF-23.md) qualifies ten workers before attempting twenty. Distinguish real hosts from simulations. |
| 4 · [Optional platform](plan/AF-24.md) | Read-only dashboard, GitHub App, opt-in directory and contribution credit | Require repeat demand in #82 before building. [AF-28](plan/AF-28.md) compares adoption and review burden with standalone use. |

These are objectives, not claims about supported scale. The [current specification](../spec/README.md) defines available behavior. The [decision record](adr/0006-distributed-development.md) explains the sequencing.

## First assignments

Start [AF-01](plan/AF-01.md), [AF-02](plan/AF-02.md) and [AF-03](plan/AF-03.md) in separate worktrees. See [the ownership split](agents/START_HERE.md#first-parallel-assignments). The CLI for checking local changes depends on those three packages. The [queue](plan/README.md) also identifies independent onboarding and compatibility work.

## External pilot in parallel

[Tracker #82](https://github.com/Lephiziel/altruforge/issues/82) measures whether an independent maintainer offers a second issue. Use the [one-issue guide](pilot.md) and the currently supported fork route. Confirm explicit permission for automated Draft PRs. Record projects that require prior human approval separately and offer a future supervised route only when it exists.

| Window from first opt-in | Activity | Record |
| --- | --- | --- |
| Before admission | Show the local demo and a real PR to a potential maintainer. | First point of friction, explicit declines, no response and setup drop-offs |
| Weeks 1–2 | Walk through one regression with one project and one contributor. | Setup, issue preparation, interventions, review and repair time |
| Weeks 3–4 | Expand to three independently maintained projects. Admit at most ten distinct issues, one at a time per project. | Every admitted task including selection failures, empty results and unpublished changes |
| Weeks 5–6 | Close enrollment. Observe each first outcome for 14 days. | Reviewable drafts, merges, corrections, repeat issues and missing observations |

Expand if three independent projects participate, at least five distinct issues yield drafts reviewable without a rewrite, and at least two maintainers actually queue a second issue within 14 days. These are proposed decision thresholds. Publish denominators and wait for complete follow-up before making the decision.

If setup dominates, inspect [preview](plan/AF-02.md), [detection](plan/AF-05.md) and [compatibility](plan/AF-09.md). If review dominates, inspect the evidence and failed diffs. If volunteers are scarce, measure the owner-driven route separately. On credential exposure, an out-of-scope publication or duplicate PR, stop and follow [private reporting](../SECURITY.md) for sensitive findings.

## Separate work

- [Study #77](https://github.com/Lephiziel/altruforge/issues/77) requires its own frozen comparison and approved budget. The [scale study](product/evaluation.md) extends the research questions without changing the existing experiment.
- [Windows #42](https://github.com/Lephiziel/altruforge/issues/42) stays an experimental-host investigation. Keep the existing application and packaging matrix and [Linux release boundary](platforms.md).
- Every phase keeps the deployed one-task route available unless an explicit migration and rollback decision supersedes it.
