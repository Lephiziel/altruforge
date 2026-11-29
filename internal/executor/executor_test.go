package executor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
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

func TestIdentityCompatibilityRequiresExactPinnedPolicy(t *testing.T) {
	execution := testExecution()
	identity := Identity{
		Image:        "docker.io/library/busybox@sha256:" + strings.Repeat("a", 64),
		ImageDigest:  "sha256:" + strings.Repeat("a", 64),
		Platform:     execution.Platform,
		DockerClient: "29.10.0",
		DockerServer: "29.10.0",
		CPUs:         execution.CPUs,
		MemoryMB:     execution.MemoryMB,
		NetworkMode:  execution.Network.Mode,
	}
	if !identity.Compatible(execution) {
		t.Fatal("expected identical execution policy to be compatible")
	}
	execution.MemoryMB++
	if identity.Compatible(execution) {
		t.Fatal("memory policy change must invalidate a pinned identity")
	}
	execution = testExecution()
	execution.Network.Mode = "allowlist"
	if identity.Compatible(execution) {
		t.Fatal("unsupported network policy must not resume")
	}
}

func TestResolveFailsClosedForNetworkAllowlist(t *testing.T) {
	execution := testExecution()
	execution.Network = manifest.Network{Mode: "allowlist", AllowHosts: []string{"proxy.golang.org"}}
	if _, err := (Executor{Docker: "must-not-be-called"}).Resolve(context.Background(), execution); err == nil || !strings.Contains(err.Error(), "cannot enforce network allowlists") {
		t.Fatalf("expected fail-closed allowlist error, got %v", err)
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

func TestDockerIntegrationRunAndCancellation(t *testing.T) {
	if os.Getenv("ALTRUFORGE_DOCKER_INTEGRATION") != "1" {
		t.Skip("set ALTRUFORGE_DOCKER_INTEGRATION=1 to exercise a live Docker Engine")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	engine := Executor{MaxLogBytes: 4096}
	t.Setenv("HOST_ONLY", "host-canary-not-inherited")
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
			eventID := "checkpoint-" + strings.ReplaceAll(execution.Image, ":", "-")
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

	result, err := engine.Run(ctx, workspace, prepared, []string{"sh", "-c", "printf 'hello'; printf '%s' \"${HOST_ONLY:-missing}\"; printf '%s' \"$BUILD_MARKER\"; touch 'space ü.txt'"}, map[string]string{"BUILD_MARKER": "marker-to-redact"})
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
	goResult, err := engine.Run(ctx, workspace, goPrepared, []string{"go", "version"}, nil)
	if err != nil || goResult.ExitCode != 0 || !strings.Contains(goResult.Logs, "go version") {
		t.Fatalf("pinned image environment did not support its declared tool: result=%+v err=%v", goResult, err)
	}
	networkResult, err := engine.Run(ctx, workspace, prepared, []string{"sh", "-c", "command -v wget >/dev/null || exit 9; if wget -T 2 -q -O /dev/null https://example.com; then exit 8; else exit 0; fi"}, nil)
	if err != nil || networkResult.ExitCode != 0 {
		t.Fatalf("network-denied worker unexpectedly reached the internet: result=%+v err=%v", networkResult, err)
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
