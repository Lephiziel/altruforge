# AF-09 Codex CLI compatibility evidence

## Task and decision

- Task: AF-09, issue [#93](https://github.com/Lephiziel/altruforge/issues/93).
- Tested: 2026-12-24, Linux x86_64.
- Baseline: Codex CLI `0.171.0`.
- Candidate: Codex CLI `0.178.0`.
- Decision: **continue supporting only exact version `0.171.0`; do not support `0.178.0` yet.**
- Reason: `0.178.0` passed protocol initialization, login-status, and active-profile recognition. This did not establish workspace enforcement or cancellation, and no budgeted turn was run to observe cancellation, quota pause, or live redaction. Unknown evidence is not a pass.

## Pinned artifacts and sources

Both binaries were extracted from the Linux x64 npm platform packages. The package manifests identify the source repository as `https://github.com/openai/codex`, directory `codex-cli`.

| Version | Exact source artifact | npm SHA-512 integrity | npm SHA-1 |
| --- | --- | --- | --- |
| `0.171.0` | [`@openai/codex@0.171.0-linux-x64`](https://registry.npmjs.org/@openai/codex/-/codex-0.171.0-linux-x64.tgz) | `sha512-l66NZkQgdk2C3pbcfULDz42yEUB581MVA6I+Y43Wp4OIqEy73HCdmZ0GTjeAHY2ycuH4N00d9VsLrwT1jxshTw==` | `357cfa00192ae5138edba7dc89ad9ec842fd2945` |
| `0.178.0` | [`@openai/codex@0.178.0-linux-x64`](https://registry.npmjs.org/@openai/codex/-/codex-0.178.0-linux-x64.tgz) | `sha512-B/+rnXGqC65TJO29PE38R2W/q+fdUe3l/+EMtStML5l2+0RHWO++8U2nOYMz26CYIeXO4b/m6eQluGbi9Upb+g==` | `ffc85ecfa99925ddfb8b5c35b15ea407ad3b0e6b` |

The npm wrapper manifests for the corresponding top-level packages were also checked; both point to the same GitHub repository and exact versioned Linux package. No source commit was inferred from the package metadata.

## Redacted capability matrix

`Pass`, `Fail`, and `Unknown` refer to real capability observations, not fixture behavior. “Active workspace-only profile” means the server returned the configured profile ID; it does not by itself prove filesystem or environment enforcement.

| Boundary | `0.171.0` | `0.178.0` | Redacted observation |
| --- | --- | --- | --- |
| Protocol negotiation | Pass | Pass | Both accepted JSON-RPC `initialize`, the `initialized` notification, and `thread/start`; both returned a thread ID and active profile. No explicit protocol-version negotiation field was exposed. |
| Login status | Pass | Pass | Both exact binaries returned `Logged in using ChatGPT` from `login status`. No account identifier or credential data was recorded. |
| Workspace-only controls | Pass | Unknown | The baseline has accepted Linux MVP-01 canary/environment-denial evidence. The candidate returned `activePermissionProfile.id=workspace-only` with an isolated temporary config, but no real tool command/canary was run to verify enforcement. |
| Cancellation | Pass | Unknown | Baseline Linux MVP-01 evidence observed `turn/interrupt`, stopped child work, and recovered a test checkpoint. Candidate cancellation was not exercised because a real turn would use model budget. |
| Quota pause | Unknown | Unknown | No live quota condition was induced. Synthetic error fixtures below check only error classification, not provider pause/resume behavior. |
| Redaction | Unknown | Unknown | No live model output or provider error was induced. Synthetic RPC error fixtures below confirm that provider message/data are not returned in adapter errors. |

## Fixture results (not live capability observations)

The Go fixtures cover both baseline preservation and fail-closed behavior:

| Fixture | Result |
| --- | --- |
| Exact `0.171.0` is the only supported version; `0.172.0`, `0.178.0`, partial, empty, and unknown versions are rejected | Pass |
| Rejected runtime version does not start the app-server or model turn | Pass |
| Workspace-only profile accepted; missing or different profile rejected | Pass |
| Changed authentication messages (`please login`, `authentication required`) classified as authentication failures | Pass |
| Changed quota messages (`quota exceeded`, `usage limit reached`) classified as quota failures | Pass |
| Unknown provider messages/data are not copied into returned adapter errors | Pass |
| CLI doctor reports `0.178.0` as unqualified and run startup uses the same adapter allowlist | Pass |

These are adapter fixture results only. They do not establish that either release will produce those provider messages in a live quota or authentication event.

## Commands and environment

Environment: Arch Linux rolling, Linux x86_64 (`uname -srm`: `Linux 7.3.9-arch1-1 x86_64`), Node `v26.15.0`, npm `12.2.3`. Packages were fetched from the npm registry with `npm pack --ignore-scripts`; binaries reported the exact expected versions:

```text
codex-cli 0.171.0
codex-cli 0.178.0
```

Commands used for version/login/help checks:

```text
baseline/codex --version
candidate/codex --version
baseline/codex login status
candidate/codex login status
baseline/full/vendor/x86_64-unknown-linux-musl/bin/codex app-server --help
candidate/full/vendor/x86_64-unknown-linux-musl/bin/codex app-server --help
baseline/full/vendor/x86_64-unknown-linux-musl/bin/codex sandbox --help
candidate/full/vendor/x86_64-unknown-linux-musl/bin/codex sandbox --help
```

Both `login status` calls were read-only and returned logged-in status. No login, logout, live user configuration write, or credential operation was performed.

For app-server checks, each binary ran against a separate temporary `CODEX_HOME` containing only a disposable `workspace-only` profile and an empty disposable workspace. A temporary client sent `initialize`, `initialized`, and `thread/start` over stdio. Both returned a thread ID and `workspace-only`; no `turn/start` was sent. No model budget was used.

The evidence does not include credentials, user paths, thread IDs, account identifiers, or provider payloads. Npm package hashes identify the exact retrieved artifacts.

## Limitations

- Only Linux x86_64 was checked for the candidate.
- No candidate sandbox canary, command-child environment test, or actual project tool execution was run.
- Candidate cancellation, quota pause, and live redaction remain unknown.
- No provider turn was requested; the live tests intentionally stopped before `turn/start`.
- The app-server is experimental and did not expose a negotiated protocol-version field in the tested responses.
- This evidence does not expand support to `0.178.0` or any version range.
