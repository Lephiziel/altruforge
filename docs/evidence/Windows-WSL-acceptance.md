# Controlled native Windows and WSL2 acceptance

## Scope and current status

This route is experimental. The maintainer supplied a Windows 11 QEMU/KVM
stand with nested virtualization, runner `WINDOWS` (`self-hosted`, `Windows`,
`X64`), native Go 1.27.3 and Git 2.56.1, and WSL2 distribution `altruforge`
with Docker Engine 29.1.3. These are supplied environment facts; the workflow
report records independently observed versions and outcomes.

No Windows live release gate is completed by adding this workflow. The first
request is **preflight**, which starts no model turn and publishes no PR.
A green build or preflight is not task-to-Draft-PR evidence. A live handoff
still needs independent inspection of the resulting Draft PR, immutable result,
required checks, coordinator publication record, lease release, and duplicate
count. Existing Linux-first release scope and macOS deferral remain in effect.

## Trusted execution and accounts

- The workflow has no `pull_request`, `pull_request_target`, `workflow_run`, or
  issue-comment trigger. Only the maintainer's protected `main` request or a
  maintainer manual dispatch on protected `main` may allocate this runner.
- Both jobs check the fixed repository, protected branch, event, actor, and
  rerun actor. A hosted job validates the request before Windows allocation.
  The Windows job checks the exact runner name before checkout.
- Checkout uses the immutable event SHA with persisted credentials disabled.
  Actions are pinned to full commit SHAs. The workflow token has `contents: read`.
- The separate `.github/windows-acceptance-request.json` file opts in to a
  run. Normal source pushes and third-party PR changes do not request one.
  Request changes must pass the existing protected-main review and CI rules.
- A persistent runner on a public repository also needs repository-wide
  approval for **all external contributors**. The supervisor reads this setting
  through the operator's GitHub CLI, tightens a weaker policy when authorized
  access is available, and verifies the result. If it cannot establish that
  setting, live execution stays blocked. Never approve an untrusted workflow
  that can target the runner; workflow-local guards cannot constrain another
  malicious workflow introduced by an approved fork PR.
- GitHub and Codex use their supported sign-in stores under the runner's
  Windows identity. The supervisor does not read, copy, upload, or share account
  files. Workflow bot-token environment overrides are removed from its children.
  ChatGPT sign-in is checked without publishing account output; API-key
  billing is not authorized. The GitHub CLI configuration path is frozen before
  isolating Altruforge state through `XDG_CONFIG_HOME`, without copying files.
- Official GitHub CLI 2.108.0 and complete Codex 0.171.0 Windows archives are
  downloaded with fixed SHA-256 values in `scripts/windows-acceptance.ps1`.
  The complete Codex package layout and sandbox companions are preserved.
  Existing account stores and provider configuration are not overwritten.
  If no Codex configuration exists, bootstrap creates the documented strict
  `workspace-only` profile with MXC. Sandbox probes use the same configured
  Windows mode as the actual app-server, without a test-only mode override.

The repository-wide approval API is documented in
[GitHub Actions permissions](https://docs.github.com/en/rest/actions/permissions#get-fork-pr-contributor-approval-permissions-for-a-repository).
This setting does not make arbitrary approved third-party workflows safe.

## Native controller to WSL2 Docker

Build the Windows companion from a trusted checkout:

```powershell
go build -o "$privateBin\altruforge.exe" ./cmd/altruforge
go build -o "$privateBin\docker.exe" ./cmd/altruforge-docker-wsl
$env:PATH = "$privateBin;$env:PATH"
& "$privateBin\altruforge.exe" doctor --json
```

The job uses its own private binary directory. It does not replace a global
Docker CLI or require Docker Desktop. The companion forwards standard streams
and exit status through `wsl.exe -d altruforge -u root --cd / --exec env -i`
to the guest Docker CLI, using `unix:///var/run/docker.sock`. It exposes no
Docker TCP listener and mounts no daemon socket in a worker. Bind paths for
Altruforge's `docker container create` calls map canonical drive-letter paths
to the default WSL `/mnt/<drive>` automount. UNC paths, relative drive paths,
parent traversal, missing and duplicate sources are rejected. The narrow
controller option parser stops before the image's command arguments.

The process job uses kill-on-close semantics. Actual container cancellation
and cleanup must pass the executor integration; creating a Windows job object
alone is not proof of guest-process or worker cleanup. Custom WSL automount
roots and Docker Desktop are outside this stand's qualified route.

## Reproduction and bounded live request

1. Merge an explicit preflight request on protected `main`, or manually dispatch
   `Controlled Windows acceptance` on protected `main` as `Lephiziel`.
2. Inspect the uploaded `windows-acceptance-<request-id>-<attempt>` artifact.
   `report.json` identifies the exact SHA, Actions run, Windows runner, versions,
   command arguments, exit codes, timeouts, output digests, doctor capabilities,
   and blockers. A failed prerequisite makes the job fail and remains visible.
3. Preflight captures Docker versions four times through native Go subprocesses,
   runs native application/process tests and vet, and runs the real Docker
   executor integration with Unicode/spaced temporary paths. Regression
   fixtures remain identified as fixtures, not real provider or forge outcomes.
4. With authenticated accounts and the strict `workspace-only` profile ready,
   local Codex sandbox probes verify a successful workspace command, blocked
   direct/child access to a synthetic host canary, and blocked WSL access to
   that canary. A positive unsandboxed WSL control first proves the synthetic
   file is present and readable. No credential file is probed, no model turn
   is used, and unclassified failures do not count as isolation success.
5. Resolve actual blockers through supported Windows account sign-in and
   sandbox setup under the runner identity. Do not copy Linux account files,
   disable isolation, change VM features, or reboot to manufacture a pass.
6. Prepare one eligible `agent-ready` issue in the designated disposable
   `SkinyFlash/test` repository. Preserve historical fixture PR evidence and
   ensure the trusted coordinator's open-PR/lease limits permit a new run.
7. Submit a new protected-main request with a unique ID, `phase: live`, and
   the preselected positive `expected_issue`. The repository is fixed, the
   duration is at most 1200 seconds, and implementation attempts equal one.
   Discovery is checked for exactly that single labelled open issue first.
   An exclusive persistent receipt consumes a live request before a model turn;
   rerunning a spent identity cannot spend the provider budget again.
8. The native CLI runs without TTY and must exit 0 with `awaiting_review`.
   The supervisor then reads persisted status. This produces a handoff for
   independent review, not automatic platform certification or release.

The native CLI's project budget combines with contributor limits using the
stricter bound. An external supervisor adds two minutes for bounded teardown;
there are no automatic live retries. If a timeout or crash leaves a durable
run, inspect it and use the CLI's explicit `stop`/`resume` protocol before a
new live request. Do not delete controller state or a spent receipt to retry.

## Public evidence and outstanding acceptance

Only the public `report.json` is uploaded. Private SQLite/controller state,
provider thread references, account files, full provider output, SSH material,
and arbitrary runner directories are excluded. Captures are bounded and hashed;
known credential formats and private host paths are redacted. Account and
provider commands expose only selected booleans or structured handoff fields.
Incremental reports survive a later failed step where possible.

The following observations are required before promoting this Windows route:

- Actual native Windows build, CLI contract, process cancellation/recovery,
  Unicode/spaced paths, and WSL executor integration.
- Actual credential-boundary enforcement with WSL enabled, supported provider
  authentication and interruption/recovery; previous WSL-disabled MXC evidence
  does not certify this new composition.
- A real bounded task-to-Draft-PR cycle with independent forge/coordinator
  reconciliation and no duplicate publication, plus required failure scenarios.
- Maintainer review of the actual result and explicit platform qualification.

The existing hosted-Windows Docker timeout in issue #42 remains separate.
Passing this self-hosted stand does not establish that hosted runners work.
No quality benchmark, macOS qualification, complete MVP-15 acceptance, or
public release is implied by a README-marker fixture or a Windows preflight.

## Observed stand attempt 1

- Source: `9bf86c2ee3851045b65763d8081e6c5728e1d11b` (PR #52 squash).
- Actions run: [50447073828](https://github.com/Lephiziel/altruforge/actions/runs/50447073828).
- The hosted authorization job passed. The Windows job was allocated to actual
  runner `WINDOWS`, runner version `2.338.2`, machine name `WINDOWS`.
- The first local PowerShell step failed because this fresh host disallows
  script files under its inherited execution policy. Checkout, tool bootstrap,
  native builds, Docker tests, provider probes, and live publication did not run.
- The follow-up sets `RemoteSigned` on the individual noninteractive PowerShell
  process. It changes no machine or user execution-policy setting and retains
  the protected-main/maintainer guards and immutable checkout.
- A new preflight identity requests a measured retry. No release gate passed
  during this failed attempt, and no model turn or test contribution was made.

The Windows application CI for follow-up revision
`952047c66dab34c1d1a4e290b6c2d6d8a28a7094` also failed in
`TestConvertedCheckoutKeepsReportDigestBoundToCandidateTree` during Git
reinspection. That LF/CRLF content fixture assigned the entire verification
only one second. The follow-up gives this non-deadline fixture a bounded ten
seconds for repeated native Git startup; all content, immutable candidate,
report binding, and rejection assertions are retained. This CI observation is
separate from stand execution and does not qualify a live scenario.
