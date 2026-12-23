<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/hero-dark.svg">
    <img src="assets/hero-light.svg" alt="Altruforge — put your AI capacity to work for open source" width="100%">
  </picture>
</p>

<p align="center">
  <strong>Bring your own Codex to an issue a maintainer actually wants solved.</strong><br>
  One issue, a limited run and a Draft PR with check results.
</p>

<p align="center">
  <a href="docs/platforms.md"><img alt="Linux amd64 source preview" src="https://img.shields.io/badge/Linux_amd64-source_preview-246B54?style=flat-square"></a>
  <a href="https://github.com/Lephiziel/altruforge/actions/workflows/documentation.yml"><img alt="Documentation checks" src="https://img.shields.io/github/actions/workflow/status/Lephiziel/altruforge/documentation.yml?branch=main&amp;label=docs&amp;style=flat-square"></a>
  <a href="LICENSE"><img alt="License Apache 2.0" src="https://img.shields.io/badge/license-Apache_2.0-18181B?style=flat-square"></a>
</p>

<p align="center">
  <a href="#try-it-locally">Try it locally</a> ·
  <a href="https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8">Example Draft PR</a> ·
  <a href="docs/pilot.md">Pilot guide</a> ·
  <a href="docs/README.md">Docs</a> ·
  <a href="docs/roadmap.md">Roadmap</a>
</p>

## How it works

The maintainer decides which issues an agent may take, where it may edit files and which checks must pass. A contributor chooses a participating repository and runs Altruforge with their own GitHub account and local Codex sign-in. The project uses GitHub Issues and Actions to coordinate work. No Altruforge server is required.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/workflow-dark.svg">
  <img src="assets/workflow-light.svg" alt="Select an eligible issue, claim it, implement the change and run checks. Hand off a Draft PR or stop with a report." width="100%">
</picture>

**See an actual handoff.** In a controlled Go pilot, [issue #3](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/issues/3) asked for Unicode whitespace normalization. [Draft PR #8](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8) records the exact commit, tests, vet and independent test cases. Upstream CI was unknown at handoff. The maintainer decides whether to merge.

## Try it locally

On **Linux amd64** with Git and Go **1.27.3**, build from source. The build may download Go modules. The demo only needs the resulting binary and standard Linux shell tools.

```sh
git clone https://github.com/Lephiziel/altruforge.git
cd altruforge
mkdir -p ./dist
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ./dist/altruforge ./cmd/altruforge
bash scripts/try-local.sh
```

The demo generates a disabled project in a temporary directory, validates it and tries to enable automatic merging. It should end with **“Blocked as expected. The maintainer keeps the merge decision.”** It cleans up on exit. No GitHub login, Docker daemon or model quota is needed for this check.

## Run one contribution

| Maintainers | Contributors |
| --- | --- |
| [Set up a project](docs/pilot.md#maintainer-setup) and review the pinned GitHub workflow, allowed paths and checks. | Use a Linux amd64 host with Git, GitHub CLI, Docker Engine and exactly **Codex CLI 0.171.0**. |
| Enable the reviewed policy and mark one small issue with explicit [acceptance criteria](docs/pilot.md#one-good-first-issue). | [Sign in](docs/security/authentication.md) with your own accounts, inspect the policy and agree on a budget. |
| Review the diff and upstream CI. Automatic merging is disabled. | Check the result or resume an interrupted run explicitly. |

From the source checkout, replace `OWNER/REPO` with an **enabled, participating project**. Run the last command only when ready to spend model quota and make public GitHub changes, including a task claim and potentially a fork, branch and Draft PR.

```sh
./dist/altruforge doctor --json
./dist/altruforge run OWNER/REPO --max-duration=30m --max-attempts=1
```

`doctor` checks prerequisites. The project may impose tighter limits. A run can finish with no eligible work or stop before publication. See [results and recovery](docs/pilot.md#read-the-result) and the [CLI contract](spec/cli.md).

## Status and limits

- **Linux amd64 source preview.** The [16 MVP tasks](https://github.com/Lephiziel/altruforge/issues/19) and the [bounded readiness review](docs/release-readiness.md) are complete. There is no tagged [public release](docs/releases.md) yet. Windows, macOS and Linux arm64 are [experimental](docs/platforms.md).
- **What we know.** The [six-slot pilot](docs/evidence/MVP-15-linux-pilot-plan.md#results-addendum) produced one Draft PR in three Altruforge attempts. It did not establish a quality advantage over direct Codex or a reduction in review time.
- **What we want to learn.** Will independent Go maintainers offer a second issue? [Join the pilot](https://github.com/Lephiziel/altruforge/issues/82) or [review the plan](docs/roadmap.md). This repository has an [enabled self-hosting policy](.altruforge/README.md). Only explicitly eligible issues can be selected.

## Build with us

Read [CONTRIBUTING.md](CONTRIBUTING.md), the [architecture](docs/architecture.md), the [draft specification](spec/README.md) and the [trust model](docs/security/threat-model.md). Project content is in English. AI-assisted changes follow the same evidence and review requirements.

[Issues](https://github.com/Lephiziel/altruforge/issues) · [Private security reporting](SECURITY.md) · [Apache-2.0 license](LICENSE)

Copyright Altruforge contributors. Provider names describe compatibility. No endorsement is implied.
