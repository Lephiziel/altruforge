# Distributed development design

[Decision](../adr/0006-distributed-development.md) · [Current architecture](../architecture.md) · [Task graph](../plan/README.md)

Only the [documented source preview](../../spec/cli.md) is available today. The following states, operations and capacity model are design requirements for future changes. They introduce no active flags or configuration keys.

## Four entry points

| Proposed operation | Inputs | Allowed result |
| --- | --- | --- |
| Preview a queue | Read-only project, issue, PR and lease metadata | An advisory snapshot. Recheck before claiming. |
| Check a local change | Existing diff, trusted base, selected project checks | A bounded, reproducible comparison. No model or GitHub account required. |
| Prepare a candidate | Explicit task, authorization, isolated workspace and budget | An immutable candidate with a diff, verification and outstanding risks. No push. |
| Submit an approved change | Consent bound to the exact result, fresh authority and a review slot | At most one Draft PR through the approved owner or contributor route |

The current CLI publishes through a contributor fork as part of an authorized run. A project that requires human review before PR creation needs the new consent path first. A local candidate has no implicit remote task claim. An external public claim is itself a visible action and needs permission before it is sent.

## One goal, several candidates

A maintainer wants all commands in a Go CLI to reject negative durations. A shared parser must land in the integration workspace before its dependent commands can be verified. Test data can be prepared independently from a trusted source.

```mermaid
flowchart TD
    G["Approved goal and pinned base"] --> P["Shared parser"]
    G --> F["Independent fixtures"]
    P --> I["Import command"]
    P --> E["Export command"]
    F --> J["Build combined candidate"]
    I --> J
    E --> J
    J --> V{"Required checks pass?"}
    V -->|Yes| R["Contributor and maintainer review"]
    V -->|No| D{"Repair budget available?"}
    D -->|Yes| A["Invalidate affected nodes and replan"]
    D -->|No| S["Stop with evidence"]
    A --> G
```

All replans remain inside the original limits and require fresh approval of changed scope. A fixture produced by a worker is evidence to inspect. Only an independently approved check can define the project gate.

## Plan and admission

A proposal names a goal, stable task IDs, dependencies, expected reads and writes, check IDs, budget ceilings, risk and unresolved assumptions. Planning can be manual or model-assisted. The maintainer approves an immutable plan revision. A model cannot add permissions, required commands or budget.

A task can start only when its required parents have verified inputs, its projected changes are admissible and its worker has the required capabilities. Order overlapping writers and shared interfaces conservatively. Changing a parent invalidates downstream candidates and approvals unless the recorded inputs remain identical. Textual independence does not guarantee semantic compatibility.

### Capacity and recovery

The [current coordinator](../../internal/coordinator/engine.go) deliberately reserves future PR capacity at claim time. Keep that invariant for legacy runs. A new protocol must explicitly negotiate support before changing the reservation rules.

| Resource | Reserve | Release |
| --- | --- | --- |
| Execution slot | Before assigning a worker | Confirmed stop or fenced completion |
| Holding capacity | Before dispatch, for each potential candidate | Verified transfer to review or explicit, recorded disposal |
| Review slot | Before a publication intent becomes visible | Reconciled absence or a confirmed PR closure |

For a trial with five execution slots, five holding slots and two review slots, up to five candidates can be prepared. If all complete, two may proceed to review and three wait. Admission pauses when downstream capacity is full. Count pending publication intents against the review limit. An ambiguous remote effect keeps its reservation until reconciled. Bound both candidate count and retained bytes. Expiring authority fences a worker's result and does not prove that the process stopped.

A coordinator restart must reconstruct each resource from durable records. Report saturation and age of waiting work. If a mixed-version client cannot provide these guarantees, reject it. Do not clear the lease branch or repurpose current reservations.

## Candidate and evidence

Record the plan revision, task, parent results, base SHA, result commit and tree identity, policy digest, executor image, approved checks and actor. Keep a reproducible manifest of inputs. Use independent, least-privileged project checks for remote work. A worker's report, terminal output or model assertion cannot authorize a merge.

| Baseline observation | Candidate observation | Reviewer interpretation |
| --- | --- | --- |
| Expected assertion fails | Pass | Evidence for this particular regression fix |
| Pass | Pass | Existing behavior preserved, reproduction unproven |
| Pass | Fail | New regression |
| Fail | Fail | Unresolved failure, investigate the exact cause |
| Missing, interrupted or infrastructure error on either side | Any | Inconclusive. A required claim stays blocked. |

Combine candidates in the approved order on a fresh base. Record each parent and preserve author attribution. Re-run the required checks against the exact integrated tree. A newly composed commit needs its own review decision. When a join fails, retain unaffected candidates and repair only the smallest justified scope. Bound diagnostic cost, retries and graph-wide time.

## Publication boundary

1. Show the contributor the exact diff, upstream target, check results, warnings, AI disclosure and known costs. Bind consent to identity and destination.
2. Re-read the current base, policy, account, task authority and result. Invalidate stale approval. In the owner route require a permitted new branch. In the contributor route verify the fork's parent and owner.
3. Reserve review capacity atomically, persist intent and submit through a trusted publisher. Workers never receive the publisher credential.
4. After a lost response, reconcile run and task markers with the remote forge. A confirmed match completes the original intent. Multiple matches or incomplete observation require investigation. Never issue a blind second create.
5. Keep local evidence, upstream CI, contributor approval and maintainer disposition distinct. The maintainer retains the merge decision.

## Distribution boundaries

GitHub remains the initial authority for project assignments. SQLite remains local recovery state. Separate machines exchange bounded, immutable results through an explicitly designed transport. Reconstruct the candidate and verify again under project control. Keep provider sessions local to the account owner. Additional adapters must pass capability, isolation, redaction and recovery checks.

Observe coordinator request rates and conflict retries before choosing a service. Specify retention, revocation, migration and rollback before enabling a new authority. Dashboard and discovery clients can read redacted views. Neither grants a task, repository access or publication authority.
