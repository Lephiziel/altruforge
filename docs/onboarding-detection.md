# Local onboarding detection

`altruforge init --detect --path PROJECT` is a read-only proposal for Go projects.
It inspects only root-level `go.mod` and `go.work` metadata (each capped at 1 MiB),
reports those source paths, and lists decisions it cannot make. It does not scan
arbitrary files to derive commands or path policy. Workflow YAML, README files,
and contributor instructions are untrusted repository text: detection does not
read or execute them.

## Supported flag combinations

| Invocation | Output/effect |
| --- | --- |
| `init [--path ...] [--repository ...] [--default-branch ...] [--coordinator]` | Existing explicit, human-readable generation flow |
| `init --detect [--path ...]` | Human-readable, read-only proposal |
| `init --detect --json [--path ...]` | Versioned JSON proposal (`schema_version: "0.1"`), read-only |
| `init --detect --write [--coordinator] ...` | Human-readable proposal, then explicit disabled configuration generation |

`--json` without `--detect`, `--json` with `--write`, `--write` without
`--detect`, and `--coordinator` with `--detect` but without `--write` are
rejected before repository inspection or filesystem changes.

The default inspection creates no files. To create the standard starter config
after inspecting the proposal, explicitly run:

```sh
altruforge init --detect --write \
  --path . --repository OWNER/REPO --default-branch BRANCH
```

This uses the existing starter template, not commands copied from repository
text. The manifest is disabled, auto-merge remains forbidden, and the reviewed
coordinator pins are retained if `--coordinator` is separately requested.
Generation refuses existing targets; it is not an update operation. The
original explicit `altruforge init` flow remains available without `--detect`.

Before activation, a maintainer must:

1. Review the repository identity and default branch.
2. Set required/excluded task labels and capacity intentionally.
3. Review allowed and denied paths, ensuring secrets, policy and workflow files
   remain protected.
4. Choose approved argument-array checks, image digest/platform, resources, and
   network access based on the project's own trusted review—not CI YAML.
5. Validate the generated file with `altruforge validate --path PROJECT` and
   `check-jsonschema --schemafile spec/schemas/project.schema.json .altruforge/project.yaml`.
6. Review any coordinator workflow and immutable integration pins separately.
7. Only then change `enabled: false` to `enabled: true` in a reviewed commit and
   configure GitHub workflow permissions/branch protections using the
   coordinator guide. Detection never activates a project or changes GitHub.
