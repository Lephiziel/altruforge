# MVP-16 Finalize maintainer onboarding and enable proven self-hosting

Status: completion PR is open from `c159c0e974f94422df7d96b034e8be3d7cf73125`. Onboarding PR [#79](https://github.com/Lephiziel/altruforge/pull/79) is merged. The exact Go module-storage redirect host is approved and both real self-host executor checks pass; the manifest is enabled for bounded, explicitly requested runs only. No model run, unattended work, or public release is authorized.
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
- [x] Replace planning-only install claims with a tested Linux amd64 source-build, user-owned PATH install, clean-project init/validate, auth/doctor, and caller-review walkthrough. Do not advertise a public download: none exists and release readiness remains open.
- [x] Private vulnerability reporting is enabled and read back; the Linux route checks and RC4 package evidence are complete. The combined release-readiness row remains open until four required checks pass on the final PR HEAD. Do not advertise/publish a runtime until reviewer acceptance and all remaining gates pass.

## Out of scope

A marketplace, second-provider parity, native-platform build targets, and auto-merge.

## Required handoff

A tested onboarding walkthrough, updated supported matrix, and a reviewed release checklist.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

See the [MVP-16 onboarding/release-candidate record](../evidence/MVP-16-onboarding-release-candidate.md) and [handoff](../evidence/MVP-16-handoff.md) for executable commands, current issue eligibility, evidence mapping, and outstanding decisions.
