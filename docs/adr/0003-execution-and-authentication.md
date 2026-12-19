# ADR 0003 Authentication and execution boundary

Status: accepted for the MVP-01 Codex research route on Linux and Windows; production integration and macOS release readiness remain evidence-gated.
Date: 2026-11-13.

The simultaneous three-OS first-release requirement below is superseded by [ADR 0005](0005-linux-amd64-first-release.md). Linux amd64 is the first release target; Windows/macOS remain experimental pending their own qualification. The authentication/isolation decisions and historical research evidence are unchanged.

## Context

A contributor uses their own supported AI account and GitHub identity. Project-controlled code must not gain access to credentials, unrelated personal files, or publication authority. The workflow must operate from Windows, macOS, and Linux.

## Candidate approach

Keep a trusted host supervisor and provider-owned authentication outside worker-readable storage. Integrate Codex through its documented app-server protocol. Use an explicit executor boundary, initially a Linux environment managed through Docker Engine API.

The final supported arrangement of agent file/tool access and command execution must be demonstrated by MVP-01. A raw credential-directory mount into a container is not an acceptable substitute.

Use OS-native process control where needed, and terminate the complete job on cancellation. A future Docker Sandboxes adapter can be added independently; its narrower current host requirements do not make it the sole portable executor.

## Required proof

Supported login; worker denial of credential/personal-file access; controlled network/environment inheritance; bounded execution; interruption; recovery; and one documented route for each target OS family.

The prototype must record provider and executor versions, exact configuration, observed failures, and limitations. No live credentials belong in the repository.

## If the candidate fails

Produce a concrete ADR amendment with a supported alternative and its tradeoffs. Do not silently disable isolation, copy subscriber sessions, introduce API billing, or narrow the required OS scope.

## Evidence outcome and candidate decision (2026-11-29)

The Linux observations in [MVP-01 evidence](../evidence/MVP-01-boundary.md) used Codex CLI `0.171.0` on Arch Linux x86_64. A real ChatGPT login and non-interactive CLI turn succeeded. Codex's default `workspace-write` mode did not meet the credential boundary: temporary host files and a sentinel environment variable were readable by command and child processes.

The candidate is amended to prefer a Codex-documented `workspace-only` permission profile: extend `:workspace`, deny reads at `:root`, grant `:minimal` runtime reads, and allow writes only in the workspace. Set `shell_environment_policy.inherit = "core"` and `ignore_default_excludes = false`. This profile denied host canary reads and filtered a sentinel environment value from commands and children on the tested Linux host. A temporary JSON-RPC v2 client also completed an app-server turn and invoked the canary probe under this profile. Codex permission profiles are documented as beta. The temporary prototype exercised app-server cancellation, but the Altruforge adapter and production cancellation integration remain unimplemented. The original Docker candidate passed an independent Linux container check but was not connected to Codex tools. These are candidate mechanisms, not acceptance of the product boundary.

Windows 11 Pro build `26200.9974`/AMD64 was exercised with Codex CLI `0.171.0`; ChatGPT login succeeded. The strict `:root = deny` profile failed closed under the legacy `unelevated` and `elevated` implementations, so those failures remain recorded and the profile was not weakened. The current documented MXC native sandbox was then exercised using the official compatibility command and the same strict `workspace-only` profile. From a non-elevated user session, the Windows app-server completed a real tool turn: direct/child reads of synthetic credential and personal-file canaries were denied, and the environment sentinel was absent from the command and its child. A temporary app-server supervisor probe also interrupted a full long-running tool job, durably recorded the checkpoint outside the worker workspace, stopped the child, retained its workspace marker, and resumed the thread/checkpoint from a fresh app-server process. Linux evidence covers the same categories. No permissions were relaxed and no unrestricted fallback was used. The accepted research route is therefore Codex-native OS sandboxing with a strict permission profile on the tested Linux and Windows environments. This does not implement the Altruforge production run state machine or certify the OS/version matrix. The maintainer waived macOS execution evidence for MVP-01 issue closure only; macOS remains untested and required for public release readiness.

### Maintainer-directed evidence exception (2026-11-28)

The maintainer directs that native macOS execution evidence be omitted from MVP-01 issue/PR closure. This is an issue-level acceptance exception only: it does not change the public MVP's Windows/macOS/Linux support requirement, release-readiness gate, or the fact that macOS is untested. Do not describe macOS as supported or certified on this basis. With Windows MXC boundary and lifecycle evidence now recorded, the waiver permits closure of issue #3; it does not certify macOS or the product runtime.

This gate prevents unsupported architecture from being treated as implemented. It does not require maintainer approval for routine implementation choices.
