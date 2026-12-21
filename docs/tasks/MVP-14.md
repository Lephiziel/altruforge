# MVP-14 Implement cross-platform packaging and release checks

Status: accepted; PR #50 merged on 2026-12-19. The packaging task is complete; overall release readiness remains separate and open.
Dependencies: [MVP-02](MVP-02.md), [MVP-13](MVP-13.md)

## Outcome

Produce tested runtime artifacts without claiming that cross-compilation proves execution support.

## Read first

- [docs/platforms.md](../../docs/platforms.md)
- [docs/release-readiness.md](../../docs/release-readiness.md)
- [docs/development.md](../../docs/development.md)

## Acceptance criteria

- [x] Build the declared Windows/macOS/Linux binaries using pinned toolchain/dependencies. Linux amd64/arm64, macOS arm64/amd64, and Windows amd64 package jobs passed in [run 50353610330](https://github.com/Lephiziel/altruforge/actions/runs/50353610330).
- [x] Execute packaging/installation smoke checks on the target OS families, including spaced/non-ASCII paths. Linux amd64, macOS arm64, and Windows amd64 native smoke jobs passed in [run 50353610330](https://github.com/Lephiziel/altruforge/actions/runs/50353610330).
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
  contents permission. Publication passes `--repo "$GITHUB_REPOSITORY"` and
  downloads the tested publisher helper, so the publish runner does not rely on
  a Git checkout to resolve its repository.
- `scripts/test-release-publish.sh` invokes the exact publisher helper from a
  temporary directory outside a Git worktree with a stub `gh`; it verifies the
  tag, repository, assets, and safety flags without network publication.
- `docs/releases.md` records target/build/smoke distinctions and actual
  verification and per-user installation steps. Release-readiness links to the
  enforced publication gate.
- `docs/evidence/MVP-14-packaging.md` records the hosted matrix, artifact
  inventory, and verified SHA-256 digests.

### Validation

| Command or scenario | Environment | Observed result |
| --- | --- | --- |
| `gofmt -w scripts/releasepack/main.go` | Linux amd64, Go 1.27.5 | Passed |
| `go test ./...` | Linux amd64, Go 1.27.5 | Passed |
| `go test -race ./...` | Linux amd64, Go 1.27.5 | Passed |
| `go vet ./...` | Linux amd64, Go 1.27.5 | Passed |
| `bash scripts/test-release-publish.sh` | Linux amd64; temp directory outside a Git worktree; stub `gh` | Passed; exact args verified, no network call |
| `go build -trimpath -buildvcs=false -o /tmp/altruforge-mvp14 ./cmd/altruforge` | Linux amd64, Go 1.27.5 | Passed |
| `go run ./scripts/releasepack -binary /tmp/altruforge-mvp14 -output /tmp/altruforge-mvp14-dist -revision a50b33b427220700dcab42c354c96a19335966ed -version 0.1.0-test` | Linux amd64; package extracted and installed in generated Unicode/spaced path | Passed |
| `sha256sum --check altruforge_0.1.0-test_linux_amd64.zip.sha256` (from `/tmp/altruforge-mvp14-dist`) | Linux amd64 | Passed; checksum verified |
| [CLI packages hosted matrix](https://github.com/Lephiziel/altruforge/actions/runs/50353610330) | GitHub Actions: Ubuntu, macOS, Windows | Passed all five targets; native packaging/install smoke passed on all three OS families |
| [CLI packages rerun](https://github.com/Lephiziel/altruforge/actions/runs/50355987433) | GitHub Actions: Ubuntu, macOS, Windows | Passed all five targets on the follow-up revision |
| [Markdown and draft contracts](https://github.com/Lephiziel/altruforge/actions/runs/50353610398) | GitHub Actions, Ubuntu | Passed |
| [Go application checks](https://github.com/Lephiziel/altruforge/actions/runs/50353610213) | GitHub Actions: Ubuntu, macOS, Windows | Native application tests passed on all three OS; Linux/macOS executor integrations passed; Windows WSL executor adapter timed out, tracked by [Issue #42](https://github.com/Lephiziel/altruforge/issues/42) |
| Publication gate | Pull-request event | Correctly skipped; only manual `v*` tag dispatch can publish |
| Public release publication | Runtime readiness checklist | Deliberately blocked; checklist is not complete and no public package is published |

### Boundaries and dependency handoff

The hosted matrix completed against PR head `05c07ff20aaa7464eed6c3faa9c3a09146a06e09`
using GitHub's tested merge revision
`1fb0cd1c07443b01dcc83e237f508c01ab28e9a0`.
Native Windows amd64, macOS arm64, and Linux amd64 packages were extracted,
installed to Unicode/spaced paths, and invoked successfully. Linux arm64 and
macOS amd64 were cross-compiled but not executed; cross-compilation is not
runtime evidence for those architectures. No signature/notarization was
produced. The artifacts and checksums are temporary GitHub Actions artifacts,
not public releases. MVP-15 can rely on the package matrix but remains blocked
on its separate end-to-end evidence. MVP-16 remains blocked on MVP-15 and the
complete runtime release gate. The full Go application workflow also has
separate Windows executor integration work tracked outside MVP-14.
