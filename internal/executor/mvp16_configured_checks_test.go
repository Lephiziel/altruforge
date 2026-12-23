package executor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/store"
)

var mvp16SignedURLValue = regexp.MustCompile(`(?i)([?&](?:signature|googleaccessid|x-goog-signature|x-amz-signature)=)[^&\s]+`)
var mvp16CommitID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

type mvp16CheckRecord struct {
	Identity             Identity  `json:"identity"`
	CheckID              string    `json:"check_id"`
	Argv                 []string  `json:"argv"`
	Required             bool      `json:"required"`
	StartedAt            time.Time `json:"started_at"`
	FinishedAt           time.Time `json:"finished_at"`
	ExitCode             *int      `json:"exit_code"`
	TimedOut             bool      `json:"timed_out"`
	ExecutorError        string    `json:"executor_error,omitempty"`
	RedactedStdoutStderr string    `json:"redacted_stdout_stderr"`
	ExecutorLogsSHA256   string    `json:"executor_logs_sha256,omitempty"`
	LogsTruncated        bool      `json:"logs_truncated"`
}

// TestMVP16ConfiguredProjectChecks is an opt-in acceptance runner for an
// actual project manifest. Each Executor.Run creates a new worker with fresh,
// container-local Go module/build caches; no host cache is mounted.
//
// Run with:
//
//	ALTRUFORGE_MVP16_MANIFEST=.altruforge/project.yaml \
//	ALTRUFORGE_MVP16_SOURCE=. \
//	ALTRUFORGE_MVP16_BASE="$(git rev-parse HEAD)" \
//	go test ./internal/executor -run '^TestMVP16ConfiguredProjectChecks$' -count=1 -v
func TestMVP16ConfiguredProjectChecks(t *testing.T) {
	manifestPath := os.Getenv("ALTRUFORGE_MVP16_MANIFEST")
	sourceDir := os.Getenv("ALTRUFORGE_MVP16_SOURCE")
	base := os.Getenv("ALTRUFORGE_MVP16_BASE")
	if manifestPath == "" && sourceDir == "" && base == "" {
		t.Skip("set ALTRUFORGE_MVP16_MANIFEST, ALTRUFORGE_MVP16_SOURCE, and ALTRUFORGE_MVP16_BASE to run configured checks in Docker")
	}
	if manifestPath == "" || sourceDir == "" || !mvp16CommitID.MatchString(base) {
		t.Fatal("manifest, source directory, and full immutable base revision are required")
	}

	manifestPath, err := filepath.Abs(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	sourceDir, err = filepath.Abs(sourceDir)
	if err != nil {
		t.Fatal(err)
	}
	configFile, err := os.Open(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	project, err := manifest.Load(configFile, sourceDir, base, manifest.ContributorLimits{})
	closeErr := configFile.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if len(project.Manifest.Checks) == 0 {
		t.Fatal("project manifest has no configured checks")
	}

	runID := "run_" + randomMVP16ID(t)
	parent := filepath.Join(t.TempDir(), "Altruforge configured checks Ω ")
	if err := os.Mkdir(parent, 0o700); err != nil {
		t.Fatal(err)
	}
	workspace, err := PrepareWorkspace(parent)
	if err != nil {
		t.Fatal(err)
	}
	workspacePath := workspace.Path()
	cleanupDone := false
	defer func() {
		if cleanupDone {
			return
		}
		if err := workspace.Cleanup(); err != nil {
			t.Errorf("workspace cleanup failed during test exit: %v", err)
		}
		if err := os.Remove(parent); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Errorf("workspace parent cleanup failed during test exit: %v", err)
		}
		if err := assertMVP16DockerCleanup(runID); err != nil {
			t.Errorf("Docker cleanup not verified during test exit: %v", err)
		}
	}()
	prepared, identity, closeStore := prepareMVP16Execution(t, runID, project.Manifest.Execution)
	defer closeStore()
	copyMVP16Project(t, sourceDir, workspacePath)

	failed := false
	for _, check := range project.Manifest.Checks {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(check.TimeoutSeconds)*time.Second)
		started := time.Now().UTC()
		result, runErr := (Executor{Docker: os.Getenv("ALTRUFORGE_DOCKER_CLI"), RunID: runID, MaxLogBytes: 64 << 10}).Run(ctx, workspace, prepared, check.Argv, nil)
		finished := time.Now().UTC()
		cancel()

		record := mvp16CheckRecord{
			Identity: identity, CheckID: check.ID, Argv: append([]string(nil), check.Argv...),
			Required: check.Required, StartedAt: started, FinishedAt: finished,
			TimedOut: result.TimedOut, ExecutorError: sanitizeMVP16Output(errorString(runErr)),
			RedactedStdoutStderr: sanitizeMVP16Output(result.Logs),
			ExecutorLogsSHA256:   result.LogsHash, LogsTruncated: result.Truncated,
		}
		if runErr == nil || result.ContainerID != "" {
			exitCode := result.ExitCode
			record.ExitCode = &exitCode
		}
		encoded, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		t.Log(string(encoded))
		if runErr != nil || check.Required && (record.ExitCode == nil || *record.ExitCode != 0 || result.TimedOut) {
			failed = true
		}
	}

	if err := workspace.Cleanup(); err != nil {
		t.Errorf("workspace cleanup failed: %v", err)
		failed = true
	}
	if _, err := os.Stat(workspacePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("workspace remains after cleanup: %s (%v)", workspacePath, err)
		failed = true
	}
	if err := os.Remove(parent); err != nil {
		t.Errorf("workspace parent cleanup failed: %v", err)
		failed = true
	}
	if err := assertMVP16DockerCleanup(runID); err != nil {
		t.Errorf("Docker cleanup not verified: %v", err)
		failed = true
	}
	cleanupDone = true
	if failed {
		t.Fail()
	}
}

func prepareMVP16Execution(t *testing.T, runID string, execution manifest.Execution) (*PreparedExecution, Identity, func()) {
	t.Helper()
	storePath := filepath.Join(t.TempDir(), "mvp16-checkpoint.sqlite")
	runStore, err := store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	if _, err := runStore.Create(ctx, runID, 20*time.Minute); err != nil {
		cancel()
		_ = runStore.Close()
		t.Fatal(err)
	}
	engine := Executor{Docker: os.Getenv("ALTRUFORGE_DOCKER_CLI"), RunID: runID, MaxLogBytes: 64 << 10}
	prepared, err := engine.Prepare(ctx, execution, func(checkpointCtx context.Context, identity Identity) error {
		data, err := json.Marshal(identity)
		if err != nil {
			return err
		}
		return runStore.SaveCheckpoint(checkpointCtx, runID, data, "mvp16-executor-identity")
	})
	if err != nil {
		cancel()
		_ = runStore.Close()
		t.Fatal(err)
	}
	return prepared, prepared.identity, func() {
		cancel()
		if err := runStore.Close(); err != nil {
			t.Errorf("close executor checkpoint store: %v", err)
		}
	}
}

func copyMVP16Project(t *testing.T, source, destination string) {
	t.Helper()
	top, gitErr := exec.Command("git", "-C", source, "rev-parse", "--show-toplevel").Output()
	if gitErr == nil && filepath.Clean(strings.TrimSpace(string(top))) == filepath.Clean(source) {
		tracked, err := exec.Command("git", "-C", source, "ls-files", "-z", "--cached").Output()
		if err != nil {
			t.Fatalf("list tracked acceptance source files: %v", err)
		}
		for _, name := range strings.Split(string(tracked), "\x00") {
			if name == "" {
				continue
			}
			if err := copyMVP16File(source, destination, name); err != nil {
				t.Fatal(err)
			}
		}
		return
	}
	err := filepath.WalkDir(source, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in acceptance source: %s", rel)
		}
		if entry.IsDir() && (entry.Name() == ".git" || entry.Name() == "dist" || entry.Name() == "node_modules") {
			return filepath.SkipDir
		}
		return copyMVP16File(source, destination, rel)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func copyMVP16File(source, destination, rel string) error {
	if filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("acceptance source path escapes root: %s", rel)
	}
	target := filepath.Join(destination, rel)
	sourcePath := filepath.Join(source, rel)
	info, err := os.Lstat(sourcePath)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() && !info.IsDir() {
		return fmt.Errorf("unsupported file type in acceptance source: %s", rel)
	}
	if info.IsDir() {
		return os.MkdirAll(target, info.Mode().Perm())
	}
	data, err := os.ReadFile(sourcePath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return err
	}
	return os.WriteFile(target, data, info.Mode().Perm())
}

func assertMVP16DockerCleanup(runID string) error {
	docker := os.Getenv("ALTRUFORGE_DOCKER_CLI")
	if docker == "" {
		docker = "docker"
	}
	for _, args := range [][]string{
		{"container", "ls", "--all", "--quiet", "--filter", "label=com.altruforge.run=" + runID},
		{"network", "ls", "--quiet", "--filter", "label=com.altruforge.run=" + runID},
	} {
		output, err := exec.Command(docker, args...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("docker %s: %w: %s", strings.Join(args, " "), err, sanitizeMVP16Output(string(output)))
		}
		if strings.TrimSpace(string(output)) != "" {
			return fmt.Errorf("owned Docker resources remain after run: %s", sanitizeMVP16Output(string(output)))
		}
	}
	return nil
}

func randomMVP16ID(t *testing.T) string {
	t.Helper()
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(data[:])
}

func sanitizeMVP16Output(value string) string {
	return mvp16SignedURLValue.ReplaceAllString(value, "${1}[REDACTED]")
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
