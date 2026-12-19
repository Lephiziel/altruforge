# MVP-14 packaging evidence

## Task and revision

- Task: MVP-14, Issue [#16](https://github.com/Lephiziel/altruforge/issues/16)
- PR head revision: `05c07ff20aaa7464eed6c3faa9c3a09146a06e09`
- CI checkout revision (GitHub pull-request merge commit): `1fb0cd1c07443b01dcc83e237f508c01ab28e9a0`
- Pull request: [#50](https://github.com/Lephiziel/altruforge/pull/50), ready for review

## Environment and dependencies

- GitHub Actions runner labels: `ubuntu-latest`, `macos-latest`,
  `windows-latest`
- Go toolchain: `1.27.3`
- CGO: disabled for packaged builds
- Module dependency versions: committed `go.mod` and `go.sum`; workflow runs
  `go mod tidy` and rejects metadata changes

## Scenario and observation

[CLI package workflow runs 50353610330](https://github.com/Lephiziel/altruforge/actions/runs/50353610330)
and [50355987433](https://github.com/Lephiziel/altruforge/actions/runs/50355987433)
passed all five build/package jobs. The first run's artifacts were downloaded
and checksummed below:

| Target | Build result | Extract/install/run smoke |
| --- | --- | --- |
| Linux amd64 | Passed | Passed on Ubuntu |
| Linux arm64 | Passed (cross-compiled) | Not run |
| macOS arm64 | Passed | Passed on macOS |
| macOS amd64 | Passed (cross-compiled) | Not run |
| Windows amd64 | Passed | Passed on Windows |

Native smoke extracts the generated ZIP, installs the executable into a
simulated per-user directory containing spaces and non-ASCII characters, and
runs `altruforge --help` from there. Cross-compiled targets are build evidence
only, not evidence that they execute on those architectures.

The separate
[documentation and contracts run 50353610398](https://github.com/Lephiziel/altruforge/actions/runs/50353610398)
and rerun
[50355987322](https://github.com/Lephiziel/altruforge/actions/runs/50355987322)
passed. The publication gate was skipped on pull-request events as intended.
No release was published.

## Artifact inventory and checksums

The workflow artifacts are temporary and expire after 30 days. All archives are
unsigned; macOS packages are not notarized. The workflow uploaded a ZIP, a
`.sha256` file, and a `.provenance.json` file for each target. Checksums below
are SHA-256 digests of the ZIP files:

| Artifact | SHA-256 |
| --- | --- |
| `altruforge_0.0.0-dev_linux_amd64.zip` | `aacd00fc8c67dbd3bd2f0680e4bd3f201d24f5687e66fe03c77c246809f93191` |
| `altruforge_0.0.0-dev_linux_arm64.zip` | `2cf224d36cb868503b3ac45e8b6a7486ecc515f56fe85a37aecf5f2a4c64c84c` |
| `altruforge_0.0.0-dev_darwin_arm64.zip` | `b0f7db2d1904170cd8747799da1ecf8f491cdb91c782ea5e243518ee26ed1fdb` |
| `altruforge_0.0.0-dev_darwin_amd64.zip` | `9fc890f06ad316c8673e987800bcf792d59b13228075423b3b7d6cbc947b294f` |
| `altruforge_0.0.0-dev_windows_amd64.zip` | `30bbefc7ea2680e7a07d5b86270d19d1abf2c8712a9b874ba403386103d33b07` |

All five checksum files were downloaded from the run and independently checked
with `sha256sum --check`; all matched.

The provenance records CI checkout revision `1fb0cd1c07443b01dcc83e237f508c01ab28e9a0`,
target OS/architecture, Go version `go1.27.3`, `signed: false`, and
`notarized: false`. The branch head for this candidate is
`05c07ff20aaa7464eed6c3faa9c3a09146a06e09`. These CI artifacts are not public
release downloads.

## Publication command regression check

The review-blocking failure in the original publish command was that GitHub CLI
could not identify a repository from a fresh runner without a checkout. The
publisher now passes `--repo "$GITHUB_REPOSITORY"` explicitly. The
`publication-command-check` job runs `scripts/test-release-publish.sh`, which
invokes the same helper used by the checkout-free publish job from a temporary
directory outside any Git worktree. A stub `gh` captures and checks the exact
arguments; no network call or release occurs. Local command:
`bash scripts/test-release-publish.sh` — **PASS**.

## Limitations

This verifies package build and native CLI installation smoke, not the full
task-to-Draft-PR scenario on Windows/macOS or the complete runtime release gate.
In [Go application run 50353610213](https://github.com/Lephiziel/altruforge/actions/runs/50353610213),
the native application jobs and Linux/macOS executor integrations passed. The
separate Windows executor integration failed when its WSL Docker adapter's
version query timed out after 30 seconds; a bounded direct WSL diagnostic then
showed the Docker daemon responding. This repeats the condition tracked in
[Issue #42](https://github.com/Lephiziel/altruforge/issues/42). It is unrelated
to package creation and is not a Windows package failure. No signing,
notarization, public release, or arm64 runtime execution is claimed.

## Review

- Recorded by the implementation agent, 2026-12-18.
- Maintainer review and acceptance remain pending.
