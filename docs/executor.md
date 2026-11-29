# Executor capability contract

`internal/executor` provides a host-side Docker CLI adapter for disposable Linux workers. The CLI and daemon are required on the host; the daemon API socket is used only by the trusted supervisor and is never mounted into a worker.

## Preparation and identity

1. Call `PrepareWorkspace` to create a fresh, private directory. Populate it only with the selected pinned source tree and task inputs; do not copy credentials or authenticated Git configuration into it. The executor mounts that directory and no other host path. The caller owns this content-sanitization precondition; this package does not scan repository files for embedded secrets.
2. Call `Prepare` before project commands with a durable `IdentityCheckpoint` callback. It requires a reachable Docker client/server, pulls the configured image when necessary, verifies the requested Linux platform, obtains a registry `sha256` digest, and returns a `PreparedExecution` only after the callback commits the identity. Local-only images without a registry digest or a missing/failed checkpoint are rejected.
3. The identity includes image digest, platform, Docker client/server versions, CPU/memory limits, and network mode. `Run` accepts only an opaque `PreparedExecution`, not a raw manifest and identity pair.
4. On resume, load the saved identity and pass it through `Restore`; do not resolve a mutable image tag and substitute its current digest. `Run` rejects changed Docker versions or execution policy. Callers must also revalidate the pinned base, effective policy digest, lease, and workspace before resuming.

## Worker controls

- Commands are passed as argument arrays directly to Docker; the executor does not invoke a shell or concatenate command strings.
- The worker gets no inherited host environment. It receives a fixed `HOME` and `LANG`, the `PATH` from the pinned image (or a minimal fallback), and other image-declared defaults after sensitive variable names are rejected. Only explicit non-secret variables may be added; host variables and credential-related names are rejected.
- The only writable host mount is the prepared workspace. The root filesystem is read-only; `/tmp` is a bounded `noexec` tmpfs. The container gets a PID limit, CPU quota, memory limit, all Linux capabilities dropped, and `no-new-privileges`.
- `network.mode: deny` maps to Docker `--network none`. `network.mode: allowlist` is currently unsupported and fails before container creation. It is never silently downgraded to unrestricted networking. A policy that requires an allow-list therefore remains blocked until a separately enforceable egress-filter capability is implemented and tested.
- A unique tool-created container is started and waited on. Cancellation triggers force-removal with a separate bounded cleanup context. Cleanup targets only the container created for that invocation; failure to remove it is returned as an unverified-termination error.
- Combined logs are captured to a bounded buffer, then common credential formats and explicit environment values are redacted. Results include observed exit code, timestamps, timeout status, bounded logs, and a digest of the redacted log text.

## Host routes and evidence

| Host | Route | Evidence in this change |
| --- | --- | --- |
| Linux | Docker Engine CLI and Linux containers | Local integration on Arch Linux x86_64 / Docker Engine 29.10.0; see MVP-07 task handoff. |
| Windows | Docker Desktop Linux containers and Docker CLI | Go unit/compile CI only; live Docker boundary and cancellation not exercised. |
| macOS | Docker Desktop Linux containers and Docker CLI; Colima/QEMU CI route | Live executor integration passed on a macOS-hosted arm64 runner with Colima/QEMU (Docker Engine 29.5.2). Docker Desktop itself remains unverified. |

Cross-platform Go CI checks compilation and deterministic tests, not daemon availability or the complete host security boundary. Docker Desktop host-path behavior, cancellation, and process cleanup must be verified on Windows and macOS before those routes are claimed as validated. Native Windows/macOS build containers are out of scope.

The executor is a command-verification adapter, not the Codex agent sandbox. Agent credential isolation continues to rely on the separately evidenced provider sandbox and is not certified by this Docker integration test. No full task-to-Draft-PR scenario is implemented here.
