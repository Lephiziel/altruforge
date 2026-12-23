# Task handoff template

Copy the relevant sections into the pull request. Keep evidence concise and redact sensitive output.

## Task and revision

- Card, issue and branch
- Starting commit and tested head
- Prerequisite PRs and evidence verified

## Result and boundaries

Describe the observable behavior, affected paths, preserved behavior and explicit exclusions. Identify any changes to contracts, migrations, trust boundaries or rollback.

## Acceptance evidence

| Criterion | Command or fixture | Revision and environment | Observed outcome |
| --- | --- | --- | --- |
| Replace with a criterion from the card | Exact invocation | OS, versions and SHA | Pass, fail, blocked or untested |

Include the original failure, relevant negative cases and the smallest reproducible success. Distinguish controlled fixtures, real platform runs and upstream CI.

## Integration and recovery

Indicate shared files or dependencies that changed while the task was in progress. For stateful work record restart behavior, reconciliation, cleanup and any remaining remote effect. Link missing evidence or a follow-up when applicable.

## Decision for the maintainer

State what can be accepted, what still blocks acceptance and which work a merge could unlock. Record material AI assistance and external sources. The integrator updates the engineering queue after review.
