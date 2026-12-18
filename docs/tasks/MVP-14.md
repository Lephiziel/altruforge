# MVP-14 Implement cross-platform packaging and release checks

Status: packaging and release automation implemented; acceptance evidence pending.
Dependencies: [MVP-02](MVP-02.md), [MVP-13](MVP-13.md)

## Outcome

Produce tested runtime artifacts without claiming that cross-compilation proves execution support.

## Read first

- [docs/platforms.md](../../docs/platforms.md)
- [docs/release-readiness.md](../../docs/release-readiness.md)
- [docs/development.md](../../docs/development.md)

## Acceptance criteria

- [ ] Build the declared Windows/macOS/Linux binaries using pinned toolchain/dependencies. Workflow configured; hosted matrix results not yet observed.
- [ ] Execute packaging/installation smoke checks on the target OS families, including spaced/non-ASCII paths. The smoke installs and runs the extracted binary in a simulated per-user directory. Native smoke is configured for Linux amd64, macOS arm64, and Windows amd64; hosted results are pending.
- [x] Generate checksums and source revision references; document artifact provenance and actual install steps.
- [x] Keep release permissions restricted and require the runtime readiness gate before publication.
- [x] Keep signing/notarization status explicit; packages report unsigned and not notarized.
- [x] Update documentation to distinguish a target, a built artifact, and a verified runtime route.

## Out of scope

Publishing an untested installer, silent auto-update, and operating-system claims based only on build output.

## Required handoff

Artifact inventory, packaging CI results, checksums, and release readiness status.

Use [the handoff template](../agents/HANDOFF.md). All changes and reports must be in English.

## Implementation handoff

### Changes

- `.github/workflows/release.yml` builds Linux amd64/arm64, macOS arm64/amd64,
  and Windows amd64 artifacts with Go 1.27.3 and committed module metadata.
  Native targets extract and install the CLI to a Unicode/spaced path before
  running it; cross-built
  targets are explicitly not represented as runtime-tested.
- `scripts/releasepack` creates ZIP packages, SHA-256 files, and JSON source
  provenance. Every package says it is unsigned; macOS notarization is not
  claimed.
- Workflow artifacts are temporary. A separate manual publication job has
  `contents: write` permission and requires a `v*` tag plus every
  `docs/release-readiness.md` checkbox checked. Build jobs have read-only
  contents permission.
- `docs/releases.md` records target/build/smoke distinctions and actual
  verification and per-user installation steps. Release-readiness links to the
  enforced publication gate.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `gofmt -w scripts/releasepack/main.go` | Linux amd64, Go 1.27.5 | Passed |
| `go test ./...` | Linux amd64, Go 1.27.5 | Passed |
| `go test -race ./...` | Linux amd64, Go 1.27.5 | Passed |
| `go vet ./...` | Linux amd64, Go 1.27.5 | Passed |
| `go build -trimpath -buildvcs=false -o /tmp/altruforge-mvp14 ./cmd/altruforge` | Linux amd64, Go 1.27.5 | Passed |
| `go run ./scripts/releasepack -binary /tmp/altruforge-mvp14 -output /tmp/altruforge-mvp14-dist -revision a50b33b427220700dcab42c354c96a19335966ed -version 0.1.0-test` | Linux amd64; package extracted and installed in generated Unicode/spaced path | Passed |
| `sha256sum --check altruforge_0.1.0-test_linux_amd64.zip.sha256` (from `/tmp/altruforge-mvp14-dist`) | Linux amd64 | Passed; checksum verified |
| `.github/workflows/release.yml` hosted matrix and publication gate | GitHub Actions | Not run from this checkout; Windows/macOS and cross-target artifacts remain unverified |
| Public release publication | Runtime readiness checklist | Blocked; checklist is not complete and no package is published |

### Boundaries and dependency handoff

The local Linux amd64 package smoke is direct evidence only for that package on
this host. CI must demonstrate the native Windows and macOS package smoke tests
before those targets can be marked verified. Linux arm64 and macOS amd64 are
cross-compiled only; cross-compilation is not execution evidence. No
signature/notarization was produced. MVP-15 can use the configured artifact
matrix but remains blocked on actual hosted CI and its own end-to-end evidence.
MVP-16 remains blocked on MVP-15 and the complete runtime release gate.
