# Controlled native Windows and WSL2 acceptance

## Scope and current status

This route is experimental. The maintainer supplied a Windows 11 QEMU/KVM
stand with nested virtualization, runner `WINDOWS-ALTRUFORGE` (`self-hosted`, `Windows`,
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
4. With the strict `workspace-only` profile configured,
   local Codex sandbox probes verify a successful workspace command, blocked
   direct/child access to a synthetic host canary, and blocked WSL/Docker delegation access to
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

## Observed stand attempt 2

- Source: `6245001e874200751e9e9bb940c155ba2a1b238a` (PR #53 squash).
- Actions run: [50448292884](https://github.com/Lephiziel/altruforge/actions/runs/50448292884).
- Original public [report](windows/stand-preflight-02.json), preserved byte for
  byte from artifact `17293667268`. ZIP SHA-256:
  `ab55e29cf291a5901c707e523ce28716cfcde970dc31037b5897492829f82776`;
  report SHA-256:
  `5b331adff537b3c937de9adcb710d360b2eddebac267c3854d33b1fa96ff7281`.
- Observed Windows `10.0.26300.9974`, Go `1.27.3 windows/amd64`,
  Git `2.56.1.windows.1`, GitHub CLI `2.108.0`, Codex CLI `0.171.0`,
  WSL `3.0.5.0`, Linux kernel `6.18.58.1-1`, and Docker client/server `29.1.3`.
  The WSL version command emits UTF-16LE; the original report retains those
  raw captured bytes in its JSON string rather than altering the evidence.
- The process-scoped PowerShell setting, immutable checkout, verified tool
  downloads, and all three native executable builds passed on `WINDOWS`.
- Four native Go-captured Docker version calls returned exit 0. The first
  cold call took approximately 15 seconds; subsequent calls were below one
  second. This proves basic local transport, not the full executor lifecycle.
- The native application suite failed in the deterministic crash-recovery
  fixture while cloning its local source repository. The CLI returned redacted
  `preparation_failed` / `network_failure`; no real forge/provider request was
  made by that fixture. Other packages, including the LF/CRLF regression,
  passed. The old supervisor then stopped before vet, live Docker executor
  integration, account/profile checks, and sandbox boundary probes.
- The supervisor itself nested every test below its already deep private
  controller directory. The long crash-recovery test name plus the run workspace
  and Git object suffix can exceed Windows' default 260-character path limit.
  The final fix uses a short, uniquely owned OS-temp root containing Unicode
  and a space; all original tests and assertions are retained.
- An unmerged diagnostic branch reproduced `Filename too long` with real
  Windows Git and showed that local/per-command Git configuration alone did
  not make all object operations work in that extreme layout. That unfinished
  runtime change and its added long-path gate are excluded from this task.
  Paths above Git for Windows' default limits remain unqualified; this is not
  evidence of general long-path support.
- The follow-up supervisor records independent failed checks and continues
  vet, executor, authentication and local boundary observations. Any blocker
  still prevents a live model turn and makes the overall acceptance job fail.
- Local sandbox probes are independent of sign-in. Direct/child/WSL and Docker
  delegation probes use only a synthetic single host file, with positive host
  controls. Docker containers have no network, a read-only root, dropped
  capabilities and bounded resources; cleanup verifies their unique ownership.
  Actual account files are never mounted or opened by a probe.

No Windows release gate was closed in this attempt. Task-to-Draft-PR did not
run; no test contribution or provider model turn occurred.

The diagnostic PR revisions `68a7bf07d9c05a17a5a50852b3bd92a273900212`,
`ef6c243b17d1d68791ed2ebf192503518bcedc66`, and
`eda76a215e62923a332cb24a4aa7d7d1b15d8554` remain in its history. They
record controlled long-path failures on hosted Windows, not completed stand
qualification. The final implementation restores the existing runtime Git
behavior and bounds the test harness path depth instead. Windows path-space
and non-ASCII acceptance assertions are preserved.

## Observed stand attempt 3

- Source: `2149c5c71eff1f886b2066e13e1e7078bcac4843` (PR #54 squash).
- Actions run: [50452081568](https://github.com/Lephiziel/altruforge/actions/runs/50452081568).
- Original [report](windows/stand-preflight-03.json), artifact `17294669250`.
  ZIP SHA-256:
  `c592cf374c64f58b5aabe4825cf692a2b6145c791493bc0c06fc69ae1bc9fefa`;
  report SHA-256:
  `b98b6a0a9b61ab4e3cbc882af04a980b967f0d1495efd7e58e76797ba95cfb69`.
- Native controller/companion builds and all four captured Docker calls passed.
- **Real native Windows-to-WSL executor integration passed**, exit 0,
  `TestDockerIntegrationRunAndCancellation` in 69.42 seconds. Its actual worker
  checks include pinned image/resource validation, controlled allowlisted and
  denied egress/DNS, timeout cancellation and owned-container removal. This is
  live Docker evidence, independent of fake provider/forge lifecycle fixtures.
- Native vet passed. The application suite still failed only in the controlled
  crash-recovery fixture: its full test-name prefix plus the workspace/run ID
  and Git branch/run ID made the ref lock filename exceed the Windows limit.
  The controlled Git diagnostic now explicitly reports `Filename too long`.
  The follow-up gives this fixture a short owned prefix and retains its full
  selected-task, claim, budget and recovery assertions.
- GitHub and Codex CLI versions were available, but neither operator account
  was signed in. ChatGPT sign-in and the active authenticated provider profile
  were not established. The repository-wide external-workflow approval setting
  could not be verified through the unsigned-in operator CLI.
- The synthetic host canary's direct WSL positive control passed. The configured
  Codex sandbox PowerShell startup baseline exited `0xC0000142`; no filesystem,
  WSL delegation or Docker delegation denial is claimed from that failure.
- The follow-up confines the Unicode/spaced TEMP override to regression and
  executor commands, restores the stand environment for provider/doctor calls,
  and adds unsandboxed PowerShell and sandboxed cmd startup diagnostics. These
  compare actual startup behavior without a model turn, credential reads,
  weaker permissions, backend fallback, VM feature changes or a reboot.

The native Docker route has actual passing executor evidence. Complete native
Windows CLI lifecycle, provider boundary, authenticated task-to-Draft-PR and
repository-wide runner approval remain incomplete. No release gate is closed.

The Windows application CI for PR #55 revision
`eae8aedde7232b9010584c9d7b0fae35faa11e92` hit a pre-existing timing issue
in `TestVerifierDeadlineRacePersistsFailedState`: its one-second fixture
budget expired during admission, so it never reached the verifier whose
post-deadline success result the test intends to reject. The fixture now
allows five seconds for admission, still waits for the real context deadline
inside the verifier, and retains every failed-state, reason, result and durable
store assertion. Production run limits are unchanged. GitHub rejected the
attempted single-job rerun while the separate macOS executor job was running.

## Observed stand attempt 4

- Source: `c72b7d39074781888f68ece78e8c9f04437176af` (PR #55 squash).
- Actions run: [50455029371](https://github.com/Lephiziel/altruforge/actions/runs/50455029371).
- Original public [report](windows/stand-preflight-04.json), preserved byte for
  byte from artifact `17295949621`. ZIP SHA-256:
  `b26d61423650535eaa999c173e4989913dce2383ac489a645cbd922cc4d66f55`;
  report SHA-256:
  `456784c19901bceadca29fcc0f461e1f37636fa669ff098c2f6a56b6c8c74b7a`.
- The complete native application/process suite passed, including recovery,
  cancellation and Unicode/spaced-path fixtures. Native vet also passed.
- The real native Windows-to-WSL executor integration passed again:
  `TestDockerIntegrationRunAndCancellation` in 69.91 seconds, exit 0. All four
  captured Docker version calls passed with client/server `29.1.3`.
- Ordinary host PowerShell and sandboxed `cmd.exe` startup passed. The strict
  sandbox PowerShell baseline still exited `0xC0000142`, with no output, even
  after restoring the stand's original TEMP/TMP. No filesystem/WSL/Docker
  denial is claimed when the required PowerShell baseline cannot start.
- Both operator CLI accounts were still unsigned in; authenticated doctor,
  external-workflow approval and task-to-Draft-PR remained blocked.

Upstream [Codex issue #46412](https://github.com/openai/codex/issues/46412)
and [Microsoft MXC issue #1465](https://github.com/microsoft/mxc/issues/1465)
describe a similar cmd/PowerShell split in noninteractive session 0. This is
diagnostic context, not an established root cause on this stand. The next
bounded preflight records the runner session ID/user-interactive boolean and
compares an absolute PowerShell executable with an inline constant command.
It retains the original failing baseline and all isolation requirements.
No account data is read, and no desktop ACL, backend, permission profile,
VM feature or reboot is changed. No model turn or publication has occurred.

Inspection of the pinned [Codex MXC launcher transport](https://github.com/openai/codex/blob/rust-v0.171.0/codex-rs/mxc-sandbox/src/transport.rs)
also found a separate adapter defect: Altruforge's provider environment filter
removed `SystemDrive`, while MXC requires a nonempty host value for this key
and `LOCALAPPDATA`. The adapter now preserves that system path value without
forwarding unrelated service credentials. The regression failed before the
fix (`required MXC host value SystemDrive was lost`) and passed afterward;
synthetic GitHub/API-key/environment sentinels must still be excluded. This
fix does not explain the direct CLI sandbox startup failure above, whose
parent already had the full stand environment. An authenticated tool turn
through the production adapter is still required.

## Observed stand attempt 5

- Source: `cee0e6211d6915f84537b12e0c5709beb76e8c52` (PR #56 squash).
- Actions run: [50456798711](https://github.com/Lephiziel/altruforge/actions/runs/50456798711).
- Original public [report](windows/stand-preflight-05.json), preserved byte for
  byte from artifact `17297411622`. ZIP SHA-256:
  `59a987c6b04ea1fce2ba9c1cd077540f8b23fb95908138d79e8392d6d9dca84a`;
  report SHA-256:
  `f59b368adabba2be063cf84e3f9f5d5ff9b8d77f275ce5c2023786579cd5c1f2`.
- All three native executable builds, the complete native Go suite and vet
  passed. The new production-provider environment regression passed natively.
- Four captured Docker version calls passed; the real executor integration
  passed again (`TestDockerIntegrationRunAndCancellation`, 85.10 seconds).
- The measured runner context is `session_id: 0`, `user_interactive: false`.
  Host PowerShell and sandboxed cmd passed. Both sandboxed PowerShell launches
  (normal `-File` and absolute executable with an inline constant command)
  exited `0xC0000142` with no output. An executable-name lookup failure alone
  cannot explain both observations.
- The observed session and workload split match the reported upstream
  noninteractive launch limitation linked above. This stand has not yet run
  the controlled interactive-session comparison, so the exact cause and its
  resolution are not claimed as independently proven.
- GitHub and Codex remained unsigned in. Repository-wide external workflow
  approval, the authenticated profile, filesystem/WSL/Docker boundary probes,
  and task-to-Draft-PR remain blocked. No model turn or contribution was made.

### Required operator step before the next comparison

The operator must use the Windows desktop session under `zahar`, not an SSH
shell, for the next launch-context comparison. Wait until runner `WINDOWS`
is idle, stop only its existing listener/service, and start its existing
`run.cmd` from the runner directory in that desktop session. Do not unregister
the runner, alter desktop ACLs, change sandbox permissions, enable VM features
or reboot. Starting a CLI through a desktop session does not give the CLI a
TTY: the acceptance supervisor still captures its standard streams as pipes.

Complete the two supported account sign-ins under that same Windows user:

```powershell
$afTools = Join-Path $env:LOCALAPPDATA 'Altruforge\acceptance\50456798711-1'
$afGh = (Get-ChildItem "$afTools\gh" -Recurse -Filter gh.exe | Select-Object -First 1).FullName
& $afGh auth login --hostname github.com --git-protocol https --web
& "$afTools\codex\bin\codex.exe" login --device-auth
```

Use the contributor's GitHub account `Lephiziel` and supported Codex ChatGPT
sign-in. Confirm the login in the user's browser; never paste credentials or
device codes into issues, reports or chat. No account files need to be copied.
The next protected-main preflight will verify the actual account capabilities,
tighten and verify external workflow approval through the authenticated owner
CLI, and repeat the sandbox baseline/denial probes. Only actual passing checks
can authorize a later separately bounded live request. An interactive launch
is a proposed comparison, not a recorded successful workaround on this stand.

## Stand continuation on 2026-12-20

The maintainer reports that both account sign-ins and the desktop runner
setup are complete. The replacement runner is named `WINDOWS-ALTRUFORGE`;
the supplied Windows/WSL access is unchanged. The workflow, tool bootstrap
and native supervisor now require that exact runner name. Historical reports
retain the original `WINDOWS` identity without alteration.

The new protected-main request is preflight only. Its report must independently
confirm the runner context, account capabilities, repository-wide external-PR
approval and strict sandbox behavior. The maintainer's setup report alone
does not qualify these checks or authorize a model turn before they pass.

## Observed replacement-runner preflight 2026-12-20 / 01

- Source: `c1fdf7729c00ae2fe4f5bc0751fe69e9a9045d7d` (PR #57 squash).
- Actions run: [50568466875](https://github.com/Lephiziel/altruforge/actions/runs/50568466875).
- Original [report](windows/stand-preflight-20261220-01.json), preserved byte
  for byte from artifact `17342771133`. ZIP SHA-256:
  `464ffd8722411e047c203a2d15453c144f32ae97e60b51f505e84560e925ee17`;
  report SHA-256:
  `c627125d65a2fe7af047f01c9f3606f1708643b11bc4c3e61e3898c46a127936`.
- Actual runner `WINDOWS-ALTRUFORGE` passed native builds, the complete Go
  application suite, vet, four captured Docker calls and real executor
  integration. GitHub sign-in, Codex ChatGPT sign-in, authenticated
  `doctor --json`, and the active strict `workspace-only` profile passed.
- Repository-wide fork workflow approval was confirmed as
  `all_external_contributors`.
- The measured launch context is now session 1 with user-interactive true.
  Host PowerShell, sandboxed cmd and sandboxed PowerShell baseline passed.
  Direct and child reads of the synthetic host canary were denied. The Docker
  delegation probe and its positive host control passed; owned containers
  were removed and sandbox-container absence was confirmed.
- The WSL delegation process returned native exit `4294967295`. The old
  classifier handled invocation exceptions and successful read-denial markers,
  but not explicit diagnostics from a launched native process. Output was hashed, not exposed,
  so this run alone does not establish that the specific error was denial.
  Overall acceptance failed closed, and no model turn or publication occurred.

The follow-up recognizes only explicit native `E_ACCESSDENIED` or
`0x80070005` diagnostics with specific nonzero native statuses, including
UTF-16LE output. Unknown failures, missing distributions, timeouts and any
canary-read success marker remain failures. Only safe symbolic error names
are public; original stream hashes are retained. The next actual run must
observe the recognized denial before it may pass this check. Sandbox mode,
filesystem permissions, desktop ACLs and VM configuration are unchanged.

The [frozen live plan](windows/live-plan-20261220.md) fixes task #4 and the
20-minute/one-attempt budget. After all prerequisites pass in the same job,
the explicitly requested live phase consumes its durable receipt, verifies
the historical fixture identities, closes only owned PR #5, freezes owned
issue #4 and waits for the trusted coordinator to free the old slot. Accepted
Linux PR #6 is preserved. The queue check excludes that already-published
Linux task instead of treating raw label count as eligibility. Changed
identities, unexpected publications or leases block execution. Host opt-ins
for separate live Go tests are cleared before the regression suite.

Adding this guarded request is not evidence that a Windows Draft PR exists.
Independent inspection of the actual handoff and remaining qualification
criteria is still required; no release gate is closed here.

## Live request 2026-12-20 / 01: stand passed, coordinator blocked

- Source: `604fba54b1d33924682b5b8743d0b938fb1a0c38` (PR #58 squash).
- Actions run: [50571166032](https://github.com/Lephiziel/altruforge/actions/runs/50571166032).
- Original [report](windows/stand-live-20261220-01.json), preserved byte for
  byte from artifact `17343802169`. ZIP SHA-256:
  `72ce0cc67519d24fa56fefa68950881d338a07dfd82ebf0cba9c6b810a770dfc`;
  report SHA-256:
  `405c29a95de2f9427a7bf44bdfda5665266239e5a43c9df7ae17cf6d939cf5eb`.
- The fresh designated Windows run passed native build/application/vet and
  real Docker integration, both account checks, doctor, the strict profile
  and repository-wide external-contributor approval. Session 1 was observed.
- All four synthetic boundary categories passed. WSL returned native
  `4294967295` with the actual symbolic diagnostic `E_ACCESSDENIED`; the
  host positive control succeeded. This is now observed native denial
  evidence, not an inference from the prior hash-only failure. Direct/child
  and Docker delegation denial and owned-resource cleanup also passed.
- The live receipt was consumed before external writes. The designated
  contributor account, base, old PR identities and empty active-lease state
  passed. Own historical PR #5 was closed and own issue #4 was frozen.
  Accepted Linux Draft PR #6 and its immutable head were preserved.
- The trusted coordinator's close-event run
  [50571493029](https://github.com/SkinyFlash/test/actions/runs/50571493029)
  failed at startup, before creating any job. Its public GitHub annotation
  states that the default public-repository policy blocks
  `pull_request_target` and requires an Actions policy.
- Coordinator state still records publication #5. The supervisor waited its
  bounded five minutes and stopped with
  `trusted coordinator did not release the historical publication slot`.
  No Altruforge run ID, model turn, patch or new Draft PR was created. The
  recorded live result is `not_run`, not a passing end-to-end scenario.

The [scoped policy proposal](windows/proposed-fixture-coordinator-policy.json)
is prepared for administrator review and **has not been applied**. It targets
only `SkinyFlash/test/.github/workflows/altruforge-coordinator.yml`, only
actor `Lephiziel` (user ID `177397428`), and only the workflow's existing
`issue_comment` / `pull_request_target` events. The latter remains
`types: [closed]` in the workflow. It enables a privileged close-event
handler currently blocked by GitHub, so applying it requires an explicit
administrator decision. It does not enable fork checkout or untrusted code.

Before any approved application, read existing repository/inherited policies
and confirm the authenticated account's administration permission. Create
only the reviewed scoped rule; do not delete or broaden other policies.
Rerun the failed close-event workflow and independently verify that its
trusted code removes only publication #5 while preserving #6. Never edit
coordinator JSON directly. The consumed live receipt must remain intact;
a separately reviewed request identity is required for subsequent model work.

Primary references:
[default event policy](https://docs.github.com/en/actions/reference/security/securely-using-pull_request_target#default-policy-for-pull_request_target),
[workflow execution controls](https://docs.github.com/en/actions/how-tos/administer/control-workflow-execution),
and [Actions policy API](https://docs.github.com/en/rest/actions/policies#create-a-repository-actions-policy).

No live handoff or Windows release gate is completed by this blocked request.

## Continuation after the operator's Actions policy change

The maintainer explicitly approved the scoped rule above and reports creating
the Actions policy in `SkinyFlash/test`. The existing failed run remains at
attempt 1 and publication #5 is still recorded, so policy creation alone has
not replayed its close event.

The ChatGPT GitHub integration cannot rerun that repository's workflow
(`403 Resource not accessible by integration`). The next protected-main
request instead uses the already authenticated operator GitHub CLI on
`WINDOWS-ALTRUFORGE`. Before retrying, it verifies the exact historical run
ID, workflow path, event, head and actor. It requests one rerun only for its
`startup_failure`, then waits for the trusted coordinator's own state update.
It does not change policy, reopen the archived PR, or write coordinator JSON.
Missing upstream Actions permission or a different workflow failure blocks
the request clearly.

The new request identity is `windows-wsl-live-20261220-02`; the previous
receipt remains consumed and its original report is retained. The bound is
still 1200 seconds and one implementation attempt. The earlier request
started no provider turn; its setup effects and failure remain evidence,
not a completed contribution. All fresh Windows prerequisites must pass
before the continuation can reach task #4 and create a Draft PR.

## Live request 2026-12-20 / 02: stand passed, workflow retry rejected

- Source: `826b12ee826bd1cb4b0a64df815358938912a46b` (PR #59 squash).
- Actions run: [50574329698](https://github.com/Lephiziel/altruforge/actions/runs/50574329698).
- Original [report](windows/stand-live-20261220-02.json), preserved byte for
  byte from artifact `17344653273`. ZIP SHA-256:
  `642f3544ed72ba1e94c5fa0237a80412b79ded80a4768a17ca109d8ca02f3884`;
  report SHA-256:
  `29fe631b4c93130d7c721cf0a9cd095fbf2660cf82bd21e174c5b4cd5ec946ce`.
- Fresh native application/process tests, vet, real Windows/WSL Docker
  integration, both account checks, doctor and all four boundary categories
  passed on the designated interactive runner. WSL denial was observed as
  `E_ACCESSDENIED`; positive controls and owned-resource cleanup passed.
- The live receipt was consumed. Fixture and historical workflow identities
  passed. The native operator CLI's POST to the exact old run's rerun API
  exited 1. The original run still has zero jobs and attempt 1; publication
  #5 remains tracked. No model turn, patch or new Windows Draft PR occurred.
- The report's generic blocker mentions Actions write permission, but its
  hash-only API diagnostics do not establish that as the cause. The
  integration's separately observed 403 is an app-access limitation and
  does not establish the operator CLI's HTTP response.

Request 03 uses the documented one-time close-event maintenance addendum
in the [frozen plan](windows/live-plan-20261220.md). It regenerates only the
known owned PR #5 close event, with a durable independent replay receipt,
then still requires the trusted coordinator's real state transition. The
old reports and consumed receipts remain intact. No release gate is closed.

## Live request 2026-12-20 / 03: coordinator recovered, CLI selection failed

- Source: `9bd15d51034169c1deecc9b13a12180432ad90a9` (PR #60 squash).
- Actions run: [50576054760](https://github.com/Lephiziel/altruforge/actions/runs/50576054760).
- Original [report](windows/stand-live-20261220-03.json), preserved byte for
  byte from artifact `17345592640`. ZIP SHA-256:
  `14198848feab2d9436b2b8e00d1765f4e5ce9303a8c51ed11f9107c0c0dfe48e`;
  report SHA-256:
  `20a638d2d7aed1237bef8e06a77eaa4755e0e5828eae7ed8c44c02878f1838f5`.
- Fresh native application/process tests, vet, real Windows/WSL Docker
  integration, both account checks, doctor, all four boundary categories and
  owned-resource cleanup passed. The runner remained in interactive session 1.
- The guarded one-time reopen/close of only historical PR #5 succeeded.
  New trusted coordinator run
  [50576410069](https://github.com/SkinyFlash/test/actions/runs/50576410069),
  job `156059677248`, passed and removed only publication #5. Independent
  state inspection confirmed publication #6 remained unchanged, with no
  active leases or reservations at that observation. The maintainer's scoped
  Actions policy therefore permitted the actual new close handler.
- Frozen fixture selection and publication capacity checks passed. The
  actual native CLI then ran through captured pipes for 60.416 seconds,
  exited 5, and reported run `run_597917d0112e4e98bfb26fca4487396f` in
  terminal `failed` state. Progress reached `Looking for eligible work`;
  no selected-task, implementation or verification progress was recorded.
- The initial comment snapshot did not include the new claim. A subsequent
  pinned forge observation below corrects that incomplete observation: the
  claim and its authoritative grant did occur. No Windows Draft PR exists.
  The hash-only CLI failure capture does not retain the exact rejection.

Request `windows-wsl-inspect-20261220-04`, phase `inspect`, is strictly
read-only diagnostics for this exact prior run. It verifies the original
receipt, opens only that controller's existing SQLite database with
`mode=ro`, and exports terminal state, elapsed budget, counts of allowlisted
ranker phases/side-effect statuses and a selected failure-reason symbol.
Checkpoint text, effect/thread identifiers, account files and provider output
are excluded. It starts no provider/forge command, no model retry or new
contribution, and does not change policy, receipts or coordinator state.
Missing/changed prior identity fails closed. Native runtime qualification,
MVP-15 and public-release gates remain open.

## Read-only inspection 2026-12-20 / 04

- Source: `c2adf6800e8b70ffdc5e9763fd676e5e8e546195` (PR #61 squash).
- Actions run: [50577683315](https://github.com/Lephiziel/altruforge/actions/runs/50577683315).
- Original [report](windows/stand-inspect-20261220-04.json), preserved byte for
  byte from artifact `17346346558`. ZIP SHA-256:
  `9bc9f8d85adae6c58ae8f816c50bea30d99473326a1fae12d5c6eb76e33af275`;
  report SHA-256:
  `07771a4f46015155eb7e827b785e89ebb5279f3e8427fec2a5eda8892fd1fd2c`.
- The existing failed run was read successfully with no model or forge
  command. It recorded 0 implementation attempts, 46.8355565 active seconds
  against its 1200-second limit, one ranker session checkpoint, one completed
  ranking-thread-start effect and one pending `github_task_lease` intent.
  The terminal reason was `selection_failed`.
- By the selector's code ordering, a valid ranked candidate and its durable
  claim intent precede the call to the issue-comment claimer. This narrows
  the failure to the claim boundary; it is not evidence of a ranking timeout.
  The original CLI error message was not retained. The corrected forge
  observation below establishes successful submission and grant; the exact
  client rejection is not retained. No Windows Draft PR was created.

## Corrected forge observation and checkout regression

The immutable [coordinator snapshots](windows/fixture-coordinator-20261220.json)
separate the two actual transitions:

- Close-event state `3575358393408db4a9ca4ebcc38ea809a45ece29` has no leases
  or reservations and preserves publication #6.
- Claim comment [7879841846](https://github.com/SkinyFlash/test/issues/4#issuecomment-7879841846)
  was created at 03:36:48 UTC. Trusted workflow
  [50576506245](https://github.com/SkinyFlash/test/actions/runs/50576506245)
  passed. Its [reply](https://github.com/SkinyFlash/test/issues/4#issuecomment-7879848326)
  granted lease `lease_4bd2ffda262f3b8972378ff36231cdf1`, generation 2,
  for the failed run, expiring at 04:07:18 UTC. State
  `ff223b1c2de3a117f57ff52c1e5dda45e7cad91e` records that lease and
  reservation with the frozen policy; publication #6 is unchanged.

Real-Git regressions with an isolated `core.autocrlf=true`, `core.eol=crlf`
host configuration failed against the previous checkout code: both the
pinned policy digest and a later workspace checkout's instruction bytes
changed. Both pass after owned clones persist `core.autocrlf=false` and
`core.eol=lf` before checkout. Global/system configuration and policy-digest
validation are unchanged. Explicit project attributes still apply.

The exact frozen public fixture independently reproduces:

- LF policy: `sha256:bc87c90b059c264f7728f1811630b55014d73f497c5538d164ef1a926ec2e541`
  (the trusted coordinator's policy).
- CRLF policy: `sha256:942393ebc5e0c14cc0eec07c04d458ed73515f740334e77b2a1738c53ddd6a11`.

Reproduce without credentials or network:

```sh
go test ./internal/workspace -run '^(TestInspectLoadsPinnedPolicyWithoutForkMutation|TestPrepareClonesPinsOptedInBaseAndHandlesUnicodePath)$' -count=1 -v
go test ./scripts/windowsacceptance -run '^TestFixturePinnedPolicyLineEndings$' -count=1 -v
```

This establishes a real checkout defect. The next native report must also
project the previous claim's policy digest and prove the corrected native
preflight digest equals the frozen coordinator policy before any new model
turn. Do not infer the original Windows run's exact digest from this local
reproduction alone.

## Bounded claim controls and continuation request 05

After fresh prerequisites, read-only verification of the known prior
zero-attempt failure and native pinned-policy equality, consume the new
exclusive live receipt. Before any new
model turn, exercise the actual native GitHub API transport with a fixed GET
of task #4 comments and a POST of `{"body":{}}` to that issue-comment endpoint.
The GET must decode a JSON array. The POST must return HTTP 422 specifically
for the invalid type of the received `body`; it cannot be treated as a successful write or
as an acceptable rate-limit error. An absent-field error does not pass, since
it would not establish JSON stdin delivery. This validates JSON stdin without posting
a comment, requesting a lease, or triggering a coordinator workflow.
See the [GitHub endpoint contract](https://docs.github.com/en/rest/issues/comments#create-an-issue-comment).
Unknown transport/body/status failures stop before provider execution and
retain bounded stream hashes plus the redacted transport error.

The previous failed run's lease must also be resolved. Only its exact run,
lease ID, generation, holder, base, policy and original state revision may
qualify, with no other lease/reservation or unexpected publication. Use the
authoritative GitHub server time to require expiry. Submit or reconcile the
single existing `/altruforge reconcile` command; the trusted handler must
search the complete open-PR list and clear its own reservation. Never edit
coordinator JSON, revoke another worker, or reset the failed run. Changed
state or a live lease stops the continuation. An ambiguous command response
permits authoritative polling only, not a second write with another identity.

Only after these controls, trusted recovery and unchanged frozen fixture checks pass may
request `windows-wsl-live-20261220-05` run the native CLI. Its limit is 1130
seconds and one implementation attempt. Prior request 03 used 60.416 CLI
wall seconds and 0 implementation attempts; 60.416 + 1130 remains below the
original 1200-second series budget. No spent receipt is reused, no selection
strategy or timeout is changed, and there is no automatic model retry loop.
The report projects only allowlisted claim-error categories/HTTP codes;
unknown CLI/provider text is excluded. No release gate is closed by controls,
a request, or an unreviewed handoff.

## Live request 2026-12-20 / 05: native policy fixed, verification failed

- Source: `4bfdbe0d649d084b7b0b81a1bb6198cc3b2035d9` (PR #62 squash).
- Actions run: [50580709030](https://github.com/Lephiziel/altruforge/actions/runs/50580709030),
  designated Windows job `156073065613`.
- Public [report](windows/stand-live-20261220-05.json) reconstructed from the
  timestamped public job log. [Provenance](windows/stand-live-20261220-05.provenance.json)
  records artifact `17346804666`, ZIP SHA-256
  `e3f225634e85dd1990e6a563efc4a924cf17a51639aa130319c6e52cd42e41d5`.
  The selected local environment went offline; this copy does not assert
  independent byte verification against the original ZIP.
- All fresh Windows/WSL application, vet, real Docker integration, account,
  strict sandbox boundary and cleanup prerequisites passed. Native policy
  inspection produced the exact coordinator LF digest `bc87c90b...`.
  Read-only inspection of request 03's saved claim produced the exact
  reproduced CRLF digest `942393eb...`. This directly confirms the previous
  Windows policy mismatch and the corrected native checkout result.
- Both native API controls passed. Trusted expired-claim recovery
  [50581005081](https://github.com/SkinyFlash/test/actions/runs/50581005081)
  reconciled old generation 2 after checking that no matching PR existed.
- The new native run `run_b9847328f7db437587cf3c2759d904ac` selected task #4,
  obtained generation 3, prepared its workspace/executor and ran implementation.
  Progress then reached verification. CLI exited 5 after 163.964 seconds in
  terminal `failed` state; no Draft PR was created. Its failure category is
  `unclassified_cli_error`, so the report alone does not establish whether
  the required check, snapshot inspection or independent review failed.
- The requested implementation attempt was used. No new implementation,
  automatic retry, verification bypass or publication is authorized by the
  next diagnostic request. Preserve the failed candidate and controller state.

Request `windows-wsl-inspect-20261220-06` is read-only inspection of only this
known failed run, guarded by its original source/workflow receipt. It exports
allowlisted verifier reasons, check exit/status fields, review-presence flags,
a bounded redacted structured review summary and candidate identity and bounded README encoding/marker/preservation flags.
The structured summary is the public review-result field defined by the run-report
contract, not a provider conversation. Credentials, private paths and provider
references are redacted; raw conversations, account files and candidate content
are excluded. SQLite opens with `mode=ro`; the README projection reads
only the fixed owned workspace through an OS root boundary. No provider,
forge command, model turn, run-state edit or publication occurs. The request
does not close a Windows or public-release gate.

## Review-stage correction and next bounded live request

The inspection report confirmed the failed candidate changed only `README.md`,
preserved the original text, contained its marker exactly once, had valid
UTF-8 without a BOM, and passed the required `fixture-check` with exit 0 and
no timeout. The structured independent reviewer nevertheless blocked because
the current run's Draft PR did not exist yet. That PR is created only after the
local verification gate, so this was a circular stage dependency; the failed
result remains failed.

The reviewer now receives an explicit local pre-publication phase and is
instructed to assess correctness, security, scope, and actual local checks
without requiring a Draft PR, upstream checks, or final handoff prematurely.
Later-stage requirements remain mandatory and must be reported as not assessed.
The trusted publisher still independently validates PR identity, immutable
result, and retry reconciliation. Every live request also reruns the native
pinned-base/policy equality check and non-publishing GitHub API controls before
task execution. Failed one-attempt verification state is projected into the
same public report through a read-only, allowlisted SQLite query; it excludes
raw provider conversations, account data, private paths, and arbitrary
checkpoint fields. See [the updated normative contract](../../spec/verification.md).

Inspection 06 was retrieved from the original artifact, not reconstructed:
source `ef2ec91a8a785a0bcf7bd977e692665d5580f971`, Actions run
[50583219080](https://github.com/Lephiziel/altruforge/actions/runs/50583219080),
job `156080797134`, artifact `17347704444`. Its ZIP SHA-256 was independently
verified as
`1b4cde17b5a04dee0745f56b930e284856074caab38b74cd9c9eb45f6780f8a8`.
The exact extracted report and its provenance are stored in
[stand-inspect-20261220-06.json](windows/stand-inspect-20261220-06.json) and
[stand-inspect-20261220-06.provenance.json](windows/stand-inspect-20261220-06.provenance.json).

Before any new run, the current authoritative state was inspected. It still
contained only the expected expired lease/reservation for run
`run_b9847328f7db437587cf3c2759d904ac`, generation 3, task #4, holder
`Lephiziel` / 177397428, base
`6bbd113b14286c49027edae4211e44d52345c049`, policy
`sha256:bc87c90b059c264f7728f1811630b55014d73f497c5538d164ef1a926ec2e541`,
state commit `a06811d324d29d6b8f27c29f758ecb9da5790907`. GitHub server time
confirmed expiry. The exact trusted maintainer command was processed by
[coordinator run 50721299123](https://github.com/SkinyFlash/test/actions/runs/50721299123),
job `156513946815`, success. Active lease/reservation are now absent; no
coordinator file was edited directly. PR #5 remains closed and unchanged.
The authoritative post-reconcile coordinator ref is
`5d58b999657b6d37fc12cbb16355168175c36e83`.
PR #6 remains open, draft, unmerged, at head
`d914134e438b5af6572f375ad4bb3a61832c4e76`, for run
`run_b0de8cdafb6c47babbd6a7743ac66e06`. The safe projection is
[claim-reconcile-20261221-08.json](windows/claim-reconcile-20261221-08.json).

The next request is frozen in [live-plan-20261221.md](windows/live-plan-20261221.md):
`windows-wsl-live-20261221-07`, phase `live`, issue #4, maximum 900 seconds
and one implementation attempt. The earlier measured CLI wall times of
60.416 and 163.964 seconds remain charged, giving a series maximum of
1124.380 seconds. The frozen base/policy, exact acceptance criteria and native
Windows-to-WSL route were unchanged. After PR #64 merged to protected main at
`5ed1f9864c38595ed7045036b858a6fc5ce7024d`, workflow
[50726034973](https://github.com/Lephiziel/altruforge/actions/runs/50726034973)
ran once on `WINDOWS-ALTRUFORGE`. Its authorize and Windows jobs passed.
The exact report and independently verified artifact provenance are stored in
[stand-live-20261221-07.json](windows/stand-live-20261221-07.json) and
[stand-live-20261221-07.provenance.json](windows/stand-live-20261221-07.provenance.json).

The report records the requested 900-second/one-attempt limit, exact pinned
policy digest, no blockers, and run `run_e87316dfa02b4efab0dad40dc5986391`
with one attempt and 137.443 seconds elapsed. The native Windows/WSL Docker
executor integration and cancellation test passed in this run. Local
verification passed, and exactly one Draft PR was created:
[SkinyFlash/test#7](https://github.com/SkinyFlash/test/pull/7), based on
`6bbd113b14286c49027edae4211e44d52345c049`, with result commit
`3068fc4f1b0b9bdddc896c3d63cb8e7cf816f610`. Independent inspection confirmed
that only `README.md` changed by one line and that the required marker occurs
once. Coordinator generation 4 records the same run, lease, policy, and PR;
the active lease and reservation are absent. PR #7 remains open as a Draft.
Upstream checks and final maintainer review have not yet been assessed.

## Remaining gate matrix

| Requirement | Existing evidence | Missing action | Result |
| --- | --- | --- | --- |
| No-TTY CLI JSON, exit codes and progress | Native Windows live request and persisted same-run `status --json` | None for this bounded task-to-handoff path | Passed for this path |
| No eligible tasks | Selector/no-work local tests, frozen request 08 and current issue/PR/coordinator identity check | Protected-main run `50759558174`, same-run report and independent artifact verification | Authorization passed; Windows job queued for `WINDOWS-ALTRUFORGE`, which is currently offline; gate open |
| Quota pause/resume | Orchestrator/reviewer quota-resume tests | Real supported non-billed Windows provider quota/recovery observation | Open |
| Active interruption and worker stop | Native process-tree tests and Windows Docker executor cancellation integration passed in this live request | Cancel a full live task and observe durable interruption state | Partial |
| Failure recovery | Store/orchestrator recovery tests and trusted coordinator reconciliation above | Restart/recover/resume a native Windows run without repeating implementation | Partial; application recovery open |
| Provider interruption/recovery | Codex interruption/resume unit tests | Supported live Windows provider interruption and explicit resume within a fixed budget | Open |
| Publication and lost response | Windows PR #7 and matching immutable coordinator identity | A distinct safe lost-response observation if it can be induced without duplicate creation | Partial; lost-response behavior open |
| Duplicate prevention | Search of open and closed PRs found exactly one PR for run `run_e87316dfa02b4efab0dad40dc5986391` | None for this run | Passed for this run |
| Native sandbox/WSL prerequisites | Fresh protected-main host/child/WSL/Docker and native policy probes in report 07 | None for this run | Passed for this run |
| Hosted Windows Docker timeout, Issue #42 | Existing isolated issue evidence | Separate hosted-runner investigation | Open; not closed by self-hosted results |

Unit tests and local fixtures are not live-host proof. A skipped upstream check
is not a pass. The marker fixture proves only its specific Windows handoff, not
quality across tasks, human maintainer acceptance, or full MVP-15 completion.
The accepted Linux-first scope and macOS deferral remain unchanged.

### Request 08 availability

The read-only GitHub Actions runner inventory on 2026-12-21 returned
`WINDOWS-ALTRUFORGE` (`self-hosted`, `Windows`, `X64`, `altruforge-live`) with
status `offline`. Protected-main request 08 was triggered once by the PR #66
merge: its authorization job passed, and the Windows job remains queued. No
second request or manual dispatch was made. The hosted Windows CI result is not
a substitute for this named native runner.
Separately, [PR #66 hosted Windows executor job](https://github.com/Lephiziel/altruforge/actions/runs/50752797784/job/156613339164)
failed: the adapter's Docker version query timed out after 30.009 seconds
while starting the WSL Docker CLI; the bounded direct WSL Docker diagnostic
then exited 0. This remains a hosted adapter timeout, not passing native-runner
evidence or a reason to weaken isolation.

### Remaining live-request preparation

These are bounded request specifications, not executable requests: the current
fixture has no eligible task and both project publication slots are occupied by
PRs #6/#7. Do not assign frozen issue #4, issue #1, or mutate their PRs. Before
freezing any request below, the maintainer must supply an opted-in disposable
target with an eligible issue and available publication capacity; the
designated Windows runner must also be online. Each eventual request must pin
the target/base/policy/issue and use a new single-use ID.

Request 07 used its one authorized attempt once and reported 137.443 seconds
elapsed under its 900-second cap. That request is spent; its unused wall-time
ceiling is not reusable. Provider usage was unavailable, so no subscription
quota amount can be inferred. The three proposed provider scenarios below
share a separate hard 900-second aggregate runtime ceiling (480 + 300 + 120);
they are still one attempt each and do not authorize API-key billing.

| Proposed ID | Scenario and hard budget | Required observation | Current disposition |
| --- | --- | --- | --- |
| `windows-interrupt-recovery-20261221-09` | One 480-second run, one implementation attempt; no automatic retry | Cancel only after a real implementation worker starts; verify worker/process/container termination, durable cancelled/paused status, restart, and explicit resume of the same run without a second implementation attempt | Not frozen: no task, no PR slot, runner offline |
| `windows-provider-resume-20261221-10` | One run, 300 seconds total, one implementation attempt; no automatic retry or API-key fallback | Interrupt the supported Codex subscriber session during a real task and explicitly resume the same durable run within the total budget | Not frozen: no task, no PR slot, runner offline |
| `windows-quota-observation-20261221-11` | One run, at most 120 seconds and one implementation attempt; no automatic retry | Record only a real provider quota response if one naturally occurs. Do not inject a fake provider response or intentionally exhaust quota. If the task completes or no quota is returned, the quota gate stays open | Not frozen: no task, no PR slot, runner offline |

The existing live lost-response evidence is MVP-12's PR #5 scenario on Linux.
Do not repeat it solely for coverage. A Windows-specific lost-response
observation needs a separate disposable target/slot and an independently
observable safe way to discard one successful response without creating a
second PR; neither is currently available.
