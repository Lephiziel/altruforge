<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/hero-dark.svg">
    <img src="assets/hero-light.svg" alt="Altruforge — put your AI capacity to work for open source" width="100%">
  </picture>
</p>

<p align="center">
  <strong>Contribute your AI capacity to the projects you care about.</strong><br>
  A maintainer-governed harness for autonomous open-source contributions.
</p>

<p align="center">
  <a href="https://github.com/Lephiziel/altruforge/actions/workflows/documentation.yml"><img alt="Documentation checks" src="https://img.shields.io/github/actions/workflow/status/Lephiziel/altruforge/documentation.yml?branch=main&amp;label=docs&amp;style=flat-square"></a>
  <a href="LICENSE"><img alt="License: Apache 2.0" src="https://img.shields.io/badge/license-Apache_2.0-18181B?style=flat-square"></a>
  <a href="docs/tasks/MVP-16.md"><img alt="Stage: onboarding candidate, release gated" src="https://img.shields.io/badge/stage-onboarding_candidate%2Frelease_gated-3F3F46?style=flat-square"></a>
  <a href="docs/platforms.md"><img alt="First release target: Linux amd64" src="https://img.shields.io/badge/first_release-Linux_amd64-3F3F46?style=flat-square"></a>
  <a href="spec/README.md"><img alt="Specification: draft 0.1" src="https://img.shields.io/badge/spec-draft_0.1-3F3F46?style=flat-square"></a>
</p>

<p align="center">
  <a href="#the-idea">The idea</a> ·
  <a href="#how-it-will-work">How it works</a> ·
  <a href="#install-and-onboard">Install and onboard</a> ·
  <a href="docs/README.md">Documentation</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

## The idea

People already pay for capable coding agents. Open-source maintainers already know what their projects need. Altruforge connects the two through project-owned rules, bounded execution, and reviewable pull requests.

A contributor supplies their supported AI tool and GitHub account. The maintainer defines eligible work, change boundaries, and acceptance checks. Altruforge selects a task, explains what it will do, carries out the work, and hands the result to the maintainer.

**Current status:** The Go reference CLI, project validation, coordinator, durable runs, execution, verification, and Draft-PR handoff are implemented. Linux amd64 is the only first-release route; a live Linux task-to-Draft-PR run and lifecycle evidence are recorded, and MVP-15 was accepted with explicit unknowns. This branch adds reproducible, disabled-by-default onboarding. No public release exists and the runtime release gate is still open. Windows, macOS, and Linux arm64 are experimental. A package CI artifact is not a public release or a full runtime qualification. See [MVP-16 candidate evidence](docs/evidence/MVP-16-onboarding-release-candidate.md), [release readiness](docs/release-readiness.md), and [platform evidence](docs/platforms.md). `doctor` checks prerequisites/auth but does not certify complete host isolation.

## Install and onboard

There are no public download URLs. For a reproducible source build, use Go
`1.27.3` (the committed CI toolchain), clone this repository, and build the
current checkout:

```sh
git clone https://github.com/Lephiziel/altruforge.git
cd altruforge
git fetch origin implementation/mvp-16-onboarding
git checkout 3ab92c6aa539424f5b3155783e3603c513844615
CGO_ENABLED=0 go build -trimpath -buildvcs=false -o ./altruforge ./cmd/altruforge
./altruforge --help
```

The SHA above is the MVP-16 implementation candidate, not a public release or
download. The generated coordinator separately pins the reusable integration
to the reviewed source revision recorded in
[its evidence record](docs/evidence/MVP-16-onboarding-release-candidate.md).
For source use, install Git, Docker Engine, GitHub CLI, and Codex CLI `0.171.0`.
Sign in only through `gh auth login` and `codex login`; no browser-session
extraction or API billing fallback is supported. Run `altruforge doctor --json`
before a contribution run. The tested Linux run used Arch Linux x86_64,
Go `1.27.5`, Git `2.56.1`, GitHub CLI `2.108.0`, Codex CLI `0.171.0`, and
Docker Engine `29.10.2`; this is not evidence for every Linux distribution.

From a project root, generate local files without enabling the project:

```sh
altruforge init --repository OWNER/REPO --default-branch BRANCH --coordinator
altruforge validate --path .
```

The command does not contact GitHub, start Docker, sign in, or invoke a model.
Review/edit `.altruforge/project.yaml` to choose required/excluded labels,
protected paths, checks, executor image/platform/network/resources, lease and PR
capacity, and run budgets. The generated caller workflow uses matching immutable
pins; review it and configure GitHub Actions permissions and
`altruforge/leases` branch protection separately. Keep `enabled: false` until
all checks and settings are reviewed. Only then may a maintainer separately
change it to `true`. A run still requires an explicit
`altruforge run OWNER/REPO --max-duration=30m --max-attempts=1`.

Use `--json` for machine-readable non-TTY operation. Common results: exit `0`
completed/handed off, `3` no eligible task, `4` missing dependency/auth/
capability, `5` execution/verification/publication failure, `6` recoverable
pause, and `130` cancellation. Inspect with `status --json`; `stop` requests
termination; `resume RUN_ID` explicitly resumes a paused run. Ambiguous
publication must be reconciled with coordinator markers before retrying.
Maintainers review the Draft PR, required upstream CI, and changes before any
merge. Independent/model review is not a substitute for checks or maintainer
judgment. See [onboarding](docs/coordinator-github.md),
[releases](docs/releases.md), and [the CLI contract](spec/cli.md).

## How it will work

1. **Connect** your GitHub account and a supported coding tool through its supported sign-in flow.
2. **Choose** a repository that has opted in with `.altruforge/`.
3. **Start** a run with a time and retry budget. Altruforge chooses eligible work and tells you what it selected.
4. **Review the result:** a Draft PR, a verification report, and a clear account of what finished or stopped.
5. **The maintainer decides** what to merge.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/workflow-dark.svg">
  <img src="assets/workflow-light.svg" alt="Planned workflow: select an eligible task, implement it, verify it, and hand off a Draft PR; failed checks lead to bounded repair or a stopped report." width="100%">
</picture>

### What makes the contribution useful

| For maintainers | For contributors |
| --- | --- |
| Work starts from an explicitly eligible task queue. | Choose a project and start a bounded run. |
| Repository rules define the permitted scope. | Keep control of your account and usage. |
| Required checks run outside the model's judgment. | See the selected task, progress, and final result. |
| Verified commit references accompany each handoff. | Support a project without managing each coding step. |

A successful local run does not certify correctness. Project CI and human review remain authoritative. A badge or an agent's own report cannot replace them.

## Project-owned configuration

The [project manifest](spec/project-manifest.md) specifies task eligibility,
allowed paths, checks, and run limits. `init` is the documented generator;
[`examples/project.yaml`](examples/project.yaml) remains a contract fixture.
Altruforge's own manifest is disabled and has no eligible issues; see
[`.altruforge/README.md`](.altruforge/README.md).

The specification is published independently from the Go reference implementation so other tools can eventually implement it.

## Architecture

The reference CLI uses **Go** and **Cobra**. MVP-04 implements a local **SQLite** store for durable run state, events, checkpoints, and side-effect intent; MVP-13 composes these with the task, agent, executor, verification, orchestration, and publication adapters, with a recorded Linux live task-to-Draft-PR handoff and remaining Linux release validation. Other host/architecture qualification remains separate. Distributed task ownership belongs to a coordinator. Execution, verification, and publication have separate responsibilities.

Read [the architecture](docs/architecture.md), [the stack decision](docs/adr/0001-reference-runtime.md), and [the trust model](docs/security/threat-model.md).

## Contributing

Documentation review, protocol review, and bounded implementation work are welcome. Pick an unblocked [MVP task](docs/tasks/README.md), read its acceptance criteria, and follow [CONTRIBUTING.md](CONTRIBUTING.md).

All project content is written in English. AI-assisted contributions follow the same review and evidence requirements as other contributions.

[Report a bug](https://github.com/Lephiziel/altruforge/issues/new/choose) ·
[Propose a design](https://github.com/Lephiziel/altruforge/issues/new/choose) ·
[Security reporting](SECURITY.md)

## License

[Apache-2.0](LICENSE). Copyright Altruforge contributors. Provider names describe intended compatibility; no provider endorsement is implied.
