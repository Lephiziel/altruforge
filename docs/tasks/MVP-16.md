# MVP-16 Finalize maintainer onboarding and enable proven self-hosting

Status: scoped implementation PR [#79](https://github.com/Lephiziel/altruforge/pull/79) is open for maintainer review; its four required checks pass on the current reviewed head. Release and self-hosting activation remain blocked pending release-readiness evidence and maintainer decisions.
Dependencies: [MVP-14](MVP-14.md), [MVP-15](MVP-15.md)

## Outcome

Turn the verified runtime into documented opt-in project onboarding and a truthful first release.

## Read first

- [docs/release-readiness.md](../../docs/release-readiness.md)
- [docs/product/mvp.md](../../docs/product/mvp.md)
- [.altruforge/README.md](../../.altruforge/README.md)

## Acceptance criteria

- [x] Generate a disabled project manifest, instructions, and opt-in caller workflow with an existing reviewed immutable coordinator pin; reject conflicts and do not claim partial success.
- [x] Document maintainer choices for eligible/excluded labels, checks, limits, and protected paths; the repository has no eligible issue and no label was added.
- [x] Keep local/AI-generated provenance separate from project-controlled checks, upstream CI, and maintainer review.
- [ ] Enable self-hosting only after the remaining runtime, task, check, coordinator, and GitHub-setting gates are actually verified. The manifest remains disabled.
- [ ] Replace the planning-oriented public README with fully release-verified install/usage information; candidate instructions and exact source-build/package checks are recorded, but the release gate remains open.
- [ ] Confirm a usable private reporting/contact path and complete the release gates with the maintainer before advertising a public runtime.

## Out of scope

A marketplace, second-provider parity, native-platform build targets, and auto-merge.

## Required handoff

A tested onboarding walkthrough, updated supported matrix, and a reviewed release checklist.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

See the [MVP-16 onboarding/release-candidate record](../evidence/MVP-16-onboarding-release-candidate.md) and [handoff](../evidence/MVP-16-handoff.md) for executable commands, current issue eligibility, evidence mapping, and outstanding decisions.
