# Executor capability contract

`internal/executor` provides a host-side Docker CLI adapter for disposable Linux workers. The CLI and daemon are required on the host; the daemon API socket is used only by the trusted supervisor and is never mounted into a worker.

## Preparation and identity

1. Call `PrepareWorkspace` to create a fresh, private directory. Populate it only with the selected pinned source tree and task inputs; do not copy credentials or authenticated Git configuration into it. The executor mounts that directory and no other host path. The caller owns this content-sanitization precondition; this package does not scan repository files for embedded secrets.
2. Call `Prepare` before project commands with a durable `IdentityCheckpoint` callback. It requires a reachable Docker client/server, pulls the configured image when necessary, verifies the requested Linux platform, obtains a registry `sha256` digest, and returns a `PreparedExecution` only after the callback commits the identity. Local-only images without a registry digest or a missing/failed checkpoint are rejected.
3. The identity includes worker image digest, platform, Docker client/server versions, CPU/memory limits, a canonical network-policy hash, and (for allow-lists) the pinned egress-proxy image digest. `Run` accepts only an opaque `PreparedExecution`, not a raw manifest and identity pair.
4. On resume, load the saved identity and pass it through `Restore`; do not resolve a mutable image tag and substitute its current digest. `Run` rejects changed Docker versions or execution policy. Callers must also revalidate the pinned base, effective policy digest, lease, and workspace before resuming.

## Worker controls

- Commands are passed as argument arrays directly to Docker; the executor does not invoke a shell or concatenate command strings.
- The worker gets no inherited host environment. It receives a fixed `HOME`, temporary directory and Go build/module cache paths on a bounded, container-local `/run/altruforge` tmpfs, `LANG`, the `PATH` from the pinned image (or a minimal fallback), and other image-declared defaults after sensitive and runtime-control variable names are rejected. Only explicit non-secret variables may be added; host variables and credential-related names are rejected.
- The only writable host mount is the prepared workspace. The worker root filesystem is read-only; `/tmp` is a bounded `noexec` tmpfs and `/run/altruforge` is a separate size-limited tmpfs for tool scratch and compiled test binaries. The container gets a PID limit, CPU quota, memory limit, all Linux capabilities dropped, and `no-new-privileges`.
- `network.mode: deny` maps to Docker `--network none`.
- `network.mode: allowlist` starts a digest-pinned Squid proxy on the normal bridge and attaches it to a per-run Docker `--internal` bridge configured with isolated gateway mode (no host bridge address). The worker is attached only to that internal network, has no direct route to the host or external networks, and receives explicit HTTP(S) proxy variables pointing at the proxy's internal address. The proxy runs unprivileged with dropped capabilities, bounded CPU/memory/PIDs and tmpfs, and a read-only per-run ACL file. Its ACL denies local/private/special-purpose destinations, allows only listed DNS names (no wildcards; exact names only) and their allowed ports, and denies everything else. An entry without a port permits ports 80 and 443; `host:port` permits only that port. The proxy supports HTTP and HTTPS CONNECT, not arbitrary protocols. Direct egress and external DNS from the worker are denied; tools must honor the standard proxy environment variables to use the allow-list. Daemons that do not support isolated gateway mode reject the setup; there is no fallback. Unsupported or malformed policies fail closed and are never downgraded to unrestricted networking.
- A unique tool-created container is started and waited on. Cancellation triggers force-removal with a separate bounded cleanup context. Cleanup targets only the container created for that invocation; failure to remove it is returned as an unverified-termination error.
- Allow-list proxy container, internal network, and private ACL directory are uniquely labeled and removed with the worker on completion, cancellation, and setup failure. The proxy configuration is outside the workspace and is not mounted into the worker.
- Combined logs are captured to a bounded buffer, then common credential formats and explicit environment values are redacted. Results include observed exit code, timestamps, timeout status, bounded logs, and a digest of the redacted log text.

## Host routes and evidence

| Host | Route | Evidence in this change |
| --- | --- | --- |
| Linux | Docker Engine CLI and Linux containers | Local integration on Arch Linux x86_64 / Docker Engine 29.10.0, including allow-listed, denied, direct-egress, and DNS checks; see MVP-07 task handoff. |
| Windows | Docker Desktop Linux containers and Docker CLI; Windows-to-WSL2 Linux Docker Engine adapter exercised locally | Live executor integration passed on Windows 11 Pro build 26300.9974 / AMD64 under QEMU/KVM, WSL2 Ubuntu 24.04.5, Docker Engine 29.1.3. `Get-ComputerInfo` reports a conflicting `WindowsProductName=Windows 10 Pro`; `OsName` reports Windows 11 Pro. This is not Windows Server 2025 or Docker Desktop evidence; see [the detailed record](evidence/MVP-07-windows-wsl.md). |
| macOS | Docker Desktop Linux containers and Docker CLI; Colima/QEMU CI route | Live executor integration passed on a macOS-hosted arm64 runner with Colima/QEMU (Docker Engine 29.5.2) before workspace-local Go scratch was changed; the latest run timed out during in-worker `go test`. Retest after moving scratch to container-local tmpfs is required. Docker Desktop itself remains unverified. |

Cross-platform Go CI checks compilation and deterministic tests, not daemon availability or the complete host security boundary. Docker Desktop host-path behavior and integration remain unverified. Native Windows/macOS build containers are out of scope. The Windows WSL2 evidence is a local KVM guest observation and is not equivalent to a GitHub-hosted Windows Server runner.

The executor is a command-verification adapter, not the Codex agent sandbox. Agent credential isolation continues to rely on the separately evidenced provider sandbox and is not certified by this Docker integration test. No full task-to-Draft-PR scenario is implemented here.
