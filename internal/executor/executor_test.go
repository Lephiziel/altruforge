package executor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/store"
)

func TestPrepareWorkspaceCreatesAndCleansOnlyOwnedDirectory(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "space ü")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	workspace, err := PrepareWorkspace(parent)
	if err != nil {
		t.Fatal(err)
	}
	path := workspace.Path()
	if path == "" || !filepath.IsAbs(path) {
		t.Fatalf("workspace path is not absolute: %q", path)
	}
	if info, err := os.Stat(path); err != nil || !info.IsDir() {
		t.Fatalf("workspace was not created: info=%v err=%v", info, err)
	}
	if err := workspace.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("workspace was not removed: %v", err)
	}
	if _, err := os.Stat(parent); err != nil {
		t.Fatalf("cleanup removed the caller-owned parent: %v", err)
	}
}

func TestPrepareWorkspaceUsesCanonicalSystemTempPath(t *testing.T) {
	workspace, err := PrepareWorkspace("")
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Cleanup()
	if err := validateWorkspace(workspace.Path()); err != nil {
		t.Fatalf("default workspace path did not pass validation: %v", err)
	}
}

func TestCleanupRunHonorsDeadlineForBlockingDocker(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("scripted Docker shim requires a POSIX shell")
	}
	docker := filepath.Join(t.TempDir(), "docker")
	if err := os.WriteFile(docker, []byte("#!/bin/sh\nexec sleep 5\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := (Executor{Docker: docker}).CleanupRun(ctx, "run_0123456789abcdef0123456789abcdef")
	if err == nil {
		t.Fatal("CleanupRun succeeded despite a blocking Docker operation")
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("CleanupRun exceeded caller deadline by too much: %s", elapsed)
	}
}

func TestNormalizeWindowsDockerMountSources(t *testing.T) {
	want := normalizeWindowsMountPath(`C:\Users\runner\workspace ü`)
	for _, source := range []string{`/mnt/c/Users/runner/workspace ü`, `/run/desktop/mnt/host/c/Users/runner/workspace ü`} {
		if got := normalizeWindowsMountPath(source); !strings.EqualFold(got, want) {
			t.Errorf("Docker mount source %q normalized to %q, want Windows path %q", source, got, want)
		}
	}
}

func TestIdentityCompatibilityRequiresExactPinnedPolicy(t *testing.T) {
	execution := testExecution()
	identity := Identity{
		Image:             "docker.io/library/busybox@sha256:" + strings.Repeat("a", 64),
		ImageDigest:       "sha256:" + strings.Repeat("a", 64),
		Platform:          execution.Platform,
		DockerClient:      "29.10.0",
		DockerServer:      "29.10.0",
		CPUs:              execution.CPUs,
		MemoryMB:          execution.MemoryMB,
		NetworkMode:       execution.Network.Mode,
		NetworkPolicyHash: networkPolicyHash(execution.Network),
	}
	if !identity.Compatible(execution) {
		t.Fatal("expected identical execution policy to be compatible")
	}
	execution.MemoryMB++
	if identity.Compatible(execution) {
		t.Fatal("memory policy change must invalidate a pinned identity")
	}
	execution = testExecution()
	execution.Network = manifest.Network{Mode: "allowlist", AllowHosts: []string{"proxy.golang.org"}}
	if identity.Compatible(execution) {
		t.Fatal("changed network policy must not resume")
	}
}

func TestAllowlistValidationAndSquidACL(t *testing.T) {
	for _, host := range []string{"example.com", "example.com:8080", "[2606:2800:220:1:248:1893:25c8:1946]:443", "1.1.1.1"} {
		if _, _, _, err := parseAllowHost(host); err != nil {
			t.Errorf("valid public allow-list host %q rejected: %v", host, err)
		}
	}
	for _, host := range []string{"localhost", "127.0.0.1", "10.1.2.3", "169.254.169.254", "64:ff9b::c000:0201", "2002:0a00:0001::1", "example.com/path", "*.example.com", "example.com:0"} {
		if _, _, _, err := parseAllowHost(host); err == nil {
			t.Errorf("unsafe or invalid allow-list host %q was accepted", host)
		}
	}
	config, err := buildSquidConfig([]string{"example.com", "api.example.net:8443"})
	if err != nil {
		t.Fatal(err)
	}
	text := string(config)
	for _, expected := range []string{"http_access deny blocked_destination", "acl allow_host_00 dstdomain example.com", "acl allow_port_00 port 80 443", "acl allow_host_01 dstdomain api.example.net", "acl allow_port_01 port 8443", "http_access deny all"} {
		if !strings.Contains(text, expected) {
			t.Errorf("Squid ACL missing %q:\n%s", expected, text)
		}
	}
	if _, err := buildSquidConfig([]string{"example.com", "EXAMPLE.COM."}); err == nil {
		t.Fatal("canonical duplicate allow-list entries were accepted")
	}
}

func TestNetworkPolicyHashCanonicalizesAllowlist(t *testing.T) {
	a := manifest.Network{Mode: "allowlist", AllowHosts: []string{"EXAMPLE.com.", "api.example.net:443"}}
	b := manifest.Network{Mode: "allowlist", AllowHosts: []string{"api.example.net:443", "example.com"}}
	if networkPolicyHash(a) != networkPolicyHash(b) {
		t.Fatal("equivalent allow-list policies produced different checkpoint hashes")
	}
}

func TestPrepareRequiresIdentityCheckpoint(t *testing.T) {
	engine := Executor{Docker: "must-not-be-called"}
	if _, err := engine.Prepare(context.Background(), testExecution(), nil); err == nil {
		t.Fatal("missing durable identity checkpoint was accepted")
	}
}

func TestRunRejectsUnpreparedExecution(t *testing.T) {
	if _, err := (Executor{}).Run(context.Background(), nil, nil, []string{"true"}, nil); err == nil {
		t.Fatal("run accepted a missing prepared execution identity")
	}
}

func TestContainerWaitDoesNotHangOnInheritedOutputPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell process fixture is Unix-specific")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "docker")
	script := "#!/bin/sh\nif [ \"$2\" = wait ]; then (sleep 10) & printf '0\\n'; exit 0; fi\nprintf '{\"Status\":\"exited\",\"ExitCode\":0}\\n'\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	out, err := runContainerWait(context.Background(), path, "test-container")
	if err != nil {
		t.Fatalf("container wait failed despite successful CLI status: output=%q err=%v", out, err)
	}
	if strings.TrimSpace(string(out)) != "0" {
		t.Fatalf("unexpected container exit status: %q", out)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("exited container state was not observed promptly: took %s", elapsed)
	}
}

func TestRunBoundsInheritedOutputPipeAfterCommandExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell process fixture is Unix-specific")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "docker")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n(sleep 10) &\nprintf 'version-output\\n'\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	out, err := run(context.Background(), path, nil, nil, nil)
	if !errors.Is(err, exec.ErrWaitDelay) {
		t.Fatalf("expected bounded pipe-drain error, got output=%q err=%v", out, err)
	}
	if !strings.Contains(string(out), "version-output") {
		t.Fatalf("command output was lost while bounding pipe drain: %q", out)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("inherited output pipe was not bounded: took %s", elapsed)
	}
}

func TestContainerWaitPreservesSuccessfulWaitOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell process fixture is Unix-specific")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "docker")
	script := "#!/bin/sh\nif [ \"$2\" = wait ]; then printf '7\\n'; exit 0; fi\nexit 42\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := runContainerWait(ctx, path, "test-container")
	if err != nil {
		t.Fatalf("successful wait output was not accepted: output=%q err=%v", out, err)
	}
	if strings.TrimSpace(string(out)) != "7" {
		t.Fatalf("wait output was not preserved: got %q, want 7", out)
	}
}

func TestValidationRejectsSecretEnvironmentAndMalformedCommand(t *testing.T) {
	if err := validateEnvironment(map[string]string{"GITHUB_TOKEN": "not-for-worker"}); err == nil {
		t.Fatal("secret-like environment variable was accepted")
	}
	if err := validateEnvironment(map[string]string{"BUILD_ID": "local"}); err != nil {
		t.Fatalf("safe explicit environment rejected: %v", err)
	}
	for _, argv := range [][]string{nil, {""}, {"printf", "bad\x00arg"}} {
		if err := validateArgv(argv); err == nil {
			t.Fatalf("invalid argv was accepted: %#v", argv)
		}
	}
	if err := validateEnvironment(map[string]string{"PATH": "/tmp/attacker"}); err == nil {
		t.Fatal("worker PATH override was accepted")
	}
	for _, name := range []string{"TMPDIR", "GOTMPDIR", "GOCACHE", "GOPATH", "GOMODCACHE"} {
		if err := validateEnvironment(map[string]string{name: "/tmp/attacker"}); err == nil {
			t.Errorf("worker scratch variable %s override was accepted", name)
		}
	}
	if got := redactArgv([]string{"tool", "--token=literal-token"}, nil); strings.Contains(got[1], "literal-token") {
		t.Fatalf("command argument containing a credential was not redacted: %#v", got)
	}
}

func TestLogCaptureIsBoundedAndRedactsValues(t *testing.T) {
	buffer := &limitedBuffer{max: 8}
	_, _ = buffer.Write([]byte("0123456789"))
	if buffer.buf.String() != "01234567" || !buffer.truncated {
		t.Fatalf("bounded capture failed: %q truncated=%v", buffer.buf.String(), buffer.truncated)
	}
	got := redactLogs("token=abc123 auth Authorization: Bearer XYZ", map[string]string{"BUILD_MARKER": "abc123"})
	if strings.Contains(got, "abc123") || strings.Contains(got, "XYZ") || !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("log redaction failed: %q", got)
	}
}

func TestRunKeepsSuccessfulStdoutSeparateFromDiagnostics(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX fixture command")
	}
	dir := t.TempDir()
	script := filepath.Join(dir, "docker stdout fixture")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nprintf 'JSON_MARKER'\nprintf 'DIAGNOSTIC_MARKER' >&2\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	out, err := run(context.Background(), script, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "JSON_MARKER" {
		t.Fatalf("stderr contaminated structured stdout: %q", out)
	}
	failing := filepath.Join(dir, "docker failing fixture")
	if err := os.WriteFile(failing, []byte("#!/bin/sh\nprintf 'JSON_MARKER'\nprintf 'DIAGNOSTIC_MARKER' >&2\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	out, err = run(context.Background(), failing, nil, nil, nil)
	if err == nil || string(out) != "JSON_MARKERDIAGNOSTIC_MARKER" {
		t.Fatalf("failed command did not preserve both streams: output=%q err=%v", out, err)
	}
}

func TestDockerIntegrationRunAndCancellation(t *testing.T) {
	if os.Getenv("ALTRUFORGE_DOCKER_INTEGRATION") != "1" {
		t.Skip("set ALTRUFORGE_DOCKER_INTEGRATION=1 to exercise a live Docker Engine")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	engine := Executor{Docker: os.Getenv("ALTRUFORGE_DOCKER_CLI"), MaxLogBytes: 4096}
	preflightCtx, preflightCancel := context.WithTimeout(ctx, 30*time.Second)
	preflightStarted := time.Now()
	versionOutput, err := run(preflightCtx, engine.docker(), []string{"version", "--format", "{{.Client.Version}}|{{.Server.Version}}"}, nil, nil)
	if err != nil {
		preflightContextErr := preflightCtx.Err()
		preflightCancel()
		t.Fatalf("Docker version query before opening the run store failed after %s: %v; context=%v; output=%q", time.Since(preflightStarted), err, preflightContextErr, versionOutput)
	}
	preflightCancel()
	storePath := filepath.Join(t.TempDir(), "executor checkpoint.sqlite")
	runStore, err := store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer runStore.Close()
	runID := "run_" + strings.Repeat("0", 32)
	if _, err := runStore.Create(ctx, runID, time.Hour); err != nil {
		t.Fatal(err)
	}
	checkpointErr := errors.New("disk full")
	if _, err := engine.Prepare(ctx, testExecution(), func(context.Context, Identity) error { return checkpointErr }); !errors.Is(err, checkpointErr) {
		t.Fatalf("checkpoint failure was not propagated before worker creation: %v", err)
	}
	prepare := func(execution manifest.Execution) (*PreparedExecution, error) {
		return engine.Prepare(ctx, execution, func(_ context.Context, identity Identity) error {
			data, err := json.Marshal(identity)
			if err != nil {
				return err
			}
			eventID := "checkpoint-" + strings.ReplaceAll(execution.Image, ":", "-") + "-" + networkPolicyHash(execution.Network)[:12]
			return runStore.SaveCheckpoint(ctx, runID, data, eventID)
		})
	}
	prepared, err := prepare(testExecution())
	if err != nil {
		t.Fatal(err)
	}
	savedRun, err := runStore.Get(ctx, runID)
	if err != nil {
		t.Fatalf("identity checkpoint was not committed before Prepare returned: %v", err)
	}
	var savedIdentity Identity
	if err := json.Unmarshal(savedRun.Checkpoint, &savedIdentity); err != nil {
		t.Fatal(err)
	}
	prepared, err = Restore(savedIdentity, testExecution())
	if err != nil {
		t.Fatalf("saved compatible identity could not be restored: %v", err)
	}
	if !digestPattern.MatchString(savedIdentity.Image) || savedIdentity.Platform != "linux/"+runtime.GOARCH {
		t.Fatalf("image was not immutably pinned: %+v", savedIdentity)
	}
	goExecution := testExecution()
	goExecution.Image = "golang:1.27-alpine"
	// Compiling the first Go test binary inside Colima/QEMU is substantially
	// slower than the lightweight worker probes above. Give this fixture enough
	// bounded resources to exercise executable scratch without timing out on the
	// cold Go build cache.
	goExecution.CPUs = 2
	goExecution.MemoryMB = 2048
	goPrepared, err := prepare(goExecution)
	if err != nil {
		t.Fatal(err)
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	parent, err := os.MkdirTemp(userHome, "altruforge workspace ü ")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(parent)
	workspace, err := PrepareWorkspace(parent)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Cleanup()

	t.Setenv("HOST_ONLY", "host-canary-not-inherited")
	result, err := engine.Run(ctx, workspace, prepared, []string{"sh", "-c", "printf 'hello'; printf '%s' \"${HOST_ONLY:-missing}\"; printf '%s' \"$BUILD_MARKER\"; touch 'space ü.txt'"}, map[string]string{"BUILD_MARKER": "left|right"})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || !strings.Contains(result.Logs, "hello") || !strings.Contains(result.Logs, "missing") || !strings.Contains(result.Logs, "[REDACTED]") {
		t.Fatalf("unexpected observed result: %+v", result)
	}
	if strings.Contains(result.Logs, os.Getenv("HOST_ONLY")) {
		t.Fatal("host environment leaked into the worker")
	}
	if _, err := os.Stat(filepath.Join(workspace.Path(), "space ü.txt")); err != nil {
		t.Fatalf("worker could not write in its dedicated workspace: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workspace.Path(), "go.mod"), []byte("module scratch.example/test\n\ngo 1.23\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace.Path(), "scratch_test.go"), []byte("package scratch\n\nimport \"testing\"\n\nfunc TestScratch(t *testing.T) {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	goResult, err := engine.Run(ctx, workspace, goPrepared, []string{"go", "version"}, nil)
	if err != nil || goResult.ExitCode != 0 || !strings.Contains(goResult.Logs, "go version") {
		t.Fatalf("pinned image environment did not support its declared tool: result=%+v err=%v", goResult, err)
	}
	goTestResult, err := engine.Run(ctx, workspace, goPrepared, []string{"go", "test", "./..."}, nil)
	if err != nil || goTestResult.ExitCode != 0 || !strings.Contains(goTestResult.Logs, "scratch.example/test") {
		t.Fatalf("Go test binary did not execute from controlled workspace scratch: result=%+v err=%v", goTestResult, err)
	}
	networkResult, err := engine.Run(ctx, workspace, prepared, []string{"sh", "-c", "command -v wget >/dev/null || exit 9; if wget -T 2 -q -O /dev/null https://example.com; then exit 8; else exit 0; fi"}, nil)
	if err != nil || networkResult.ExitCode != 0 {
		t.Fatalf("network-denied worker unexpectedly reached the internet: result=%+v err=%v", networkResult, err)
	}
	allowExecution := testExecution()
	allowExecution.Network = manifest.Network{Mode: "allowlist", AllowHosts: []string{"example.com"}}
	allowPrepared, err := prepare(allowExecution)
	if err != nil {
		t.Fatalf("prepare enforceable allow-list: %v", err)
	}
	allowlistResult, err := engine.Run(ctx, workspace, allowPrepared, []string{"sh", "-c", "wget -T 20 -q -O /dev/null http://example.com || exit 10; echo allowlist_allowed_host_ok; if wget -T 5 -q -O /dev/null http://example.org; then exit 11; fi; echo allowlist_denied_host_ok; unset HTTP_PROXY HTTPS_PROXY http_proxy https_proxy ALL_PROXY all_proxy; if wget -T 3 -q -O /dev/null http://1.1.1.1; then exit 12; fi; echo allowlist_direct_egress_denied; command -v nslookup >/dev/null || exit 14; if nslookup example.com 127.0.0.11; then exit 13; fi; echo allowlist_external_dns_denied"}, nil)
	if err != nil || allowlistResult.ExitCode != 0 || !strings.Contains(allowlistResult.Logs, "allowlist_allowed_host_ok") || !strings.Contains(allowlistResult.Logs, "allowlist_denied_host_ok") || !strings.Contains(allowlistResult.Logs, "allowlist_direct_egress_denied") || !strings.Contains(allowlistResult.Logs, "allowlist_external_dns_denied") {
		t.Fatalf("allow-list enforcement did not pass all outbound probes: result=%+v err=%v", allowlistResult, err)
	}

	cancelCtx, cancelRun := context.WithTimeout(ctx, 15*time.Second)
	defer cancelRun()
	cancelResult, cancelErr := engine.Run(cancelCtx, workspace, prepared, []string{"sh", "-c", "sleep 60 & wait"}, nil)
	if cancelErr == nil || !cancelResult.TimedOut {
		t.Fatalf("expected timed out, terminated job; result=%+v err=%v", cancelResult, cancelErr)
	}
	if _, err := run(ctx, engine.docker(), []string{"container", "inspect", cancelResult.ContainerID}, nil, nil); err == nil {
		t.Fatal("cancelled worker container still exists after cleanup")
	}
}

func testExecution() manifest.Execution {
	return manifest.Execution{
		Backend:  "docker",
		Image:    "busybox:latest",
		Platform: "linux/" + runtime.GOARCH,
		Network:  manifest.Network{Mode: "deny", AllowHosts: []string{}},
		CPUs:     1,
		MemoryMB: 512,
	}
}
