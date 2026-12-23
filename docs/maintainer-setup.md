# Maintainer repository settings

These are GitHub UI/account settings, separate from committed files. A document or CODEOWNERS file does not automatically enforce them.

## Suggested presentation

Description: Maintainer-governed AI contributions to open source. Bring your coding agent; follow the project's rules.

Topics: open-source, ai-agents, coding-agents, developer-tools, cli, golang, codex, harness, contributor-tools.

Social preview: upload assets/social-preview.png in the repository's social-preview settings.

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
