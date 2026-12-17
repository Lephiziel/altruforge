package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
)

// TestMain turns the test executable into a child-process entry point and
// harmless gh/codex status stubs for the process-level CLI acceptance case.
func TestMain(m *testing.M) {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	if name == "gh" || name == "codex" || name == "docker" || name == "git" {
		os.Exit(runAcceptanceStub())
	}
	if os.Getenv("ALTRUFORGE_ACCEPTANCE_CHILD") == "1" {
		os.Exit(runAcceptanceChild())
	}
	os.Exit(m.Run())
}

func runAcceptanceChild() int {
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("ALTRUFORGE_ACCEPTANCE_ARGS")), &args); err != nil {
		fmt.Fprintln(os.Stderr, "decode acceptance CLI arguments:", err)
		return 125
	}
	if err := Execute(args, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return ExitCode(err)
	}
	return 0
}

func runAcceptanceStub() int {
	name := strings.TrimSuffix(strings.ToLower(filepath.Base(os.Args[0])), ".exe")
	switch name {
	case "gh":
		if len(os.Args) >= 3 && os.Args[1] == "auth" && os.Args[2] == "status" {
			fmt.Fprintln(os.Stdout, "gho_ACCEPTANCE_SECRET_MUST_NOT_LEAK")
			fmt.Fprintln(os.Stderr, "gho_ACCEPTANCE_SECRET_MUST_NOT_LEAK")
			return 0
		}
		return runAcceptanceGitHubStub(os.Args[1:])
	case "codex":
		if len(os.Args) == 2 && os.Args[1] == "--version" {
			fmt.Fprintln(os.Stdout, "codex-cli 0.171.0")
			return 0
		}
		if len(os.Args) >= 3 && os.Args[1] == "login" && os.Args[2] == "status" {
			fmt.Fprintln(os.Stdout, "sk-ACCEPTANCE_SECRET_MUST_NOT_LEAK")
			fmt.Fprintln(os.Stderr, "sk-ACCEPTANCE_SECRET_MUST_NOT_LEAK")
			return 0
		}
		if len(os.Args) >= 2 && os.Args[1] == "app-server" {
			return runQuotaAppServer()
		}
	case "docker":
		if len(os.Args) >= 2 && os.Args[1] == "version" {
			fmt.Fprintln(os.Stdout, "29.0.0|29.0.0")
			return 0
		}
		if len(os.Args) >= 2 && os.Args[1] == "info" {
			fmt.Fprintln(os.Stdout, `{"MemoryLimit":true,"CpuCfsQuota":true,"PidsLimit":true}`)
			return 0
		}
		return 127
	case "git":
		return runAcceptanceGitStub(os.Args[1:])
	}
	fmt.Fprintf(os.Stderr, "unexpected acceptance stub invocation: %s %q\n", name, os.Args[1:])
	return 127
}

func runAcceptanceGitHubStub(args []string) int {
	if len(args) < 2 || args[0] != "api" {
		fmt.Fprintf(os.Stderr, "unexpected gh invocation: %q\n", args)
		return 127
	}
	repository := os.Getenv("ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY")
	for _, arg := range args {
		switch {
		case arg == "user":
			for i, value := range args {
				if value == "--jq" && i+1 < len(args) && args[i+1] == ".login" {
					fmt.Fprintln(os.Stdout, "acceptance-user")
					return 0
				}
			}
			fmt.Fprintln(os.Stdout, `{"login":"acceptance-user","id":123456}`)
			return 0
		case repository != "" && arg == "repos/"+repository:
			fmt.Fprintf(os.Stdout, `{"full_name":%q,"clone_url":"https://github.com/%s.git","default_branch":"main","visibility":"public"}`+"\n", repository, repository)
			return 0
		case repository != "" && strings.Contains(arg, "/issues?"):
			fmt.Fprintln(os.Stdout, `{"number":9,"state":"open","title":"Deterministic quota fixture","body":"## Acceptance Criteria\n- Quota pause remains resumable.","labels":["agent-ready"],"created_at":"2026-01-02T03:04:05Z"}`)
			return 0
		case repository != "" && strings.Contains(arg, "/pulls?"):
			return 0
		case repository != "" && strings.Contains(arg, "/git/ref/heads/altruforge%2Fleases"):
			fmt.Fprintf(os.Stdout, "HTTP/1.1 404 Not Found\r\nDate: %s\r\nContent-Type: application/json\r\n\r\n{\"message\":\"Not Found\"}", time.Now().UTC().Format(http.TimeFormat))
			return 0
		}
	}
	fmt.Fprintf(os.Stderr, "unexpected gh API invocation: %q\n", args)
	return 127
}

func runQuotaAppServer() int {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	writer := bufio.NewWriter(os.Stdout)
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			fmt.Fprintln(os.Stderr, "invalid app-server request")
			return 1
		}
		if len(request.ID) == 0 {
			continue
		}
		var response string
		switch request.Method {
		case "initialize":
			response = fmt.Sprintf(`{"id":%s,"result":{"userAgent":"codex-cli/0.171.0"}}`, request.ID)
		case "thread/start":
			response = fmt.Sprintf(`{"id":%s,"result":{"thread":{"id":"thread_acceptance_quota"},"activePermissionProfile":{"id":"workspace-only"}}}`, request.ID)
		case "turn/start":
			mode := ""
			codexHome := os.Getenv("CODEX_HOME")
			if raw, err := os.ReadFile(filepath.Join(codexHome, "acceptance-mode")); err == nil {
				mode = strings.TrimSpace(string(raw))
			}
			if mode == "block" {
				_ = os.WriteFile(filepath.Join(codexHome, "turn-started"), []byte("turn-start observed\n"), 0600)
				_ = os.WriteFile(filepath.Join(codexHome, "app-server-pid"), []byte(fmt.Sprint(os.Getpid())), 0600)
				continue
			}
			response = fmt.Sprintf(`{"id":%s,"error":{"code":429,"message":"quota exhausted in deterministic acceptance fixture"}}`, request.ID)
		default:
			response = fmt.Sprintf(`{"id":%s,"result":{}}`, request.ID)
		}
		if _, err := fmt.Fprintln(writer, response); err != nil {
			return 1
		}
		if err := writer.Flush(); err != nil {
			return 1
		}
	}
	return 0
}

func runAcceptanceGitStub(args []string) int {
	realGit := os.Getenv("ALTRUFORGE_ACCEPTANCE_REAL_GIT")
	source := os.Getenv("ALTRUFORGE_ACCEPTANCE_SOURCE_REPOSITORY")
	if realGit == "" || source == "" {
		fmt.Fprintln(os.Stderr, "Git fixture executable/repository is not configured")
		return 127
	}
	for i := range args {
		if args[i] == "https://github.com/"+os.Getenv("ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY")+".git" {
			args[i] = source
		}
	}
	cmd := exec.Command(realGit, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode()
		}
		fmt.Fprintln(os.Stderr, "real Git invocation failed")
		return 1
	}
	return 0
}

func TestProcessAcceptanceLocalCLIContract(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	config := filepath.Join(root, "config")
	binDir := filepath.Join(root, "bin")
	if err = os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	for _, name := range []string{"gh", "codex"} {
		if err = copyExecutable(testExe, filepath.Join(binDir, name+extension)); err != nil {
			t.Fatal(err)
		}
	}

	project := filepath.Join(root, "project Ω with spaces")
	result := runAcceptanceCLI(t, testExe, config, binDir, []string{"init", "--path", project}, true)
	if result.code != 0 || !strings.Contains(result.stdout, "Created disabled manifest") {
		t.Fatalf("init subprocess: code=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	manifest, err := os.ReadFile(filepath.Join(project, ".altruforge", "project.yaml"))
	if err != nil || !strings.Contains(string(manifest), "enabled: false") {
		t.Fatalf("disabled init manifest: err=%v contents=%q", err, manifest)
	}

	result = runAcceptanceCLI(t, testExe, config, binDir, []string{"validate", "--path", project, "--json"}, true)
	if result.code != 0 {
		t.Fatalf("validate subprocess: code=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	assertVersionedJSON(t, result.stdout)
	if !strings.Contains(result.stdout, `"valid":true`) || !strings.Contains(result.stdout, `"enabled":false`) {
		t.Fatalf("validate returned unexpected JSON: %s", result.stdout)
	}

	result = runAcceptanceCLI(t, testExe, config, binDir, []string{"status", "--json"}, true)
	if result.code != 0 {
		t.Fatalf("status subprocess: code=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	assertVersionedJSON(t, result.stdout)

	result = runAcceptanceCLI(t, testExe, config, binDir, []string{"auth", "status", "--json"}, true)
	if result.code != 0 {
		t.Fatalf("auth status subprocess: code=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	assertVersionedJSON(t, result.stdout)
	for _, secret := range []string{"gho_ACCEPTANCE_SECRET_MUST_NOT_LEAK", "sk-ACCEPTANCE_SECRET_MUST_NOT_LEAK"} {
		if strings.Contains(result.stdout+result.stderr, secret) {
			t.Fatalf("credential marker leaked from account tool: %q", secret)
		}
	}
	if !strings.Contains(result.stdout, `"authenticated":true`) {
		t.Fatalf("account status did not report stubbed sign-in: %s", result.stdout)
	}

	result = runAcceptanceCLI(t, testExe, config, binDir, []string{"run", "--json"}, true)
	if result.code != 2 {
		t.Fatalf("invalid-arguments subprocess exit=%d, want 2; stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	assertErrorJSONCode(t, result.stdout, 2)

	emptyPath := filepath.Join(root, "empty-path")
	if err = os.MkdirAll(emptyPath, 0700); err != nil {
		t.Fatal(err)
	}
	result = runAcceptanceCLI(t, testExe, config, emptyPath, []string{"run", "owner/repo", "--json"}, false)
	if result.code != 4 {
		t.Fatalf("missing dependency subprocess exit=%d, want 4; stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	assertErrorJSONCode(t, result.stdout, 4)
	if !strings.Contains(result.stderr, "Progress: Run started.") {
		t.Fatalf("non-TTY run did not expose progress on stderr: %q", result.stderr)
	}
	if strings.Contains(result.stdout, "Progress:") {
		t.Fatalf("progress contaminated machine-readable stdout: %q", result.stdout)
	}
	if strings.Contains(result.stdout+result.stderr, "ACCEPTANCE_SECRET") {
		t.Fatalf("credential marker leaked in failure output: stdout=%q stderr=%q", result.stdout, result.stderr)
	}
}

func TestProcessAcceptanceQuotaPauseAndExplicitResume(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	repository := "acceptance/test"
	source := createAcceptanceRepository(t, filepath.Join(root, "source"), repository, realGit)
	config := filepath.Join(root, "config")
	binDir := filepath.Join(root, "bin")
	if err = os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	for _, name := range []string{"gh", "codex", "docker", "git"} {
		if err = copyExecutable(testExe, filepath.Join(binDir, name+extension)); err != nil {
			t.Fatal(err)
		}
	}
	fixtureEnv := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_STUB":              "1",
		"ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY":   repository,
		"ALTRUFORGE_ACCEPTANCE_SOURCE_REPOSITORY": source,
		"ALTRUFORGE_ACCEPTANCE_REAL_GIT":          realGit,
	}
	args := []string{"run", repository, "--max-duration=60s", "--max-attempts=1", "--json"}
	first := runAcceptanceCLIWithEnv(t, testExe, config, binDir, args, fixtureEnv)
	if first.code != 6 {
		t.Fatalf("quota-run exit=%d, want 6; stdout=%q stderr=%q", first.code, first.stdout, first.stderr)
	}
	var initial struct {
		SchemaVersion string `json:"schema_version"`
		Details       struct {
			RunID string `json:"run_id"`
			State string `json:"state"`
		} `json:"details"`
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	assertVersionedJSON(t, first.stdout)
	if err = json.Unmarshal([]byte(first.stdout), &initial); err != nil {
		t.Fatal(err)
	}
	if initial.Error.Code != 6 || initial.Details.State != string(store.Paused) || initial.Details.RunID == "" {
		t.Fatalf("quota result was not an explicit paused run: %s", first.stdout)
	}
	if !strings.Contains(first.stderr, "Progress: Looking for eligible work.") ||
		strings.Contains(first.stderr, "Progress: Selected task") {
		t.Fatalf("quota progress did not stop at task ranking: %q", first.stderr)
	}

	storePath := filepath.Join(config, "altruforge", "runs.sqlite")
	db, err := store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	paused, err := db.Get(t.Context(), initial.Details.RunID)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	var checkpoint struct {
		ResumePhase    string         `json:"resume_phase"`
		SelectionInput selectionInput `json:"selection_input"`
	}
	if err = json.Unmarshal(paused.Checkpoint, &checkpoint); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if paused.State != store.Paused || checkpoint.ResumePhase != "selection" ||
		checkpoint.SelectionInput.Repository != repository ||
		checkpoint.SelectionInput.Policy.BaseCommit == "" ||
		checkpoint.SelectionInput.Policy.PolicyDigest == "" {
		_ = db.Close()
		t.Fatalf("selection quota checkpoint lost its pinned project identity: run=%+v checkpoint=%+v", paused, checkpoint)
	}
	_ = db.Close()

	status := runAcceptanceCLIWithEnv(t, testExe, config, binDir, []string{"status", initial.Details.RunID, "--json"}, fixtureEnv)
	if status.code != 0 {
		t.Fatalf("status after quota: code=%d stdout=%q stderr=%q", status.code, status.stdout, status.stderr)
	}
	assertVersionedJSON(t, status.stdout)
	if !strings.Contains(status.stdout, `"state":"paused"`) {
		t.Fatalf("quota pause was not durable before explicit resume: %s", status.stdout)
	}

	resumed := runAcceptanceCLIWithEnv(t, testExe, config, binDir, []string{"resume", initial.Details.RunID, "--json"}, fixtureEnv)
	if resumed.code != 6 {
		t.Fatalf("explicit quota resume exit=%d, want 6; stdout=%q stderr=%q", resumed.code, resumed.stdout, resumed.stderr)
	}
	assertErrorJSONCode(t, resumed.stdout, 6)
	if !strings.Contains(resumed.stderr, "Progress: Revalidating saved run before explicit resume.") {
		t.Fatalf("resume did not announce explicit recovery: %q", resumed.stderr)
	}

	db, err = store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	after, err := db.Get(t.Context(), initial.Details.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var resumedCheckpoint struct {
		ResumePhase    string         `json:"resume_phase"`
		SelectionInput selectionInput `json:"selection_input"`
	}
	if err = json.Unmarshal(after.Checkpoint, &resumedCheckpoint); err != nil {
		t.Fatal(err)
	}
	if after.ID != paused.ID || after.State != store.Paused ||
		resumedCheckpoint.ResumePhase != checkpoint.ResumePhase ||
		resumedCheckpoint.SelectionInput.Repository != checkpoint.SelectionInput.Repository ||
		resumedCheckpoint.SelectionInput.Holder != checkpoint.SelectionInput.Holder ||
		resumedCheckpoint.SelectionInput.Policy.BaseCommit != checkpoint.SelectionInput.Policy.BaseCommit ||
		resumedCheckpoint.SelectionInput.Policy.PolicyDigest != checkpoint.SelectionInput.Policy.PolicyDigest {
		t.Fatalf("explicit resume changed run/task-selection identity: before=%+v after=%+v", checkpoint, resumedCheckpoint)
	}
	if strings.Contains(first.stdout+first.stderr+resumed.stdout+resumed.stderr, "ACCEPTANCE_SECRET") {
		t.Fatal("a provider or GitHub credential marker leaked in quota/resume output")
	}
}

func TestProcessAcceptanceCrashRecoveryAfterExplicitResume(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	repository := "acceptance/test"
	source := createAcceptanceRepository(t, filepath.Join(root, "source"), repository, realGit)
	config := filepath.Join(root, "config")
	binDir := filepath.Join(root, "bin")
	if err = os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	for _, name := range []string{"gh", "codex", "docker", "git"} {
		if err = copyExecutable(testExe, filepath.Join(binDir, name+extension)); err != nil {
			t.Fatal(err)
		}
	}
	codexHome := filepath.Join(root, "codex-home")
	if err = os.MkdirAll(codexHome, 0700); err != nil {
		t.Fatal(err)
	}
	modePath := filepath.Join(codexHome, "acceptance-mode")
	if err = os.WriteFile(modePath, []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureEnv := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_STUB":              "1",
		"ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY":   repository,
		"ALTRUFORGE_ACCEPTANCE_SOURCE_REPOSITORY": source,
		"ALTRUFORGE_ACCEPTANCE_REAL_GIT":          realGit,
		"CODEX_HOME":                              codexHome,
	}
	encoded, err := json.Marshal([]string{"run", repository, "--max-duration=60s", "--max-attempts=1", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	overrides := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_CHILD": "1",
		"ALTRUFORGE_ACCEPTANCE_ARGS":  string(encoded),
		"XDG_CONFIG_HOME":             config,
		"PATH":                        binDir,
	}
	for key, value := range fixtureEnv {
		overrides[key] = value
	}
	cli := exec.Command(testExe)
	cli.Env = filteredEnvironment(os.Environ(), overrides)
	stdout, stderr := new(strings.Builder), new(strings.Builder)
	cli.Stdout, cli.Stderr = stdout, stderr
	if err = cli.Start(); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(codexHome, "turn-started")
	deadline := time.Now().Add(90 * time.Second)
	for {
		if _, statErr := os.Stat(marker); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cli.Process.Kill()
			_ = cli.Wait()
			t.Fatalf("CLI did not reach the injected Codex turn checkpoint: stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = cli.Process.Kill()
	if waitErr := cli.Wait(); waitErr == nil {
		t.Fatal("crash injection unexpectedly returned a successful CLI process")
	}

	storePath := filepath.Join(config, "altruforge", "runs.sqlite")
	db, err := store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := db.List(t.Context())
	if err != nil || len(runs) != 1 {
		_ = db.Close()
		t.Fatalf("crashed CLI did not leave one durable run: runs=%+v err=%v", runs, err)
	}
	crashed, err := db.Get(t.Context(), runs[0].ID)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	var before struct {
		ResumePhase    string         `json:"resume_phase"`
		SelectionInput selectionInput `json:"selection_input"`
	}
	if err = json.Unmarshal(crashed.Checkpoint, &before); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if crashed.State != store.Selecting || before.ResumePhase != "selection" ||
		before.SelectionInput.Repository != repository || before.SelectionInput.Policy.BaseCommit == "" ||
		before.SelectionInput.Policy.PolicyDigest == "" {
		_ = db.Close()
		t.Fatalf("crash did not preserve the known pre-claim selection checkpoint: run=%+v checkpoint=%+v", crashed, before)
	}
	_ = db.Close()

	status := runAcceptanceCLIWithEnv(t, testExe, config, binDir, []string{"status", crashed.ID, "--json"}, fixtureEnv)
	if status.code != 0 || !strings.Contains(status.stdout, `"state":"selecting"`) ||
		strings.Contains(status.stdout, "termination_confirmed") {
		t.Fatalf("status misrepresented persisted state or process liveness: code=%d stdout=%q stderr=%q", status.code, status.stdout, status.stderr)
	}
	if err = os.WriteFile(modePath, []byte("quota"), 0600); err != nil {
		t.Fatal(err)
	}
	resumed := runAcceptanceCLIWithEnv(t, testExe, config, binDir, []string{"resume", crashed.ID, "--json"}, fixtureEnv)
	if resumed.code != 6 {
		t.Fatalf("explicit crash recovery exit=%d, want quota pause 6; stdout=%q stderr=%q", resumed.code, resumed.stdout, resumed.stderr)
	}
	assertErrorJSONCode(t, resumed.stdout, 6)
	if !strings.Contains(resumed.stderr, "Progress: Revalidating saved run before explicit resume.") {
		t.Fatalf("recovery did not announce explicit resume: %q", resumed.stderr)
	}
	db, err = store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	recovered, err := db.Get(t.Context(), crashed.ID)
	if err != nil {
		t.Fatal(err)
	}
	var after struct {
		ResumePhase    string         `json:"resume_phase"`
		SelectionInput selectionInput `json:"selection_input"`
	}
	if err = json.Unmarshal(recovered.Checkpoint, &after); err != nil {
		t.Fatal(err)
	}
	if recovered.ID != crashed.ID || recovered.State != store.Paused ||
		after.SelectionInput.Repository != before.SelectionInput.Repository ||
		after.SelectionInput.Holder != before.SelectionInput.Holder ||
		after.SelectionInput.Policy.BaseCommit != before.SelectionInput.Policy.BaseCommit ||
		after.SelectionInput.Policy.PolicyDigest != before.SelectionInput.Policy.PolicyDigest {
		t.Fatalf("recovery changed run/project/base/policy identity: before=%+v after=%+v run=%+v", before, after, recovered)
	}
	if strings.Contains(status.stdout+resumed.stdout+resumed.stderr, "ACCEPTANCE_SECRET") {
		t.Fatal("a provider or GitHub credential marker leaked in crash/recovery output")
	}
}

func TestProcessAcceptanceStopConfirmsChildTermination(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	repository := "acceptance/test"
	source := createAcceptanceRepository(t, filepath.Join(root, "source"), repository, realGit)
	config := filepath.Join(root, "config")
	binDir := filepath.Join(root, "bin")
	if err = os.MkdirAll(binDir, 0700); err != nil {
		t.Fatal(err)
	}
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".exe"
	}
	for _, name := range []string{"gh", "codex", "docker", "git"} {
		if err = copyExecutable(testExe, filepath.Join(binDir, name+extension)); err != nil {
			t.Fatal(err)
		}
	}
	codexHome := filepath.Join(root, "codex-home")
	if err = os.MkdirAll(codexHome, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(codexHome, "acceptance-mode"), []byte("block"), 0600); err != nil {
		t.Fatal(err)
	}
	fixtureEnv := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_STUB":              "1",
		"ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY":   repository,
		"ALTRUFORGE_ACCEPTANCE_SOURCE_REPOSITORY": source,
		"ALTRUFORGE_ACCEPTANCE_REAL_GIT":          realGit,
		"CODEX_HOME":                              codexHome,
	}
	encoded, err := json.Marshal([]string{"run", repository, "--max-duration=60s", "--max-attempts=1", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	runEnv := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_CHILD": "1",
		"ALTRUFORGE_ACCEPTANCE_ARGS":  string(encoded),
		"XDG_CONFIG_HOME":             config,
		"PATH":                        binDir,
	}
	for key, value := range fixtureEnv {
		runEnv[key] = value
	}
	runCmd := exec.Command(testExe)
	runCmd.Env = filteredEnvironment(os.Environ(), runEnv)
	runStdout, runStderr := new(strings.Builder), new(strings.Builder)
	runCmd.Stdout, runCmd.Stderr = runStdout, runStderr
	if err = runCmd.Start(); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(codexHome, "turn-started")
	deadline := time.Now().Add(90 * time.Second)
	for {
		if _, statErr := os.Stat(marker); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = runCmd.Process.Kill()
			_ = runCmd.Wait()
			t.Fatalf("run did not reach blocked child: stdout=%q stderr=%q", runStdout.String(), runStderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	pidBytes, err := os.ReadFile(filepath.Join(codexHome, "app-server-pid"))
	if err != nil {
		_ = runCmd.Process.Kill()
		_ = runCmd.Wait()
		t.Fatal(err)
	}
	childPID, err := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil {
		_ = runCmd.Process.Kill()
		_ = runCmd.Wait()
		t.Fatalf("invalid app-server PID: %q", pidBytes)
	}
	db, err := store.Open(filepath.Join(config, "altruforge", "runs.sqlite"))
	if err != nil {
		_ = runCmd.Process.Kill()
		_ = runCmd.Wait()
		t.Fatal(err)
	}
	runs, err := db.List(t.Context())
	_ = db.Close()
	if err != nil || len(runs) != 1 {
		_ = runCmd.Process.Kill()
		_ = runCmd.Wait()
		t.Fatalf("active run missing from durable store: runs=%+v err=%v", runs, err)
	}
	stop := runAcceptanceCLIWithEnv(t, testExe, config, binDir, []string{"stop", runs[0].ID, "--json"}, fixtureEnv)
	if stop.code != 0 {
		_ = runCmd.Process.Kill()
		_ = runCmd.Wait()
		t.Fatalf("stop did not confirm termination: code=%d stdout=%q stderr=%q", stop.code, stop.stdout, stop.stderr)
	}
	assertVersionedJSON(t, stop.stdout)
	if !strings.Contains(stop.stdout, `"cancelled":true`) ||
		!strings.Contains(stop.stdout, `"termination_confirmed":true`) ||
		!strings.Contains(stop.stdout, `"state":"cancelled"`) {
		_ = runCmd.Process.Kill()
		_ = runCmd.Wait()
		t.Fatalf("stop response omitted confirmed cancellation: %s", stop.stdout)
	}
	if waitErr := runCmd.Wait(); waitErr == nil {
		t.Fatal("cancelled run unexpectedly exited successfully")
	}
	if runtime.GOOS != "windows" {
		if process, findErr := os.FindProcess(childPID); findErr == nil {
			if signalErr := process.Signal(syscall.Signal(0)); signalErr == nil {
				t.Fatalf("Codex child process %d remains alive after confirmed stop", childPID)
			}
		}
	}
	db, err = store.Open(filepath.Join(config, "altruforge", "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stopped, err := db.Get(t.Context(), runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if stopped.State != store.Cancelled {
		t.Fatalf("durable state after confirmed stop is %q, want cancelled", stopped.State)
	}
	if strings.Contains(stop.stdout+stop.stderr+runStdout.String()+runStderr.String(), "ACCEPTANCE_SECRET") {
		t.Fatal("a provider or GitHub credential marker leaked in stop output")
	}
}

type acceptanceProcessResult struct {
	code           int
	stdout, stderr string
}

func runAcceptanceCLI(t *testing.T, executable, config, path string, args []string, stubs bool) acceptanceProcessResult {
	return runAcceptanceCLIWithEnv(t, executable, config, path, args, map[string]string{
		"ALTRUFORGE_ACCEPTANCE_STUB": boolString(stubs),
	})
}

func runAcceptanceCLIWithEnv(t *testing.T, executable, config, path string, args []string, overrides map[string]string) acceptanceProcessResult {
	t.Helper()
	encoded, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(executable)
	baseOverrides := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_CHILD": "1",
		"ALTRUFORGE_ACCEPTANCE_ARGS":  string(encoded),
		"XDG_CONFIG_HOME":             config,
		"PATH":                        path,
	}
	for key, value := range overrides {
		baseOverrides[key] = value
	}
	cmd.Env = filteredEnvironment(os.Environ(), baseOverrides)
	stdout, stderr := new(strings.Builder), new(strings.Builder)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err = cmd.Run()
	result := acceptanceProcessResult{stdout: stdout.String(), stderr: stderr.String()}
	if err == nil {
		return result
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		result.code = exitErr.ExitCode()
		return result
	}
	t.Fatalf("start CLI child process: %v", err)
	return result
}

func createAcceptanceRepository(t *testing.T, path, repository, gitBin string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(path, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	manifest, err := os.ReadFile(filepath.Join("..", "..", "examples", "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	manifestText := strings.Replace(string(manifest), "enabled: false", "enabled: true", 1)
	manifestText = strings.Replace(manifestText, "example/project", repository, 1)
	if err = os.WriteFile(filepath.Join(path, ".altruforge", "project.yaml"), []byte(manifestText), 0600); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"README.md":                   "# Acceptance fixture\n",
		"AGENTS.md":                   "# Fixture guidance\n",
		".altruforge/instructions.md": "# Fixture instructions\n",
	} {
		if err = os.WriteFile(filepath.Join(path, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(gitBin, args...)
		cmd.Dir = path
		cmd.Env = os.Environ()
		if output, runErr := cmd.CombinedOutput(); runErr != nil {
			t.Fatalf("git %s: %v: %s", strings.Join(args, " "), runErr, output)
		}
	}
	run("init", "--initial-branch=main")
	run("config", "user.name", "Altruforge Acceptance")
	run("config", "user.email", "acceptance@example.invalid")
	run("add", ".")
	run("commit", "-m", "Create deterministic acceptance fixture")
	return path
}

func filteredEnvironment(environment []string, overrides map[string]string) []string {
	out := make([]string, 0, len(environment)+len(overrides))
	for _, value := range environment {
		key, _, ok := strings.Cut(value, "=")
		if !ok {
			continue
		}
		_, replace := overrides[key]
		if runtime.GOOS == "windows" && !replace {
			for override := range overrides {
				if strings.EqualFold(key, override) {
					replace = true
					break
				}
			}
		}
		if !replace {
			out = append(out, value)
		}
	}
	for key, value := range overrides {
		out = append(out, key+"="+value)
	}
	return out
}

func boolString(value bool) string {
	if value {
		return "1"
	}
	return "0"
}

func copyExecutable(source, destination string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	mode := os.FileMode(0700)
	if runtime.GOOS == "windows" {
		mode = 0600
	}
	if err = os.WriteFile(destination, data, mode); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		return os.Chmod(destination, 0700)
	}
	return nil
}

func assertVersionedJSON(t *testing.T, text string) {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatalf("stdout is not one parseable JSON document: %v: %q", err, text)
	}
	if value["schema_version"] != "0.1" {
		t.Fatalf("unexpected JSON schema version: %#v", value["schema_version"])
	}
}

func assertErrorJSONCode(t *testing.T, text string, want int) {
	t.Helper()
	var value struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	assertVersionedJSON(t, text)
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}
	if value.Error.Code != want {
		t.Fatalf("JSON error code=%d, want %d: %s", value.Error.Code, want, text)
	}
}

var _ io.Writer = (*strings.Builder)(nil)
