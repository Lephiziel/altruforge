# Security policy

## Current status

The executable reference CLI and temporary package CI artifacts exist, but no
public release is available and the release gate remains open. See
[release readiness](docs/release-readiness.md) and the
[trust model](docs/security/threat-model.md).

## Reporting a vulnerability

GitHub private vulnerability reporting is enabled for this repository. Open the
repository's **Security** tab and select **Report a vulnerability** to submit a
private report through GitHub. The setting was enabled and read back as
`enabled: true` on 2026-12-23. Do not put sensitive details in a public issue or
pull request.

If GitHub's private reporting flow is unavailable to you, open a public issue
titled **Request for a private security contact** with no vulnerability details,
exploit, credentials, affected private data, or reproduction steps. Do not guess
an email address or disclose sensitive information until a private channel is
confirmed.

## Report contents

Include the affected revision, environment, impact, reproduction steps, and any
proposed mitigation in the private report. Redact account identifiers and
secrets. Coordinated disclosure timing is agreed after the report is assessed.

## Runtime release requirements

A runtime release must document its provider versions, executor, platform matrix, credential boundary, and known limitations. Required isolation cannot be disabled automatically. Credentials, Docker daemon access, and publication permissions remain outside untrusted workers.

Draft PR workflows must not run untrusted pull-request code with a privileged upstream token. See [the execution decision](docs/adr/0003-execution-and-authentication.md) and [the test plan](docs/testing.md).
