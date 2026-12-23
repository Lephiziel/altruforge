# Pilot one Go issue

Start with a public Go CLI or library with working tests and a reproducible bug. Confirm that the maintainer explicitly allows agents to open Draft PRs from contributor forks. Some projects allow AI assistance but require a human to review the change before submission. Skip those projects for this workflow. Pair one maintainer with one Linux amd64 contributor. Agree on the issue, allowed changes, usage limits and what the maintainer wants to review. Use [the local demo](../README.md#try-it-locally) first.

## Maintainer setup

1. Build the [source preview](../README.md#try-it-locally). To use the CLI from another checkout, install it in a user-owned directory.

   ```sh
   mkdir -p "$HOME/.local/bin"
   install -m 755 ./dist/altruforge "$HOME/.local/bin/altruforge"
   export PATH="$HOME/.local/bin:$PATH"
   ```

2. In a clean branch of the **target** project, substitute its actual repository and default branch. For an existing integration, inspect the files and skip generation.

   ```sh
   altruforge init --repository OWNER/REPO --default-branch main --coordinator
   altruforge validate --path . --json
   ```

   Expect a valid, disabled project. Review `.altruforge/instructions.md`, `.altruforge/project.yaml` and `.github/workflows/altruforge-coordinator.yml`. Validation checks structure. It cannot confirm that Actions, remote permissions or Docker checks will work.

3. Narrow [the manifest](../spec/project-manifest.md) to the paths for this task, including its tests. The generated list may exclude your package. Review all network hosts and the image. Keep the required checks and independent review. Confirm that they work with the declared execution restrictions before enabling contributions. If they cannot run, leave the project disabled and record the blocker.
4. For this pilot, set both `tasks.max_active_leases` and `tasks.max_open_pull_requests` to `1`. Set `limits.max_attempts` to `1` and `limits.max_duration_seconds` to at most `1800`. Keep `draft: true` and `auto_merge: false`. Set `tasks.selection` to `oldest_first` for deterministic selection from a single-issue queue. Review any existing issues that match the labels.
5. Follow [GitHub coordinator setup](coordinator-github.md). Check both immutable pins, trusted Actions permissions and protection for `altruforge/leases` against deletion or force pushes. Review the caller on the default branch. Only after these checks, set `enabled: true`, validate again and merge the policy through normal review. Keep other work out of the eligible queue.

## One good first issue

Give the contributor a reproducible behavior and a narrow file boundary. For example, a project that already has an integer parser might use this issue body.

```markdown
ParseCount currently accepts negative values. Reproduce with ParseCount("-1").
Limit the fix and tests to internal/count/. Keep the exported signature unchanged.

## Acceptance Criteria

- ParseCount("-1") returns an error.
- ParseCount("0") and ParseCount("12") still return 0 and 12 without errors.
- Add a regression test that fails on the original code and passes with the fix.
- go test ./... and go vet ./... pass.
```

The example is fictional. Add the configured label (by default `agent-ready`) only after the actual project and contributor are ready. The heading and list matter. The [selector](task-selection.md) skips ambiguous issues and tasks with conflicting reservations or open harness PRs. Keep security reports and design decisions out of this queue.

## Contributor run

Use Git, GitHub CLI, Docker Engine and **Codex CLI 0.171.0** with the active `workspace-only` profile on the [documented Linux amd64 route](platforms.md). Use your own `gh auth login` and `codex login` sessions. Review the project's pinned instructions, check commands and outbound network policy. A passing `doctor` check alone cannot certify host isolation. Never exchange credentials.

```sh
altruforge doctor --json
```

Resolve failed prerequisites before continuing. The next command can use your model quota and make public GitHub changes. The attempt cap limits implementation attempts. Selection and independent review may also use the model. A time cap cannot guarantee a token cost.

```sh
altruforge run OWNER/REPO --max-duration=30m --max-attempts=1
```

## Read the result

Run `altruforge status --json` to find the run ID and handoff. Use `altruforge stop RUN_ID` for a live run. Resume a paused run explicitly with `altruforge resume RUN_ID` after addressing its cause.

| Exit | Next action |
| --- | --- |
| 0 | Match the Draft PR to the recorded commit. Check the diff and upstream CI before deciding. |
| 2 or 4 | Inspect arguments, policy and the reported prerequisite or capability failure. |
| 3 | Inspect the labels, acceptance heading, active claims and existing PRs. |
| 5 | Read the failed step. If publication is uncertain, reconcile the [run and task markers](coordinator-github.md) before retrying. |
| 6 or 130 | Inspect the paused or cancelled state. Only paused runs can resume. |

## Record the outcome

For [pilot #82](https://github.com/Lephiziel/altruforge/issues/82), count the issue once from admission, including failed attempts. Measure the maintainer's active time separately from wall time. Use `unknown` for missing observations. With permission, share a short summary in the tracker.

```text
Public project and issue, or anonymous project ID
Setup minutes (once per project) / issue preparation minutes
First blocker or Draft PR link / local checks / upstream CI
Active review minutes / maintainer repair minutes / contributor interventions
Maintainer decision and reason / merged, closed or still open
Second eligible issue within 14 days of first outcome (link or none)
```

Omit raw logs, tokens, private paths and account details. Report security issues [privately](../SECURITY.md). Remove the eligibility label from unfinished work before ending a pilot. Reconcile outstanding leases and PRs, then disable the manifest through a reviewed change if the project wants to stop.
