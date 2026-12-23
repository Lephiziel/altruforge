# Security policy

## Current status

The executable reference CLI and temporary package CI artifacts exist, but no
public release is available and the release gate remains open. See
[release readiness](docs/release-readiness.md) and the
[trust model](docs/security/threat-model.md).

## Reporting a vulnerability

Use GitHub's **Report a vulnerability** option if it is visible in the
repository's Security tab. An authenticated GitHub API check on 2026-12-22
returned 404 for the private vulnerability reporting endpoint; this does not
establish that reporting is enabled. No private mailbox or alternative channel
has been confirmed by the maintainer.

If that option is unavailable, open an issue titled **Request for a private
security contact**. Include no exploit, credentials, affected private data, or
reproduction details. Wait for a maintainer-confirmed private channel before
sending sensitive information.

There is no configured project security mailbox yet. Do not send sensitive material to guessed addresses.

## Report contents

Once a private channel exists, include the affected revision, environment, impact, reproduction steps, and any proposed mitigation. Redact account identifiers and secrets. Coordinated disclosure timing is agreed after the report is assessed.

## Runtime release requirements

A runtime release must document its provider versions, executor, platform matrix, credential boundary, and known limitations. Required isolation cannot be disabled automatically. Credentials, Docker daemon access, and publication permissions remain outside untrusted workers.

Draft PR workflows must not run untrusted pull-request code with a privileged upstream token. See [the execution decision](docs/adr/0003-execution-and-authentication.md) and [the test plan](docs/testing.md).
