# CLI packages and installation

## Artifact status

No public release exists and there is no download URL. MVP-16's local
`0.1.0-mvp16-rc.4` Linux amd64 package is the latest **release candidate**, not
a published release or workflow artifact. RC3 remains preserved as historical
candidate evidence. The tested source, package inventory, checksum, provenance,
and limitations for both are in the
[MVP-16 candidate record](evidence/MVP-16-onboarding-release-candidate.md).

The proposed first publication is tag `v0.1.0-mvp16`, Linux amd64 only, after
reviewer acceptance of the [release-readiness gate](release-readiness.md). The
tag, final workflow artifacts, and publication do not exist yet.

### Candidate notes (not a public release)

The local candidate contains the `altruforge` Linux amd64 executable and
`INSTALL.txt`. Sidecars are the `.zip.sha256` checksum and
`.zip.provenance.json` source/target record. The SHA-256 digest is an integrity
check, **not a digital signature**. This candidate is unsigned and has no
notarization; its source revision and exact digest are recorded in the evidence
record. Do not distribute it as a supported public release.

The first runtime release target is the documented Linux amd64 route under
[ADR 0005](adr/0005-linux-amd64-first-release.md). Windows, macOS, and Linux
arm64 packages remain experimental. The build matrix below is preserved; an
archive or successful packaging smoke is not a full runtime-support claim.
Release documentation and any experimental downloads must state that status.

The [CLI package workflow](../.github/workflows/release.yml) is the source of
release packages. It builds these Go targets with CGO disabled and the Go version
in `go.mod`:

| Target | Build mode | Runtime packaging smoke |
| --- | --- | --- |
| Linux amd64 | Native on Ubuntu | Native Ubuntu runner |
| Linux arm64 | Cross-compiled on Ubuntu | Not executed on arm64 |
| macOS arm64 | Native on macOS | Native macOS runner |
| macOS amd64 | Cross-compiled on macOS | Not executed on amd64 |
| Windows amd64 | Native on Windows | Native Windows runner |

Every target produces a ZIP containing the CLI and `INSTALL.txt`, a SHA-256
checksum file, and JSON provenance identifying the target and source revision.
The package smoke extracts the archive, copies the executable into a simulated
per-user install directory, and runs it from a path containing spaces and
non-ASCII characters on native targets. Cross-compilation is not execution
evidence. The archives are unsigned and macOS packages are not notarized.

Pull request and branch workflow artifacts are temporary CI artifacts, not
releases. No download is considered available until a maintainer publishes a
tagged GitHub release after the [release-readiness gate](release-readiness.md)
passes. Inspect that checklist and the workflow run for the exact revision and
platform results before relying on any package.

## Verify a downloaded package

Download the ZIP, its matching `.sha256` file, and `.provenance.json` from the
same release. Verify the checksum before extracting:

```sh
sha256sum --check altruforge_VERSION_OS_ARCH.zip.sha256
```

On Windows PowerShell, compare the SHA-256 printed by:

```powershell
(Get-FileHash .\altruforge_VERSION_OS_ARCH.zip -Algorithm SHA256).Hash
Get-Content .\altruforge_VERSION_OS_ARCH.zip.sha256
```

The digest in the checksum file must match the hash. Confirm
`source_revision`, `target_os`, and `target_arch` in the provenance file.

## Install for the current user

Extract the ZIP. Run `altruforge --help` (on Windows,
`.\altruforge.exe --help`) from the extracted directory first. To make the
command available on `PATH`, place the executable in a user-owned directory
already on `PATH`; for example:

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 altruforge "$HOME/.local/bin/altruforge"
```

On Windows, create a user-owned directory such as `%LOCALAPPDATA%\Altruforge`,
copy `altruforge.exe` there, and add that directory to the user's `PATH`. Open a
new terminal and verify with `altruforge.exe --help`. On macOS, Gatekeeper may
warn because the package is unsigned and not notarized; no signing or
notarization is implied by these instructions.
