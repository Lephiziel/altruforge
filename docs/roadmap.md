# Roadmap

## Next decision

**Will two independent maintainers queue a second issue after the first result?** Test this with small public Go libraries and CLIs that already run automated checks and welcome AI-assisted patches. The value to measure is the maintainer's time from preparing an issue to accepting or rejecting the change.

The [Linux amd64 MVP](https://github.com/Lephiziel/altruforge/issues/19) is implemented. Its [six-slot pilot](evidence/MVP-15-linux-pilot-plan.md#results-addendum) recorded one Draft PR from three assisted attempts. One failed before a model ran and one produced no change. The direct Codex attempts also encountered failures. This establishes a possible handoff on a controlled fixture. We still need evidence about review cost, comparative quality and independent use.

## First six weeks after opt-in

| Window | Work | Evidence for the decision |
| --- | --- | --- |
| Before the first run | Try the [local demo](../README.md#try-it-locally). Review the Linux [publication procedure](release-readiness.md#release-contents-and-publication-procedure) separately. | A tester can explain which changes and checks the maintainer controls. Record the first point of confusion. Inspect [the pilot PR description](https://github.com/Lephiziel/altruforge/issues/85) with a reviewer. |
| Weeks 1–2 | Walk through [one small issue](pilot.md) with one maintainer and one contributor. Observe setup before adding features. | Record setup time, who needed help, first blocker and the maintainer's disposition. |
| Weeks 3–4 | Expand to three independent projects, one issue at a time per project. Admit at most ten distinct issues across the cohort. | Keep every outcome, including no work, failed checks and unpublished changes. Record preparation, review and repair minutes. |
| Weeks 5–6 | Close enrollment and follow each project's first outcome for 14 days. | Report reviewable drafts, merges, repeat issues, missing observations and why maintainers stopped. |

Use [pilot tracker #82](https://github.com/Lephiziel/altruforge/issues/82) for enrollment and the decision. Include everyone who tried onboarding in the setup report. Count a second issue only when the maintainer actually makes it eligible. A positive comment or a star does not count.

## How we decide

These thresholds guide the next product decision in a small pilot.

- **Expand** if three independent projects participate, at least five distinct issues yield drafts the maintainer can review without a rewrite, and at least two maintainers queue a second issue within 14 days. Publish the denominators and separate reviewable drafts from merges.
- **Fix onboarding first** if willing projects stall before a useful run. Test [read-only queue preview #83](https://github.com/Lephiziel/altruforge/issues/83) if contributors cannot tell whether there is work. If exact Codex version pinning dominates, test another version against the same isolation and recovery requirements before changing support.
- **Fix review cost first** if drafts arrive but maintainers decline another issue. Check whether the scope, acceptance evidence, diff or repair burden caused the decision. Compare with a similar change the maintainer handled directly.
- **Reconsider the audience** if maintainers prefer to run their own agent. Test the same policy and checks with a maintainer driving the run. Report that separately from volunteer adoption.
- **Stop immediately** on credential exposure, an out-of-scope change reaching publication or a duplicate PR. Preserve redacted evidence and use [private reporting](../SECURITY.md) for sensitive findings.

## Parallel work

The prospective [paired quality study #77](https://github.com/Lephiziel/altruforge/issues/77) needs its own fixed tasks, environments, independent checks and approved budget. The product pilot cannot establish a causal advantage over direct Codex.

Keep [Windows executor investigation #42](https://github.com/Lephiziel/altruforge/issues/42) separate from the Linux pilot. Preserve the package and application matrices. Revisit additional providers, a hosted project directory and a GUI after observing repeat use. The maintainer retains the merge decision.
