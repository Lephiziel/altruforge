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
  <a href="docs/tasks/MVP-02.md"><img alt="Stage: bootstrap PR validated" src="https://img.shields.io/badge/stage-bootstrap_PR_validated-3F3F46?style=flat-square"></a>
  <a href="docs/platforms.md"><img alt="First release target: Linux amd64" src="https://img.shields.io/badge/first_release-Linux_amd64-3F3F46?style=flat-square"></a>
  <a href="spec/README.md"><img alt="Specification: draft 0.1" src="https://img.shields.io/badge/spec-draft_0.1-3F3F46?style=flat-square"></a>
</p>

<p align="center">
  <a href="#the-idea">The idea</a> ·
  <a href="#how-it-will-work">How it works</a> ·
  <a href="#build-the-first-mvp">Build the MVP</a> ·
  <a href="docs/README.md">Documentation</a> ·
  <a href="CONTRIBUTING.md">Contribute</a>
</p>

## The idea

People already pay for capable coding agents. Open-source maintainers already know what their projects need. Altruforge connects the two through project-owned rules, bounded execution, and reviewable pull requests.

A contributor supplies their supported AI tool and GitHub account. The maintainer defines eligible work, change boundaries, and acceptance checks. Altruforge selects a task, explains what it will do, carries out the work, and hands the result to the maintainer.

**Current status:** MVP implementation is in progress and is not a released contributor harness. The repository includes durable run storage, task/workspace/agent/executor/verification/orchestration/publication libraries, onboarding commands, and composed `run`/`resume`/`stop` commands. A live Linux task-to-Draft-PR handoff and deterministic lifecycle process fixtures are recorded in [MVP-13 handoff](docs/tasks/MVP-13.md); the first runtime release targets documented Linux amd64 under [ADR 0005](docs/adr/0005-linux-amd64-first-release.md). Windows, macOS, and Linux arm64 remain experimental; their unavailable live hosts do not block Linux MVP-15 acceptance. Linux contribution-quality and remaining release validation are still required. Package automation is present, but no release download is available until the readiness gate passes; see [package and installation status](docs/releases.md). `doctor` does not certify the complete isolation or host capability boundary. See [the CLI contract](spec/cli.md), [MVP-13 handoff](docs/tasks/MVP-13.md), and [platform evidence](docs/platforms.md).

### Try the bootstrap

With Go 1.27.3 and the pinned dependencies available:

```sh
go mod download
go run ./cmd/altruforge --help
go test ./...
go build ./cmd/altruforge
```

These developer commands build and test the current Go reference implementation; they do not imply every public CLI operation or host platform is ready. `altruforge --help` lists actual commands and unavailable run operations fail explicitly. See [development guidance](docs/development.md) and task handoffs for validation evidence and limitations.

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

## Build the first MVP

[Track the first MVP](https://github.com/Lephiziel/altruforge/issues/19).

Start with [the agent entry point](AGENTS.md), then [the implementation guide](docs/agents/START_HERE.md). The [backlog](docs/tasks/README.md) defines dependencies, acceptance criteria, and evidence for every work package.

| Milestone | Deliverable |
| --- | --- |
| **M0 — prove the boundary** | Supported Codex sign-in, isolation, cancellation, and recovery evidence on the first Linux amd64 release route; qualify experimental targets separately. |
| **M1 — make a reliable local run** | Project validation, persistent state, GitHub workspaces, a Codex adapter, and an executor. |
| **M2 — coordinate and contribute** | Task leases, bounded orchestration, independent verification, and an idempotent Draft PR handoff. |
| **M3 — validate the public MVP** | Linux amd64 end-to-end and contribution-quality evidence, usable onboarding, and honest release artifacts. |

**MVP scope:** GitHub, one fully supported Codex adapter, local execution, repository-owned configuration, and the documented Linux amd64 host route for the first release. Windows/macOS and Linux arm64 remain experimental targets. The initial build environment targets Linux-compatible projects.

A shared project hub, additional agent backends, native macOS/Windows build environments, and automatic responses to review feedback are later extensions. See [scope and non-goals](docs/product/mvp.md).

## Project-owned configuration

The draft [project manifest](spec/project-manifest.md) lives in `.altruforge/project.yaml`. It specifies task eligibility, allowed paths, checks, and run limits. The [example](examples/project.yaml) is a contract fixture, not an installation command.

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
