# Project-owned runtime configuration

This is Altruforge's **disabled, fail-closed self-hosting candidate**, not an
activation. It uses the `agent-ready` label as the sole eligibility opt-in and
requires independent review, a Draft PR, and `auto_merge: false`. The latest
read-only queue check on 2026-12-23 found open issues #18, #19, #42, and #77,
none labeled `agent-ready`; therefore the queue is empty. Closed MVP issues and
research work are not an implicit queue. Do not apply `agent-ready` broadly.

The manifest limits the run to one active lease and one open harness PR, denies
all GitHub workflows and `.altruforge` files, and protects licensing and
security policy files. The required Go checks are `go test ./...` and `go vet
./...` in the declared Linux/amd64 Docker execution profile. On 2026-12-23 the
real worker failed closed because `proxy.golang.org` redirected a module
download to `storage.googleapis.com`, which is not allowlisted. Do not widen the
network policy without maintainer review; the manifest must stay disabled until
both commands pass under the approved profile. See
[release readiness](../docs/release-readiness.md) and the [MVP-16 candidate
record](../docs/evidence/MVP-16-onboarding-release-candidate.md).

Before any future activation, a maintainer must approve the exact network
allowlist correction and verify both checks, then confirm runtime, labels,
coordinator workflow, token permissions, branch rules, and current eligible
issues. Only then change `enabled: false` to `enabled: true` in a reviewed
commit. That edit does not start a run; a contributor must still explicitly
invoke `altruforge run Lephiziel/altruforge`.

Implementation agents must follow [AGENTS.md](../AGENTS.md). Local reports and
AI-generated provenance are not upstream attestations; required commands,
upstream CI, and maintainer decisions remain authoritative.
