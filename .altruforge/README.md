# Project-owned runtime configuration

This is Altruforge's **disabled, fail-closed self-hosting candidate**, not an
activation. It uses the `agent-ready` label as the sole eligibility opt-in and
requires independent review, a Draft PR, and `auto_merge: false`. At the MVP-16
candidate review no open issue is labeled `agent-ready`; issues #18, #19, #42,
and #77 are therefore not eligible. Closed MVP issues and research work are not
an implicit queue. Do not apply `agent-ready` broadly.

The manifest limits the run to one active lease and one open harness PR, denies
all GitHub workflows and `.altruforge` files, and protects licensing and
security policy files. The required Go checks are `go test ./...` and `go vet
./...` in the declared Linux/amd64 Docker execution profile. Check availability
does not establish that the full runtime release gate has passed; see
[release readiness](../docs/release-readiness.md) and the [MVP-16 candidate
record](../docs/evidence/MVP-16-onboarding-release-candidate.md).

Before any future activation, a maintainer must separately confirm runtime,
checks, labels, coordinator workflow, GitHub token permissions, branch
protections, lease-state branch protection, and current eligible issues. Then
change only `enabled: false` to `enabled: true` in `project.yaml` in a reviewed
commit. That edit does not start a run; a contributor must still explicitly
invoke `altruforge run Lephiziel/altruforge`.

Implementation agents must follow [AGENTS.md](../AGENTS.md). Local reports and
AI-generated provenance are not upstream attestations; required commands,
upstream CI, and maintainer decisions remain authoritative.
