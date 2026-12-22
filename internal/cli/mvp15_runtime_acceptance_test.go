package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/store"
)

const mvp15DockerAcceptance = "ALTRUFORGE_MVP15_DOCKER_ACCEPTANCE"

type mvp15DockerFixture struct {
	root       string
	config     string
	binDir     string
	codexHome  string
	githubDir  string
	repository string
	source     string
	base       string
	policy     string
	env        map[string]string
	testExe    string
	docker     string
	children   []*exec.Cmd
}

type mvp15LockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (b *mvp15LockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *mvp15LockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type mvp15ContainerObservation struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	PID    int    `json:"pid"`
	Top    string `json:"top"`
	Logs   string `json:"logs"`
}

type mvp15DurableObservation struct {
	RunID         string   `json:"run_id"`
	State         string   `json:"state"`
	Attempts      int      `json:"attempts"`
	ResumePhase   string   `json:"resume_phase,omitempty"`
	TaskID        string   `json:"task_id,omitempty"`
	RecoveredFrom string   `json:"recovered_from,omitempty"`
	BaseCommit    string   `json:"base_commit,omitempty"`
	Policy        string   `json:"policy_digest,omitempty"`
	ImageDigest   string   `json:"image_digest,omitempty"`
	Events        []string `json:"events"`
	Effects       []string `json:"side_effects"`
}

func TestMVP15DockerStopTerminatesActiveWorker(t *testing.T) {
	f := newMVP15DockerFixture(t, "docker-acceptance")
	run, stdout, stderr := f.startRun(t)
	f.releaseImplementationAfterHoldingWorker(t, run, stdout, stderr)
	container := f.waitForWorker(t, runIDFromStore(t, f))
	runID := runIDFromStore(t, f)
	before := f.durable(t, runID)

	stop := runAcceptanceCLIWithEnv(t, f.testExe, f.config, f.binDir, []string{"stop", runID, "--json"}, f.env)
	if stop.code != 0 || !strings.Contains(stop.stdout, `"state":"cancelled"`) ||
		!strings.Contains(stop.stdout, `"cancelled":true`) ||
		!strings.Contains(stop.stdout, `"termination_confirmed":true`) {
		t.Fatalf("stop did not confirm terminal cancellation: code=%d stdout=%q stderr=%q", stop.code, stop.stdout, stop.stderr)
	}
	if err := run.Wait(); err == nil {
		t.Fatal("stopped CLI unexpectedly exited successfully")
	} else {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) || exitErr.ExitCode() != 130 {
			t.Fatalf("stopped CLI exit=%v, want 130", err)
		}
	}
	if remaining := f.workerIDs(t, runID); len(remaining) != 0 {
		t.Fatalf("Docker worker remains after stop: %v", remaining)
	}
	after := f.durable(t, runID)
	if after.State != string(store.Cancelled) {
		t.Fatalf("durable stop state=%q, want cancelled", after.State)
	}
	resume := runAcceptanceCLIWithEnv(t, f.testExe, f.config, f.binDir, []string{"resume", runID, "--json"}, f.env)
	if resume.code != 2 || !strings.Contains(resume.stdout, `"code":2`) {
		t.Fatalf("terminal cancelled run was resumable: code=%d stdout=%q stderr=%q", resume.code, resume.stdout, resume.stderr)
	}
	f.writeScenarioEvidence(t, "stop-active-docker-worker", map[string]any{
		"commands": [][]string{
			{"altruforge", "run", f.repository, "--max-duration=60s", "--max-attempts=1", "--json"},
			{"altruforge", "stop", runID, "--json"},
			{"altruforge", "resume", runID, "--json"},
		},
		"run_stdout": stdout.String(), "run_stderr": stderr.String(),
		"stop_stdout": stop.stdout, "stop_stderr": stop.stderr,
		"resume_stdout": resume.stdout, "resume_stderr": resume.stderr,
		"worker_before_stop": container, "workers_after_stop": f.workerIDs(t, runID),
		"durable_before_stop": before, "durable_after_stop": after,
		"result": "passed",
	})
}

func TestMVP15DockerCrashRecoveryAndExplicitResume(t *testing.T) {
	f := newMVP15DockerFixture(t, "docker-acceptance")
	run, stdout, stderr := f.startRun(t)
	f.releaseImplementationAfterHoldingWorker(t, run, stdout, stderr)
	runID := runIDFromStore(t, f)
	oldContainer := f.waitForWorker(t, runID)
	before := f.durable(t, runID)
	if before.State != string(store.Verifying) || before.TaskID != "github:"+f.repository+"#9" ||
		before.BaseCommit != f.base || before.Policy != f.policy || before.ImageDigest == "" {
		t.Fatalf("active worker lacks a durable pinned verification checkpoint: %+v", before)
	}

	if err := run.Process.Kill(); err != nil {
		t.Fatalf("crash active CLI process: %v", err)
	}
	if err := run.Wait(); err == nil {
		t.Fatal("crashed CLI unexpectedly exited successfully")
	}
	stillRunning := f.inspectWorker(t, oldContainer.ID)
	if stillRunning.Status != "running" {
		t.Fatalf("worker did not survive abrupt CLI death for recovery test: %+v", stillRunning)
	}
	crashedState := f.durable(t, runID)
	if crashedState.State != string(store.Verifying) {
		t.Fatalf("abrupt CLI death changed durable active state before recovery: %+v", crashedState)
	}

	resume, resumeOut, resumeErr := f.startCLI(t, []string{"resume", runID, "--json"})
	// Resume must remove the abandoned worker before launching its verification
	// retry. If both are visible at once, stale cleanup raced new work.
	newContainer := f.waitForReplacementWorker(t, runID, oldContainer.ID)
	if _, err := f.dockerOutput("container", "inspect", oldContainer.ID); err == nil {
		_ = resume.Process.Kill()
		_ = resume.Wait()
		t.Fatal("abandoned Docker worker still exists after resume began")
	}
	if err := os.WriteFile(filepath.Join(f.config, "altruforge", "workspaces", runID, ".git", "mvp15-worker-release"), []byte("release\n"), 0600); err != nil {
		_ = resume.Process.Kill()
		_ = resume.Wait()
		t.Fatalf("release resumed Docker worker: %v", err)
	}
	resumeErrWait := resume.Wait()
	if resumeErrWait == nil {
		t.Fatal("fixture-blocked independent review unexpectedly published successfully")
	}
	resumeResult := acceptanceProcessResult{code: 0, stdout: resumeOut.String(), stderr: resumeErr.String()}
	var exitErr *exec.ExitError
	if errors.As(resumeErrWait, &exitErr) {
		resumeResult.code = exitErr.ExitCode()
	}
	if resumeResult.code != 5 {
		t.Fatalf("resumed verification exit=%d, want controlled review block 5; stdout=%q stderr=%q err=%v",
			resumeResult.code, resumeResult.stdout, resumeResult.stderr, resumeErrWait)
	}
	if remaining := f.workerIDs(t, runID); len(remaining) != 0 {
		t.Fatalf("worker remains after resumed verification: %v", remaining)
	}
	after := f.durable(t, runID)
	if after.TaskID != before.TaskID || after.BaseCommit != before.BaseCommit ||
		after.Policy != before.Policy || after.ImageDigest != before.ImageDigest {
		t.Fatalf("recovery/resume changed task or pinned identities: before=%+v after=%+v", before, after)
	}
	if countEvent(after.Events, "task.selected") != 1 || after.RecoveredFrom != string(store.Verifying) {
		t.Fatalf("recovery reselected task or omitted recovered-from state: %+v", after)
	}
	if countEffect(after.Effects, "github_task_lease") != 1 {
		t.Fatalf("recovery duplicated or lost the task lease effect: %+v", after.Effects)
	}
	if hasEffect(after.Effects, "draft_pr") {
		t.Fatalf("recovery created publication intent: %+v", after.Effects)
	}
	f.writeScenarioEvidence(t, "crash-recovery-active-docker-worker", map[string]any{
		"commands": [][]string{
			{"altruforge", "run", f.repository, "--max-duration=60s", "--max-attempts=1", "--json"},
			{"kill", "active run CLI process"},
			{"altruforge", "resume", runID, "--json"},
		},
		"run_stdout": stdout.String(), "run_stderr": stderr.String(),
		"resume_stdout": resumeResult.stdout, "resume_stderr": resumeResult.stderr,
		"old_worker_before_crash": oldContainer, "old_worker_after_crash": stillRunning,
		"resumed_worker": newContainer, "workers_after_resume": f.workerIDs(t, runID),
		"durable_before_crash": before, "durable_after_crash_before_recovery": crashedState,
		"durable_after_resume": after, "result": "passed",
	})
}

func TestMVP15ControlledAuthenticationRejectionThroughCLI(t *testing.T) {
	f := newMVP15DockerFixture(t, "auth-rejection")
	result := runAcceptanceCLIWithEnv(t, f.testExe, f.config, f.binDir,
		[]string{"run", f.repository, "--max-duration=60s", "--max-attempts=1", "--json"}, f.env)
	runID := runIDFromStore(t, f)
	state := f.durable(t, runID)
	if result.code != 4 || state.State != string(store.Blocked) {
		t.Fatalf("controlled auth rejection result: exit=%d state=%s stdout=%q stderr=%q", result.code, state.State, result.stdout, result.stderr)
	}
	if state.TaskID != "github:"+f.repository+"#9" || state.BaseCommit != f.base ||
		state.Policy != f.policy || state.ImageDigest == "" || state.ResumePhase != "implementation" {
		t.Fatalf("auth block failed to retain selected task/checkpoint identities: %+v", state)
	}
	if strings.Contains(result.stdout+result.stderr, "ACCEPTANCE_SECRET_MUST_NOT_LEAK") {
		t.Fatal("controlled provider credential marker leaked in CLI output")
	}
	if hasEffect(state.Effects, "draft_pr") || countEffect(state.Effects, "github_task_lease") != 1 {
		t.Fatalf("auth rejection created publication intent or duplicated claim side effect: %+v", state.Effects)
	}
	providerCalls, err := os.ReadFile(filepath.Join(f.codexHome, "provider-calls.log"))
	if err != nil || strings.TrimSpace(string(providerCalls)) != "turn/start:implementation" {
		t.Fatalf("unexpected provider calls or fallback: calls=%q err=%v", providerCalls, err)
	}
	if workers := f.workerIDs(t, runID); len(workers) != 0 {
		t.Fatalf("auth rejection unexpectedly started Docker worker: %v", workers)
	}
	f.writeScenarioEvidence(t, "controlled-auth-rejection-cli", map[string]any{
		"commands": [][]string{{"altruforge", "run", f.repository, "--max-duration=60s", "--max-attempts=1", "--json"}},
		"stdout":   result.stdout, "stderr": result.stderr, "provider_calls": string(providerCalls),
		"durable_after_auth_rejection": state, "workers": f.workerIDs(t, runID),
		"billing_fallback": "not available in this CLI/provider adapter; controlled fixture observed only the Codex app-server call",
		"result":           "passed",
	})
}

func newMVP15DockerFixture(t *testing.T, mode string) *mvp15DockerFixture {
	t.Helper()
	if os.Getenv(mvp15DockerAcceptance) != "1" {
		t.Skip("set " + mvp15DockerAcceptance + "=1 to run real Docker CLI acceptance scenarios")
	}
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("MVP-15 Docker lifecycle scenarios require the supported Linux amd64 route")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal("real Docker CLI is required: ", err)
	}
	if output, err := exec.Command(docker, "version", "--format", "{{.Server.Version}}").CombinedOutput(); err != nil {
		t.Fatalf("real Docker Engine is unavailable: %v: %s", err, output)
	}
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	f := &mvp15DockerFixture{
		root: root, config: filepath.Join(root, "config"), binDir: filepath.Join(root, "bin"),
		codexHome: filepath.Join(root, "codex-home"), githubDir: filepath.Join(root, "github"),
		repository: "acceptance/test", source: filepath.Join(root, "source"),
		testExe: testExe, docker: docker,
	}
	t.Cleanup(func() {
		for _, child := range f.children {
			if child.Process != nil && child.ProcessState == nil {
				_ = child.Process.Kill()
				_ = child.Wait()
			}
		}
		db, openErr := store.Open(filepath.Join(f.config, "altruforge", "runs.sqlite"))
		if openErr != nil {
			return
		}
		defer db.Close()
		runs, listErr := db.List(context.Background())
		if listErr != nil {
			return
		}
		for _, run := range runs {
			output, listErr := f.dockerOutput("container", "ls", "--all", "--quiet", "--no-trunc",
				"--filter", "label=com.altruforge.managed=true",
				"--filter", "label=com.altruforge.run="+run.ID,
				"--filter", "label=com.altruforge.kind=worker")
			if listErr != nil {
				continue
			}
			ids := strings.Fields(string(output))
			if len(ids) != 0 {
				args := append([]string{"container", "rm", "--force"}, ids...)
				_, _ = f.dockerOutput(args...)
			}
		}
	})
	for _, path := range []string{f.binDir, f.codexHome, f.githubDir} {
		if err = os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	f.source = createAcceptanceRepository(t, f.source, f.repository, realGit)
	f.configureProject(t, realGit)
	manifestRaw, err := os.ReadFile(filepath.Join(f.source, ".altruforge", "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	gitOutput, err := exec.Command(realGit, "-C", f.source, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	f.base = strings.TrimSpace(string(gitOutput))
	effective, err := manifest.Load(strings.NewReader(string(manifestRaw)), f.source, f.base, manifest.ContributorLimits{})
	if err != nil {
		t.Fatal(err)
	}
	f.policy = "sha256:" + effective.PolicyDigest
	for _, name := range []string{"gh", "codex", "git"} {
		if err = copyExecutable(testExe, filepath.Join(f.binDir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(f.codexHome, "acceptance-mode"), []byte(mode), 0600); err != nil {
		t.Fatal(err)
	}
	f.env = map[string]string{
		"ALTRUFORGE_ACCEPTANCE_STUB":              "1",
		"ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY":   f.repository,
		"ALTRUFORGE_ACCEPTANCE_SOURCE_REPOSITORY": f.source,
		"ALTRUFORGE_ACCEPTANCE_REAL_GIT":          realGit,
		"ALTRUFORGE_ACCEPTANCE_GITHUB_DIR":        f.githubDir,
		"ALTRUFORGE_ACCEPTANCE_AUTO_LEASE":        "1",
		"ALTRUFORGE_ACCEPTANCE_LEASE_BASE":        f.base,
		"ALTRUFORGE_ACCEPTANCE_LEASE_POLICY":      f.policy,
		"CODEX_HOME":                              f.codexHome,
	}
	return f
}

func (f *mvp15DockerFixture) configureProject(t *testing.T, gitBin string) {
	t.Helper()
	path := filepath.Join(f.source, ".altruforge", "project.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	start := strings.Index(text, "execution:\n")
	end := strings.Index(text, "limits:\n")
	if start < 0 || end <= start {
		t.Fatal("acceptance project manifest layout changed")
	}
	replacement := `execution:
  backend: docker
  image: docker.io/library/golang:1.27
  platform: linux/amd64
  network:
    mode: deny
    allow_hosts: []
  cpus: 1
  memory_mb: 512
checks:
- id: lifecycle-worker
  argv:
  - /bin/sh
  - -c
  - |
    printf '%s\n' "$$" > .git/mvp15-worker-pid
    echo "mvp15 controlled worker active"
    while [ ! -e .git/mvp15-worker-release ]; do sleep 0.1; done
    exit 0
  timeout_seconds: 300
  required: true
`
	text = text[:start] + replacement + text[end:]
	if err = os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"add", ".altruforge/project.yaml"},
		{"commit", "-m", "Configure controlled Docker lifecycle acceptance"},
	} {
		cmd := exec.Command(gitBin, append([]string{"-C", f.source}, args...)...)
		if output, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), runErr, output)
		}
	}
}

func (f *mvp15DockerFixture) startRun(t *testing.T) (*exec.Cmd, *mvp15LockedBuffer, *mvp15LockedBuffer) {
	t.Helper()
	cmd, stdout, stderr := f.startCLI(t, []string{"run", f.repository, "--max-duration=60s", "--max-attempts=1", "--json"})
	ready := filepath.Join(f.codexHome, "implementation-ready")
	deadline := time.Now().Add(60 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			return cmd, stdout, stderr
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("CLI did not reach controlled implementation checkpoint: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (f *mvp15DockerFixture) startCLI(t *testing.T, args []string) (*exec.Cmd, *mvp15LockedBuffer, *mvp15LockedBuffer) {
	t.Helper()
	encoded, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_CHILD": "1",
		"ALTRUFORGE_ACCEPTANCE_ARGS":  string(encoded),
		"XDG_CONFIG_HOME":             f.config,
		"PATH":                        acceptanceStubPath(f.binDir),
	}
	for key, value := range f.env {
		env[key] = value
	}
	cmd := exec.Command(f.testExe)
	cmd.Env = filteredEnvironment(os.Environ(), env)
	stdout, stderr := new(mvp15LockedBuffer), new(mvp15LockedBuffer)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	f.children = append(f.children, cmd)
	return cmd, stdout, stderr
}

func (f *mvp15DockerFixture) releaseImplementationAfterHoldingWorker(t *testing.T, cmd *exec.Cmd, stdout, stderr *mvp15LockedBuffer) {
	t.Helper()
	runID := runIDFromStore(t, f)
	workspace := filepath.Join(f.config, "altruforge", "workspaces", runID)
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(workspace, ".git")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("prepared workspace not found: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := os.WriteFile(filepath.Join(f.codexHome, "continue-implementation"), []byte("continue\n"), 0600); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal(err)
	}
}

func (f *mvp15DockerFixture) waitForWorker(t *testing.T, runID string) mvp15ContainerObservation {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		ids := f.workerIDs(t, runID)
		if len(ids) == 1 {
			obs := f.inspectWorker(t, ids[0])
			if obs.Status == "running" {
				return obs
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("real Docker worker did not become active for run %s", runID)
	return mvp15ContainerObservation{}
}

func (f *mvp15DockerFixture) waitForReplacementWorker(t *testing.T, runID, oldID string) mvp15ContainerObservation {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		ids := f.workerIDs(t, runID)
		if len(ids) > 1 {
			t.Fatalf("resume started a new worker before stale cleanup: old=%s all=%v", oldID, ids)
		}
		if len(ids) == 1 && ids[0] != oldID {
			obs := f.inspectWorker(t, ids[0])
			if obs.Status == "running" {
				return obs
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("resumed verification worker did not start for run %s", runID)
	return mvp15ContainerObservation{}
}

func (f *mvp15DockerFixture) workerIDs(t *testing.T, runID string) []string {
	t.Helper()
	output, err := f.dockerOutput("container", "ls", "--all", "--quiet",
		"--no-trunc",
		"--filter", "label=com.altruforge.managed=true",
		"--filter", "label=com.altruforge.run="+runID,
		"--filter", "label=com.altruforge.kind=worker")
	if err != nil {
		t.Fatalf("list worker containers for run %s: %v", runID, err)
	}
	ids := make([]string, 0)
	for _, id := range strings.Fields(string(output)) {
		if id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (f *mvp15DockerFixture) inspectWorker(t *testing.T, id string) mvp15ContainerObservation {
	t.Helper()
	format := `{{.Id}}|{{.State.Status}}|{{.State.Pid}}`
	raw, err := f.dockerOutput("container", "inspect", "--format", format, id)
	if err != nil {
		t.Fatalf("inspect Docker worker %s: %v", id, err)
	}
	parts := strings.SplitN(strings.TrimSpace(string(raw)), "|", 3)
	if len(parts) != 3 {
		t.Fatalf("malformed Docker worker inspect: %q", raw)
	}
	pid := 0
	_, _ = fmt.Sscanf(parts[2], "%d", &pid)
	top, _ := f.dockerOutput("container", "top", id)
	logs, _ := f.dockerOutput("container", "logs", id)
	return mvp15ContainerObservation{ID: parts[0], Status: parts[1], PID: pid, Top: string(top), Logs: string(logs)}
}

func (f *mvp15DockerFixture) dockerOutput(args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.docker, args...)
	return cmd.CombinedOutput()
}

func runIDFromStore(t *testing.T, f *mvp15DockerFixture) string {
	t.Helper()
	db, err := store.Open(filepath.Join(f.config, "altruforge", "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runs, err := db.List(t.Context())
	if err != nil || len(runs) != 1 {
		t.Fatalf("expected one durable run: %+v err=%v", runs, err)
	}
	return runs[0].ID
}

func (f *mvp15DockerFixture) durable(t *testing.T, runID string) mvp15DurableObservation {
	t.Helper()
	db, err := store.Open(filepath.Join(f.config, "altruforge", "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run, err := db.Get(t.Context(), runID)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint struct {
		ResumePhase string `json:"resume_phase"`
		TaskID      string `json:"task_id"`
		Base        string `json:"base"`
		Policy      string `json:"policy"`
		Selection   struct {
			TaskID string `json:"task_id"`
		} `json:"selection"`
		Prepared struct {
			Executor struct {
				ImageDigest string `json:"image_digest"`
			} `json:"execution_identity"`
		} `json:"prepared_data"`
	}
	_ = json.Unmarshal(run.Checkpoint, &checkpoint)
	if checkpoint.TaskID == "" {
		checkpoint.TaskID = checkpoint.Selection.TaskID
	}
	events, err := db.Events(t.Context(), runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	eventNames := make([]string, 0, len(events))
	recoveredFrom := ""
	for _, event := range events {
		eventNames = append(eventNames, event.Type)
		var data struct {
			RecoveredFrom string `json:"recovered_from"`
		}
		if json.Unmarshal(event.Data, &data) == nil && data.RecoveredFrom != "" {
			recoveredFrom = data.RecoveredFrom
		}
	}
	effects, err := db.SideEffects(t.Context(), runID)
	if err != nil {
		t.Fatal(err)
	}
	effectNames := make([]string, 0, len(effects))
	for _, effect := range effects {
		effectNames = append(effectNames, effect.Kind+":"+effect.Status)
	}
	return mvp15DurableObservation{
		RunID: run.ID, State: string(run.State), Attempts: run.Attempts,
		ResumePhase: checkpoint.ResumePhase, TaskID: checkpoint.TaskID, RecoveredFrom: recoveredFrom,
		BaseCommit: checkpoint.Base, Policy: checkpoint.Policy,
		ImageDigest: checkpoint.Prepared.Executor.ImageDigest,
		Events:      eventNames, Effects: effectNames,
	}
}

func countEvent(events []string, name string) int {
	n := 0
	for _, event := range events {
		if event == name {
			n++
		}
	}
	return n
}

func hasEffect(effects []string, kind string) bool {
	for _, effect := range effects {
		if strings.HasPrefix(effect, kind+":") {
			return true
		}
	}
	return false
}

func countEffect(effects []string, kind string) int {
	n := 0
	for _, effect := range effects {
		if strings.HasPrefix(effect, kind+":") {
			n++
		}
	}
	return n
}

func (f *mvp15DockerFixture) writeScenarioEvidence(t *testing.T, name string, payload map[string]any) {
	t.Helper()
	dir := os.Getenv("ALTRUFORGE_MVP15_EVIDENCE_DIR")
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	record := map[string]any{
		"schema_version": "0.1",
		"scenario":       name,
		"platform":       runtime.GOOS + "/" + runtime.GOARCH,
		"go_version":     runtime.Version(),
		"docker_server":  f.dockerServerVersion(t),
		"provider_mode":  "controlled Codex app-server fixture; no model call",
		"payload":        payload,
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, name+".json"), append(raw, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote sanitized scenario evidence to %s", filepath.Join(dir, name+".json"))
}

func (f *mvp15DockerFixture) dockerServerVersion(t *testing.T) string {
	t.Helper()
	output, err := f.dockerOutput("version", "--format", "{{.Server.Version}}")
	if err != nil {
		t.Fatalf("read Docker server version: %v", err)
	}
	return strings.TrimSpace(string(output))
}
