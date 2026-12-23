# MVP-16 Finalize maintainer onboarding and enable proven self-hosting

Completed in [#79](https://github.com/Lephiziel/altruforge/pull/79) and [#80](https://github.com/Lephiziel/altruforge/pull/80). The self-host manifest is enabled for bounded, explicitly requested runs. Tagged publication remains a separate maintainer action.

Dependencies: [MVP-14](MVP-14.md), [MVP-15](MVP-15.md)

## Outcome

Turn the verified runtime into documented opt-in project onboarding and a truthful first release.

## Read first

- [docs/release-readiness.md](../../docs/release-readiness.md)
- [docs/product/mvp.md](../../docs/product/mvp.md)
- [.altruforge/README.md](../../.altruforge/README.md)

## Acceptance criteria

- [x] Generate a disabled project manifest and instructions; commit the real opt-in caller with two identical reviewed immutable coordinator pins; reject conflicts and do not claim partial success.
- [x] Document maintainer choices for eligible/excluded labels, checks, limits, and protected paths; the repository has no eligible issue and no label was added.
- [x] Keep local/AI-generated provenance separate from project-controlled checks, upstream CI, and maintainer review.
- [x] Enable self-hosting only after the declared Docker `go test ./...` and `go vet ./...` pass under the approved exact-host allowlist. Both checks passed for the self-host manifest and an `init`-generated profile with fresh worker caches; no model or contribution run was started.
- [x] Replace planning-only install claims with a tested Linux amd64 source-build, user-owned PATH install, clean-project init/validate, auth/doctor, and caller-review walkthrough. Use the source build until a tagged package is published.
- [x] Private vulnerability reporting was enabled and confirmed. The [readiness review](../release-readiness.md) accepted the Linux route checks, RC4 package evidence and four required checks on the final implementation revision.

## Out of scope

A marketplace, second-provider parity, native-platform build targets, and auto-merge.

## Required handoff

A tested onboarding walkthrough, updated supported matrix, and a reviewed release checklist.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

See the [MVP-16 onboarding/release-candidate record](../evidence/MVP-16-onboarding-release-candidate.md) and [handoff](../evidence/MVP-16-handoff.md) for executable commands, the issue queue at acceptance, evidence mapping and recorded decisions.
