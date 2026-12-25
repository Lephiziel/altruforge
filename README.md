<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/hero-dark.svg">
    <img src="assets/hero-light.svg" alt="Altruforge — Scale development without scaling chaos." width="100%">
  </picture>
</p>

<p align="center">
  <strong>Coordinate coding agents. Verify their changes. Keep maintainers in control.</strong>
</p>

<p align="center">
  <a href="docs/platforms.md"><img alt="Linux amd64 source preview" src="https://img.shields.io/badge/Linux_amd64-source_preview-176648?style=flat-square"></a>
  <a href="go.mod"><img alt="Go 1.27.3" src="https://img.shields.io/badge/Go-1.27.3-155969?style=flat-square"></a>
  <a href="https://github.com/Lephiziel/altruforge/actions/workflows/documentation.yml"><img alt="Documentation checks" src="https://img.shields.io/github/actions/workflow/status/Lephiziel/altruforge/documentation.yml?branch=main&amp;label=docs&amp;style=flat-square"></a>
  <a href="LICENSE"><img alt="License Apache 2.0" src="https://img.shields.io/badge/license-Apache_2.0-152925?style=flat-square"></a>
</p>

<p align="center">
  <a href="#try-it-locally">Quickstart</a> ·
  <a href="https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8">Example PR</a> ·
  <a href="docs/pilot.md">Pilot guide</a> ·
  <a href="docs/README.md">Docs</a> ·
  <a href="docs/roadmap.md">Roadmap</a> ·
  <a href="docs/agents/START_HERE.md">Pick a task</a>
</p>

**Altruforge** is an open-source Go CLI for projects that accept AI-assisted contributions. A maintainer chooses the issues, allowed files and required checks. A contributor brings their own coding agent and sets a time and attempt limit. The maintainer receives a Draft PR with the proposed change and its check results, or the run stops before submission.

We're building toward **distributed development** where a team can split a goal across agents, verify the combined change and limit the number of PRs waiting for review. The [current source preview](docs/platforms.md) handles one issue per run with local Codex, GitHub Issues and Actions. It requires no Altruforge server.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/workflow-dark.svg">
  <img src="assets/workflow-light.svg" alt="Select an eligible issue, claim a lease, implement with Codex, run checks and review, then open a Draft PR for a human decision." width="100%">
</picture>

- **Before work starts**, the project must opt in. A time-limited claim reserves an eligible issue under the project's [coordination rules](spec/coordination.md).
- **Before publication**, Altruforge checks the candidate against the pinned project policy. Required checks run in Docker. A local pass cannot stand in for upstream CI.
- **At handoff**, the reviewer gets a specific commit and a record of what ran. The maintainer decides whether to merge.

In a controlled Go pilot, [issue #3](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/issues/3) asked for Unicode whitespace normalization. [Draft PR #8](https://github.com/SkinyFlash/altruforge-mvp15-quality-pilot/pull/8) records the patch, tests, vet and independent test cases. Upstream CI was unknown at handoff.

## Try it locally

Build on **Linux amd64** with Git and Go **1.27.3**. The build may download Go modules. The demo uses a temporary project and standard shell tools. It needs no GitHub login, Docker daemon or model quota.

```sh
git clone https://github.com/Lephiziel/altruforge.git
cd altruforge
mkdir -p ./dist
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ./dist/altruforge ./cmd/altruforge
bash scripts/try-local.sh
```

The demo generates a disabled project, validates its policy, tries to enable automatic merging and cleans up on exit. The last line should read **“Blocked as expected. The maintainer keeps the merge decision.”**

## Run one contribution

| Maintainer | Contributor |
| --- | --- |
| [Set up a project](docs/pilot.md#maintainer-setup) and review the pinned GitHub workflow, allowed paths and checks. | Use Linux amd64 with Git, GitHub CLI, Docker Engine and exactly **Codex CLI 0.171.0**. |
| Enable the reviewed policy and mark one small issue with explicit [acceptance criteria](docs/pilot.md#one-good-first-issue). | [Sign in](docs/security/authentication.md) with your own accounts, inspect the policy and agree on a budget. |
| Review the diff and upstream CI. Automatic merging is disabled. | Inspect the [result and recovery options](docs/pilot.md#read-the-result). |

From the source checkout, check your prerequisites.

```sh
./dist/altruforge doctor --json
```

> [!IMPORTANT]
> Replace `OWNER/REPO` with an enabled, participating project. A real run can spend model quota and make public GitHub changes, including a task claim and contributor-fork branch. Review mode does not create a Draft PR until you explicitly submit the candidate. Project limits can be stricter than your own.

```sh
./dist/altruforge run OWNER/REPO --max-duration=30m --max-attempts=1
```

By default the run stops at `awaiting_consent`. Inspect the exact candidate before submitting it:

```sh
./dist/altruforge review-publication RUN-ID
./dist/altruforge submit-publication RUN-ID --approve DIGEST
```

Use `cancel-publication RUN-ID` or `stop RUN-ID` to cancel while waiting; neither sends a publication request. Only projects that explicitly set `publication.mode: legacy_auto` retain the older immediate Draft PR handoff.

See the [CLI contract](spec/cli.md), [trust model](docs/security/threat-model.md) and this repository's [self-host policy](.altruforge/README.md).

## Prepare a local candidate

The separate local path requires an explicit task description and both local-run and model-use confirmations. It starts from the repository's pinned `HEAD`, leaves the source checkout untouched, and stops with an inspectable diff and local verification/review evidence. It does not claim a GitHub task, create a fork, push or publish.

```sh
./dist/altruforge run-local /path/to/repository TASK-ID \
  --task "Describe the selected task and its acceptance criteria" \
  --authorize-local --allow-model-use
```

Use `status RUN-ID` to inspect a saved candidate and `resume-local RUN-ID /path/to/repository --authorize-local --allow-model-use` to recover a paused local run. These local fixture-backed paths are not live-provider or release-route evidence; see the [CLI contract](spec/cli.md).

## Where we're going

Our [primary measure](docs/product/evaluation.md) is **accepted changes per active human hour**. We count the time people spend preparing, supervising, reviewing and repairing changes. More PRs alone do not count as progress.

| Planned phase | What it should make possible | Evidence to collect |
| --- | --- | --- |
| [01 · One developer](docs/plan/AF-01.md) | Check an existing diff without a model, then explicitly approve submission. | [A local rehearsal](docs/plan/AF-10.md) with successful, failed and interrupted runs |
| [02 · One machine](docs/plan/AF-11.md) | Approve a task graph, run independent workers and verify their combined result. | [One, two and five workers](docs/plan/AF-18.md) with limited review capacity |
| [03 · Multiple machines](docs/plan/AF-19.md) | Let teams and volunteers contribute from their own tools and recheck results centrally. | [Ten workers, then twenty](docs/plan/AF-23.md) with recovery and cost measurements |
| [04 · Optional platform](docs/plan/AF-24.md) | Add visibility, a GitHub App, opt-in project discovery and contribution credit. | [Repeat demand](https://github.com/Lephiziel/altruforge/issues/82) before investing in hosted features |

Read the [product decision](docs/adr/0006-distributed-development.md), [target architecture](docs/design/distributed-development.md) and [delivery plan](docs/roadmap.md).

## Status and limits

- **Linux amd64 source preview.** The [16 MVP tasks](https://github.com/Lephiziel/altruforge/issues/19) and [bounded readiness review](docs/release-readiness.md) are complete. There is no tagged [public release](docs/releases.md) yet. Windows, macOS and Linux arm64 are [experimental](docs/platforms.md).
- **Pilot evidence.** The [six-slot pilot](docs/evidence/MVP-15-linux-pilot-plan.md#results-addendum) produced one Draft PR in three Altruforge attempts. It did not establish a quality advantage over direct Codex or a reduction in review time.
- **Open question.** Will independent Go maintainers offer a second issue? [Join the pilot](https://github.com/Lephiziel/altruforge/issues/82) or [review the study design](docs/product/evaluation.md).

## Build with us

Choose an item from the [engineering backlog](docs/plan/README.md) or [tracker #86](https://github.com/Lephiziel/altruforge/issues/86). To prepare an agent assignment, use Python 3 from the repository root.

```sh
python3 scripts/plan.py ready
python3 scripts/plan.py brief AF-01
```

This prints a brief from local files. It never starts an agent or claims an issue. Check ownership and open PRs first. Follow the [assignment guide](docs/agents/START_HERE.md) and [contribution rules](CONTRIBUTING.md). All project content is in English.

[Architecture](docs/architecture.md) · [Draft specification](spec/README.md) · [Private security reporting](SECURITY.md) · [Code of conduct](CODE_OF_CONDUCT.md) · [Apache-2.0 license](LICENSE)

Copyright Altruforge contributors. Provider names describe compatibility. No endorsement is implied.
