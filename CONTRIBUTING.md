# Contributing to Altruforge

The Linux amd64 MVP is complete. Start with the [local demo](README.md#try-it-locally), the [pilot](docs/pilot.md) or an [open issue](https://github.com/Lephiziel/altruforge/issues). See the [roadmap](docs/roadmap.md) for priorities and the [development guide](docs/development.md) for local checks.

## Choose work

Read [AGENTS.md](AGENTS.md), [START_HERE](docs/agents/START_HERE.md) and the [engineering backlog](docs/plan/README.md). Check existing issues and pull requests before starting. State which task you are taking and keep its scope small enough to review.

```sh
python3 scripts/plan.py ready
python3 scripts/plan.py brief AF-01
```

Replace the example ID with a ready assignment. Check the linked dependencies and any active owner. The [implementation form](https://github.com/Lephiziel/altruforge/issues/new?template=implementation_task.yml) is for new work. Only a maintainer can opt a task into the runtime queue.

Dependencies are requirements, not suggestions. If a prerequisite has no accepted evidence, identify that gap rather than building on an assumed result.

## Local documentation checks

Install the pinned documentation tools in an isolated tooling environment, not as application dependencies:

```sh
npx --yes markdownlint-cli2@0.23.2 "**/*.md"
python -m pip install -r .github/requirements-docs.txt
check-jsonschema --check-metaschema spec/schemas/*.schema.json
check-jsonschema --schemafile spec/schemas/project.schema.json examples/project.yaml .altruforge/project.yaml
check-jsonschema --schemafile spec/schemas/run-report.schema.json examples/run-report*.json
check-jsonschema --schemafile spec/schemas/event.schema.json examples/event.json
check-jsonschema --schemafile spec/schemas/task-lease.schema.json examples/task-lease.json
```

Run `python3 -m unittest discover -s scripts -p 'test_*.py'` for planning and probe tests. The documentation workflow also checks Markdown and the draft contracts.

For Go changes use the pinned toolchain and [development guide](docs/development.md). Run focused tests, `go test ./...`, `go vet ./...`, `go test -race ./...` and the relevant platform or integration checks. Record any unavailable surface explicitly.

## Pull requests

Use a short branch name such as `docs/<topic>`, `feat/<topic>` or `fix/<topic>`. Describe the concrete problem, resulting behavior and validation. Link the relevant GitHub issue and any applicable MVP evidence.

Use concise commit messages such as `docs: define coordinator lease contract` or `feat: persist run checkpoints`. Publishing a [tagged release](docs/releases.md) is a separate maintainer action.

Every change must preserve the language policy: English only. Update affected prose, schemas, examples, and acceptance criteria together.

## AI-assisted work

AI assistance is welcome. The submitter remains responsible for understanding the change, meeting the task, preserving licensing obligations, and reporting actual verification. Describe material agent assistance in the PR template.

Never submit raw credentials, session exports, private reasoning, or copied code whose provenance and license you cannot establish. An agent's positive verdict does not replace executable checks or maintainer review.

## Architectural changes

Use [the ADR template](docs/adr/template.md) for changes to the runtime, trust boundary, coordinator, protocol, storage, or public compatibility. Routine implementation details do not require an ADR.

## Licensing and conduct

Contributions are accepted under [Apache-2.0](LICENSE). Submit work you have the right to contribute; disclose relevant third-party notices. No separate CLA is required at this stage.

Follow the [Code of Conduct](CODE_OF_CONDUCT.md). For vulnerabilities, use [SECURITY.md](SECURITY.md), not a public exploit report.
