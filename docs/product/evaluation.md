# Measuring useful development at scale

How many independently accepted changes can a team deliver per active human hour without increasing regressions, review burden or uncontrolled spending?

This is a prospective protocol. No results or model budget are implied. Keep the [historical pilot](../evidence/MVP-15-maintainer-acceptance.md), the [adoption cohort](https://github.com/Lephiziel/altruforge/issues/82) and the [paired comparison](https://github.com/Lephiziel/altruforge/issues/77) separate. Never reuse their attempts, unused time or acceptance decisions.

## Count the outcome once

Freeze a set of independently reviewable outcomes before assigning work. One acceptance unit has observable criteria and a named decision procedure. Several commits, subtasks, retries or PRs for one outcome contribute at most one acceptance. Record reviewable, accepted, merged, reverted and regressed outcomes separately.

**Throughput** = 60 × accepted units / total active human minutes across all participants.

Include setup, planning, issue writing, contributor supervision, interventions, review, manual integration, repairs and failure handling. Sum simultaneous human effort across participants. Record machine time and wall time separately. Count setup once per cohort and show both first-use and repeat-use results. Include time spent on rejected work. Missing time or a zero denominator makes the rate unknown. Publish the raw counts and separate maintainer minutes.

For example, four accepted outcomes with 30 minutes of setup, 25 of preparation, 45 of review and 20 of repairs yield 2.0 accepted changes per human hour. This is illustrative arithmetic.

## Planned comparison

| Arm | Procedure | Purpose |
| --- | --- | --- |
| A | One direct Codex session at a time | Baseline with ordinary repository tools |
| B | Five direct Codex sessions with human coordination | Compare with parallel execution at equal concurrency |
| C | One Altruforge worker | Measure the effect of policy and verification |
| D | Five Altruforge workers | Compare graph coordination with B and C |
| E | Ten Altruforge workers | Explore scale after five workers qualify |

Start A–D on comparable local resources. If E changes the host topology, record that difference and avoid attributing the entire effect to worker count. Add a matched direct ten-session control before making a causal claim at that level. The twenty-worker recovery trial is separate.

## Before the first attempt

- Record the study ID, hypothesis, arms, sample size rationale, stopping rules, repetitions and analysis method. Freeze independent acceptance tests and a follow-up window for regressions.
- Match workload and difficulty strata. Pin base, policy, graph inputs, model version, reasoning settings, toolchain, executor, network rules and resource limits. Use fresh environments and avoid solution leakage.
- Randomize or counterbalance the order. Include a realistic direct workflow and equivalent access to the project checks. Keep total model budget and hardware limits comparable. Declare exceptions before execution.
- Obtain a separate model budget and isolate any forge writes. Stop on credential exposure, repeated publication, unsafe scope or an exhausted limit. Never retry a failed slot invisibly.

## Record per outcome

| Group | Minimum fields |
| --- | --- |
| Identity | Study, arm, project, task, attempt, base, candidate, policy, executor and environment |
| Human time | Setup, preparation, supervision, review, integration and repairs by role |
| Machine effort | Duration, attempts, observable tokens or cost, queue waits and execution failures |
| Quality | Required checks, independent outcome, integration failures, rework, final disposition and regressions |
| Recovery | Fault point, abandoned work, stale results, duplicate effects and cleanup |

Use an independent evaluator and blind treatment labels where feasible. Record partial or missing observations as unknown. Report every assigned task, excluded records with reasons, failure categories, per-project estimates and uncertainty. Compare D with B for coordination and C with A for single-worker value. Report time to integration and cost per accepted unit alongside throughput.

A twofold improvement is an aspirational target. Do not advertise a speedup until replicated across independent projects with comparable workloads and acceptable quality and cost. A faster run with unmeasured human time cannot establish the claim.
