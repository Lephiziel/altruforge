# Project-owned runtime configuration

This is Altruforge's **enabled, bounded self-hosting configuration**. Enabling
the manifest does not start a run, authorize a model turn, or permit unattended
work. It uses the `agent-ready` label as the sole eligibility opt-in and
requires independent review, a Draft PR, and `auto_merge: false`. Check the [current labeled issues](https://github.com/Lephiziel/altruforge/issues?q=is%3Aissue%20is%3Aopen%20label%3Aagent-ready)
and the [full selection rules](../docs/task-selection.md). A label alone cannot
establish eligibility. Do not apply `agent-ready` broadly.

The manifest limits the run to one active lease and one open harness PR, denies
all GitHub workflows and `.altruforge` files, and protects licensing and
security policy files. The required Go checks are `go test ./...` and `go vet
./...` in the declared Linux/amd64 Docker execution profile. The exact
`storage.googleapis.com` host was added to the allowlist after maintainer
approval because the Go module proxy redirects some module downloads there.
Both checks passed in fresh workers with empty container-local Go caches;
cleanup was verified. The allowlist is not a wildcard for other Google hosts.
See
[release readiness](../docs/release-readiness.md) and the [MVP-16 candidate
record](../docs/evidence/MVP-16-onboarding-release-candidate.md).

Before any run, a maintainer must still confirm runtime, labels, coordinator
workflow, token permissions, branch rules, and current eligible issues. A contributor must explicitly invoke
`altruforge run Lephiziel/altruforge` for a bounded run.

Implementation agents must follow [AGENTS.md](../AGENTS.md). Local reports and
AI-generated provenance are not upstream attestations; required commands,
upstream CI, and maintainer decisions remain authoritative.
