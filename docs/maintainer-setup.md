# Maintainer repository settings

These are GitHub UI/account settings, separate from committed files. A document or CODEOWNERS file does not automatically enforce them.

## Suggested presentation

Suggested description for GitHub

> Coordinate AI coding agents under project rules. Verify changes and hand off reviewable Draft PRs. Open-source Go CLI.

Suggested topics include `open-source`, `coding-agents`, `developer-tools`, `cli`, `golang`, `codex`, `github-actions`, `code-review` and `software-engineering`.

Use [social-preview.png](../assets/social-preview.png) for the repository social preview. GitHub stores this setting separately from the artwork in Git.

## Before inviting external contributors

- [x] Enable GitHub private vulnerability reporting and read back `enabled: true` on 2026-12-23; see [SECURITY.md](../SECURITY.md).
- [ ] Publish a suitable confidential conduct contact.
- [x] Read back active main ruleset `27914383`; it requires the Ubuntu, Windows, macOS application and Markdown/draft-contract checks.
- [ ] Avoid a review requirement that the sole maintainer cannot satisfy for their own PRs.
- [ ] Confirm workflow token permissions and third-party action policy. Repository Actions setting is `enabled: true`, `allowed_actions: all`, and `sha_pinning_required: false`; workflow permissions/pins are scoped, but the broad repository action policy remains a maintainer decision.
- [ ] Keep runtime task labels separate from the implementation backlog.
- [ ] Set release permissions only when packaging and readiness evidence exist.

The branch-scoped lease ruleset `30280841` blocks deletion and non-fast-forward
updates without blocking normal CAS updates. The [self-host policy](../.altruforge/README.md) is enabled after both
required Docker checks passed under the reviewed allowlist. Newly generated
projects still start disabled. See the [release checklist](release-readiness.md).
