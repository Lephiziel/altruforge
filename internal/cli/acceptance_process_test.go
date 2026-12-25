package cli

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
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
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/store"
)

const (
	acceptanceLeaseStateCommit = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	acceptanceLeaseTreeCommit  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

// TestMain turns the test executable into a child-process entry point and
// harmless gh/codex status stubs for the process-level CLI acceptance case.
func TestMain(m *testing.M) {
	if marker := os.Getenv("ALTRUFORGE_TEST_PROMISOR_HELPER_MARKER"); marker != "" {
		if err := os.WriteFile(marker, []byte("promisor helper was executed"), 0600); err != nil {
			os.Exit(125)
		}
		os.Exit(77)
	}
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
			return runAcceptanceAppServer()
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
		if len(os.Args) >= 3 && os.Args[1] == "image" && os.Args[2] == "inspect" && len(os.Args) >= 4 {
			image := os.Args[len(os.Args)-1]
			repository := strings.SplitN(image, ":", 2)[0]
			sum := sha256.Sum256([]byte(image))
			fmt.Fprintf(os.Stdout, "[%q]|linux/amd64\n", fmt.Sprintf("%s@sha256:%x", repository, sum))
			return 0
		}
		if len(os.Args) >= 4 && os.Args[1] == "container" && os.Args[2] == "ls" {
			return 0
		}
		return 127
	case "git":
		return runAcceptanceGitStub(os.Args[1:])
	}
	fmt.Fprintf(os.Stderr, "unexpected acceptance stub invocation: %s %q\n", name, os.Args[1:])
	return 127
}

func acceptanceArg(args []string, flag string) string {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1]
		}
	}
	return ""
}

func writeAcceptanceHTTP(status int, body string) int {
	fmt.Fprintf(os.Stdout, "HTTP/1.1 %d %s\r\nDate: %s\r\nContent-Type: application/json\r\nContent-Length: %d\r\n\r\n%s",
		status, http.StatusText(status), time.Now().UTC().Format(http.TimeFormat), len(body), body)
	return 0
}

func acceptanceForkSlug(repository string) string {
	_, name, ok := strings.Cut(repository, "/")
	if !ok || name == "" {
		return ""
	}
	return "acceptance-user/" + name
}

func acceptanceClaimComments(githubDir string) []string {
	raw, err := os.ReadFile(filepath.Join(githubDir, "claim-comments.log"))
	if err != nil {
		return nil
	}
	var out []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func runAcceptanceGitHubStub(args []string) int {
	if len(args) < 2 || args[0] != "api" {
		fmt.Fprintf(os.Stderr, "unexpected gh invocation: %q\n", args)
		return 127
	}
	repository := os.Getenv("ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY")
	githubDir := os.Getenv("ALTRUFORGE_ACCEPTANCE_GITHUB_DIR")
	method := acceptanceArg(args, "--method")
	if method == "" {
		method = http.MethodGet
	}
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
		case repository != "" && arg == "repos/"+repository+"/forks":
			fmt.Fprintf(os.Stdout, `{"full_name":%q,"fork":true,"owner":{"login":"acceptance-user"}}`+"\n", acceptanceForkSlug(repository))
			return 0
		case repository != "" && acceptanceForkSlug(repository) != "" && arg == "repos/"+acceptanceForkSlug(repository):
			fork := acceptanceForkSlug(repository)
			fmt.Fprintf(os.Stdout, `{"full_name":%q,"fork":true,"owner":{"login":"acceptance-user"},"clone_url":"https://github.com/%s.git","default_branch":"main","visibility":"public","parent":{"full_name":%q}}`+"\n", fork, fork, repository)
			return 0
		case repository != "" && strings.Contains(arg, "/issues?"):
			fmt.Fprintln(os.Stdout, `{"number":9,"state":"open","title":"Deterministic quota fixture","body":"## Acceptance Criteria\n- Quota pause remains resumable.","labels":["agent-ready"],"created_at":"2026-01-02T03:04:05Z"}`)
			return 0
		case repository != "" && strings.Contains(arg, "/pulls?"):
			return 0
		case githubDir != "" && strings.Contains(arg, "/issues/9/comments"):
			if method == http.MethodPost {
				raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
				if err != nil {
					fmt.Fprintln(os.Stderr, "read acceptance claim comment")
					return 1
				}
				var comment struct {
					Body string `json:"body"`
				}
				if err = json.Unmarshal(raw, &comment); err != nil || comment.Body == "" || strings.ContainsAny(comment.Body, "\r\n") {
					fmt.Fprintln(os.Stderr, "invalid acceptance claim comment")
					return 1
				}
				file, err := os.OpenFile(filepath.Join(githubDir, "claim-comments.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
				if err != nil {
					return 1
				}
				if _, err = file.WriteString(comment.Body + "\n"); err != nil {
					_ = file.Close()
					return 1
				}
				if err = file.Close(); err != nil {
					return 1
				}
				if os.Getenv("ALTRUFORGE_ACCEPTANCE_AUTO_LEASE") == "1" {
					if err = grantAcceptanceLease(githubDir, repository, comment.Body); err != nil {
						fmt.Fprintln(os.Stderr, "create controlled acceptance lease")
						return 1
					}
				}
				return writeAcceptanceHTTP(http.StatusCreated, `{}`)
			}
			entries := make([]map[string]any, 0)
			for _, body := range acceptanceClaimComments(githubDir) {
				entries = append(entries, map[string]any{"body": body, "user": map[string]any{"id": 123456}})
			}
			data, _ := json.Marshal(entries)
			return writeAcceptanceHTTP(http.StatusOK, string(data))
		case repository != "" && strings.Contains(arg, "/git/ref/heads/altruforge%2Fleases"):
			return respondAcceptanceLeaseRef(githubDir)
		case githubDir != "" && strings.Contains(arg, "/git/commits/"):
			return writeAcceptanceHTTP(http.StatusOK, fmt.Sprintf(`{"tree":{"sha":%q}}`, acceptanceLeaseTreeCommit))
		case githubDir != "" && strings.Contains(arg, "/contents/.altruforge/lease-state.json"):
			raw, err := os.ReadFile(filepath.Join(githubDir, "lease-state.json"))
			if err != nil {
				return writeAcceptanceHTTP(http.StatusNotFound, `{"message":"Not Found"}`)
			}
			body, err := json.Marshal(map[string]string{
				"encoding": "base64",
				"content":  base64.StdEncoding.EncodeToString(raw),
			})
			if err != nil {
				return 1
			}
			return writeAcceptanceHTTP(http.StatusOK, string(body))
		}
	}
	fmt.Fprintf(os.Stderr, "unexpected gh API invocation: %q\n", args)
	return 127
}

func grantAcceptanceLease(githubDir, repository, command string) error {
	fields := strings.Fields(command)
	if len(fields) != 4 || fields[0] != "/altruforge" || fields[1] != "claim" {
		return errors.New("invalid acceptance claim command")
	}
	duration, err := strconv.Atoi(fields[3])
	if err != nil || duration < 60 {
		return errors.New("invalid acceptance claim duration")
	}
	runID := fields[2]
	base := os.Getenv("ALTRUFORGE_ACCEPTANCE_LEASE_BASE")
	policy := os.Getenv("ALTRUFORGE_ACCEPTANCE_LEASE_POLICY")
	if !runIDPattern.MatchString(runID) || len(base) != 40 || len(policy) != 71 || !strings.HasPrefix(policy, "sha256:") {
		return errors.New("invalid acceptance claim identities")
	}
	now := time.Now().UTC()
	taskID := "github:" + repository + "#9"
	lease := coordinator.Lease{
		SchemaVersion: coordinator.SchemaVersion,
		LeaseID:       "lease_acceptance_runtime_" + runID,
		TaskID:        taskID,
		RunID:         runID,
		Holder:        coordinator.Holder{GitHubLogin: "acceptance-user", GitHubUserID: 123456},
		Generation:    1,
		IssuedAt:      now,
		ExpiresAt:     now.Add(time.Duration(duration) * time.Second),
		BaseSHA:       base,
		BaseRef:       "main",
		PolicyDigest:  policy,
		StateCommit:   acceptanceLeaseStateCommit,
	}
	state := coordinator.EmptyState()
	state.Generation[taskID] = lease.Generation
	state.Leases[taskID] = lease
	state.Reservations[taskID] = lease
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(githubDir, "lease-state.json"), raw, 0600)
}

func respondAcceptanceLeaseRef(githubDir string) int {
	if githubDir == "" {
		return writeAcceptanceHTTP(http.StatusNotFound, `{"message":"Not Found"}`)
	}
	if _, err := os.Stat(filepath.Join(githubDir, "lease-state.json")); err == nil {
		return writeAcceptanceHTTP(http.StatusOK, fmt.Sprintf(`{"object":{"sha":%q}}`, acceptanceLeaseStateCommit))
	}
	if len(acceptanceClaimComments(githubDir)) > 0 {
		_ = os.WriteFile(filepath.Join(githubDir, "claim-wait-start"), []byte("claim read started\n"), 0600)
		release := filepath.Join(githubDir, "claim-wait-release")
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(release); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		return writeAcceptanceHTTP(http.StatusServiceUnavailable, `{"message":"acceptance claim-read fixture released"}`)
	}
	return writeAcceptanceHTTP(http.StatusNotFound, `{"message":"Not Found"}`)
}

func runAcceptanceAppServer() int {
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	writer := bufio.NewWriter(os.Stdout)
	threadID := fmt.Sprintf("thread_acceptance_%d", os.Getpid())
	workDir := ""
	writeLine := func(line string) bool {
		if _, err := fmt.Fprintln(writer, line); err != nil {
			return false
		}
		return writer.Flush() == nil
	}
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			fmt.Fprintln(os.Stderr, "invalid app-server request")
			return 1
		}
		if len(request.ID) == 0 {
			continue
		}
		mode := ""
		codexHome := os.Getenv("CODEX_HOME")
		if raw, err := os.ReadFile(filepath.Join(codexHome, "acceptance-mode")); err == nil {
			mode = strings.TrimSpace(string(raw))
		}
		switch request.Method {
		case "initialize":
			if !writeLine(fmt.Sprintf(`{"id":%s,"result":{"userAgent":"codex-cli/0.171.0"}}`, request.ID)) {
				return 1
			}
		case "thread/start":
			var params struct {
				CWD string `json:"cwd"`
			}
			_ = json.Unmarshal(request.Params, &params)
			if params.CWD != "" {
				workDir = params.CWD
			}
			if !writeLine(fmt.Sprintf(`{"id":%s,"result":{"thread":{"id":%q},"activePermissionProfile":{"id":"workspace-only"}}}`, request.ID, threadID)) {
				return 1
			}
		case "thread/resume":
			var params struct {
				ThreadID string `json:"threadId"`
			}
			_ = json.Unmarshal(request.Params, &params)
			threadID := params.ThreadID
			if threadID == "" {
				threadID = "thread_acceptance_quota"
			}
			if !writeLine(fmt.Sprintf(`{"id":%s,"result":{"thread":{"id":%q},"activePermissionProfile":{"id":"workspace-only"}}}`, request.ID, threadID)) {
				return 1
			}
		case "turn/start":
			var params struct {
				Input []struct {
					Text string `json:"text"`
				} `json:"input"`
			}
			_ = json.Unmarshal(request.Params, &params)
			prompt := ""
			if len(params.Input) > 0 {
				prompt = params.Input[0].Text
			}
			if mode == "block" {
				if err := os.WriteFile(filepath.Join(codexHome, "app-server-pid"), []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
					fmt.Fprintf(os.Stderr, "write app-server PID marker: %v\n", err)
					return 1
				}
				if err := os.WriteFile(filepath.Join(codexHome, "turn-started"), []byte("turn-start observed\n"), 0600); err != nil {
					fmt.Fprintf(os.Stderr, "write turn-start marker: %v\n", err)
					return 1
				}
				continue
			}
			if strings.Contains(prompt, "UNTRUSTED_CANDIDATES_JSON") &&
				(mode == "ranked" || mode == "docker-acceptance" || mode == "auth-rejection") {
				if !writeLine(fmt.Sprintf(`{"id":%s,"result":{"turn":{"id":"turn_acceptance_rank"}}}`, request.ID)) {
					return 1
				}
				if !writeLine(`{"method":"item/agentMessage/delta","params":{"delta":"github:acceptance/test#9"}}`) {
					return 1
				}
				if !writeLine(fmt.Sprintf(`{"method":"turn/completed","params":{"threadId":%q,"turn":{"id":"turn_acceptance_rank","status":"completed"}}}`, threadID)) {
					return 1
				}
				continue
			}
			if mode == "auth-rejection" {
				_ = os.WriteFile(filepath.Join(codexHome, "provider-calls.log"), []byte("turn/start:implementation\n"), 0600)
				if !writeLine(fmt.Sprintf(`{"id":%s,"error":{"code":401,"message":"unauthorized ACCEPTANCE_SECRET_MUST_NOT_LEAK"}}`, request.ID)) {
					return 1
				}
				continue
			}
			if mode == "docker-acceptance" && strings.Contains(prompt, "UNTRUSTED_TASK_JSON") {
				if workDir == "" {
					return 1
				}
				readme := filepath.Join(workDir, "README.md")
				content, readErr := os.ReadFile(readme)
				if readErr != nil {
					return 1
				}
				if err := os.WriteFile(readme, append(content, []byte("\nControlled Docker lifecycle acceptance marker.\n")...), 0600); err != nil {
					return 1
				}
				_ = os.WriteFile(filepath.Join(codexHome, "implementation-ready"), []byte("fixture patch is prepared\n"), 0600)
				continuePath := filepath.Join(codexHome, "continue-implementation")
				deadline := time.Now().Add(90 * time.Second)
				for time.Now().Before(deadline) {
					if _, err := os.Stat(continuePath); err == nil {
						break
					}
					time.Sleep(10 * time.Millisecond)
				}
				if _, err := os.Stat(continuePath); err != nil {
					return 1
				}
				if !writeLine(fmt.Sprintf(`{"id":%s,"result":{"turn":{"id":"turn_acceptance_implementation"}}}`, request.ID)) ||
					!writeLine(`{"method":"item/agentMessage/delta","params":{"delta":"Applied the controlled acceptance marker."}}`) ||
					!writeLine(fmt.Sprintf(`{"method":"turn/completed","params":{"threadId":%q,"turn":{"id":"turn_acceptance_implementation","status":"completed"}}}`, threadID)) {
					return 1
				}
				continue
			}
			if mode == "docker-acceptance" && strings.Contains(prompt, "REVIEW_DATA_JSON:") {
				if !writeLine(fmt.Sprintf(`{"id":%s,"result":{"turn":{"id":"turn_acceptance_review"}}}`, request.ID)) ||
					!writeLine(`{"method":"item/agentMessage/delta","params":{"delta":"{\"blocked\":true,\"summary\":\"Controlled lifecycle fixture blocks publication after checking the resumed candidate.\"}"}}`) ||
					!writeLine(fmt.Sprintf(`{"method":"turn/completed","params":{"threadId":%q,"turn":{"id":"turn_acceptance_review","status":"completed"}}}`, threadID)) {
					return 1
				}
				continue
			}
			if !writeLine(fmt.Sprintf(`{"id":%s,"error":{"code":429,"message":"quota exhausted in deterministic acceptance fixture"}}`, request.ID)) {
				return 1
			}
		default:
			if !writeLine(fmt.Sprintf(`{"id":%s,"result":{}}`, request.ID)) {
				return 1
			}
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
	cmd.Stdin, cmd.Stdout = os.Stdin, os.Stdout
	var diagnostic strings.Builder
	cmd.Stderr = io.MultiWriter(os.Stderr, &diagnostic)
	if err := cmd.Run(); err != nil {
		// This stub rewrites the fixed public fixture URL to an owned local repo.
		// Preserve only its controlled Git failure for the parent regression test.
		if directory := os.Getenv("ALTRUFORGE_ACCEPTANCE_GITHUB_DIR"); directory != "" {
			_ = os.WriteFile(filepath.Join(directory, "git-fixture-error.txt"), []byte(diagnostic.String()), 0600)
		}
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
	result := runAcceptanceCLI(t, testExe, config, binDir, []string{"init", "--path", project, "--repository", "owner/project", "--default-branch", "main", "--coordinator"}, true)
	if result.code != 0 || !strings.Contains(result.stdout, "Created disabled manifest") {
		t.Fatalf("init subprocess: code=%d stdout=%q stderr=%q", result.code, result.stdout, result.stderr)
	}
	manifest, err := os.ReadFile(filepath.Join(project, ".altruforge", "project.yaml"))
	if err != nil || !strings.Contains(string(manifest), "enabled: false") {
		t.Fatalf("disabled init manifest: err=%v contents=%q", err, manifest)
	}
	workflow, err := os.ReadFile(filepath.Join(project, ".github", "workflows", "altruforge-coordinator.yml"))
	if err != nil || bytes.Count(workflow, []byte("81960bd1c403f2d1df2805f0cf14b347df0fdabe")) != 2 {
		t.Fatalf("pinned coordinator workflow: err=%v contents=%q", err, workflow)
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
		"PATH":                        acceptanceStubPath(binDir),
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

func TestProcessAcceptanceCrashRecoveryPreservesSelectedTaskAndClaim(t *testing.T) {
	testExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// This fixture nests a full run ID both in the workspace path and the Git
	// branch lock path. Avoid repeating its long test name in the temp prefix.
	root, err := os.MkdirTemp("", "af-recovery-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cleanupErr := os.RemoveAll(root); cleanupErr != nil {
			t.Errorf("remove owned recovery fixture: %v", cleanupErr)
		}
	})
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
	if err = os.WriteFile(filepath.Join(codexHome, "acceptance-mode"), []byte("ranked"), 0600); err != nil {
		t.Fatal(err)
	}
	githubDir := filepath.Join(root, "github")
	if err = os.MkdirAll(githubDir, 0700); err != nil {
		t.Fatal(err)
	}
	fixtureEnv := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_STUB":              "1",
		"ALTRUFORGE_ACCEPTANCE_TEST_REPOSITORY":   repository,
		"ALTRUFORGE_ACCEPTANCE_SOURCE_REPOSITORY": source,
		"ALTRUFORGE_ACCEPTANCE_REAL_GIT":          realGit,
		"ALTRUFORGE_ACCEPTANCE_GITHUB_DIR":        githubDir,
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
		"PATH":                        acceptanceStubPath(binDir),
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
	marker := filepath.Join(githubDir, "claim-wait-start")
	deadline := time.Now().Add(90 * time.Second)
	for {
		if _, statErr := os.Stat(marker); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = runCmd.Process.Kill()
			_ = runCmd.Wait()
			t.Fatalf("run did not reach the pending-claim checkpoint: stdout=%q stderr=%q", runStdout.String(), runStderr.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = runCmd.Process.Kill()
	_ = runCmd.Wait()
	if err = os.WriteFile(filepath.Join(githubDir, "claim-wait-release"), []byte("release\n"), 0600); err != nil {
		t.Fatal(err)
	}

	storePath := filepath.Join(config, "altruforge", "runs.sqlite")
	db, err := store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := db.List(t.Context())
	if err != nil || len(runs) != 1 {
		_ = db.Close()
		t.Fatalf("crashed claim left unexpected durable runs: runs=%+v err=%v", runs, err)
	}
	runID := runs[0].ID
	crashed, err := db.Get(t.Context(), runID)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	var before struct {
		ResumePhase    string         `json:"resume_phase"`
		SelectionInput selectionInput `json:"selection_input"`
		Selected       struct {
			TaskID          string `json:"task_id"`
			CandidateSHA256 string `json:"candidate_sha256"`
		} `json:"selected_candidate"`
	}
	if err = json.Unmarshal(crashed.Checkpoint, &before); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if crashed.State != store.Claiming || before.ResumePhase != "selection" ||
		before.SelectionInput.Repository != repository ||
		before.Selected.TaskID != "github:"+repository+"#9" ||
		before.Selected.CandidateSHA256 == "" ||
		before.SelectionInput.Policy.BaseCommit == "" ||
		before.SelectionInput.Policy.PolicyDigest == "" {
		_ = db.Close()
		t.Fatalf("crash did not preserve the selected task before claim recovery: run=%+v checkpoint=%+v", crashed, before)
	}
	effectsBefore, err := db.SideEffects(t.Context(), runID)
	if err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	var claim coordinator.Request
	var claimPayload []byte
	claims := 0
	for _, effect := range effectsBefore {
		if effect.Kind != "github_task_lease" {
			continue
		}
		claims++
		if effect.Status != "intent" {
			_ = db.Close()
			t.Fatalf("crashed claim effect status=%q, want intent", effect.Status)
		}
		claimPayload = append([]byte(nil), effect.Payload...)
		if err = json.Unmarshal(effect.Payload, &claim); err != nil {
			_ = db.Close()
			t.Fatal(err)
		}
	}
	if claims != 1 || claim.RunID != runID || claim.TaskID != before.Selected.TaskID ||
		claim.Holder != before.SelectionInput.Holder ||
		claim.BaseSHA != before.SelectionInput.Policy.BaseCommit ||
		claim.Policy != "sha256:"+before.SelectionInput.Policy.PolicyDigest {
		_ = db.Close()
		t.Fatalf("durable claim intent was not unique and bound to the selected task/base/policy: count=%d claim=%+v checkpoint=%+v", claims, claim, before)
	}
	_ = db.Close()
	if comments := acceptanceClaimComments(githubDir); len(comments) != 1 {
		t.Fatalf("claim command comment count=%d, want exactly one: %q", len(comments), comments)
	}

	now := time.Now().UTC()
	lease := coordinator.Lease{
		SchemaVersion: coordinator.SchemaVersion,
		LeaseID:       "lease_acceptance_recovery",
		TaskID:        claim.TaskID,
		RunID:         runID,
		Holder:        claim.Holder,
		Generation:    1,
		IssuedAt:      now,
		ExpiresAt:     now.Add(time.Duration(claim.DurationSeconds) * time.Second),
		BaseSHA:       claim.BaseSHA,
		BaseRef:       claim.BaseRef,
		PolicyDigest:  claim.Policy,
		StateCommit:   acceptanceLeaseStateCommit,
	}
	state := coordinator.EmptyState()
	state.Generation[lease.TaskID] = lease.Generation
	state.Leases[lease.TaskID] = lease
	state.Reservations[lease.TaskID] = lease
	encodedState, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(githubDir, "lease-state.json"), encodedState, 0600); err != nil {
		t.Fatal(err)
	}

	resumed := runAcceptanceCLIWithEnv(t, testExe, config, binDir, []string{"resume", runID, "--json"}, fixtureEnv)
	if resumed.code != 6 {
		diagnostic, _ := os.ReadFile(filepath.Join(githubDir, "git-fixture-error.txt"))
		t.Fatalf("resumed pending-claim crash exit=%d, want quota pause 6; stdout=%q stderr=%q; controlled Git fixture: %s", resumed.code, resumed.stdout, resumed.stderr, diagnostic)
	}
	assertErrorJSONCode(t, resumed.stdout, 6)
	if !strings.Contains(resumed.stderr, "Progress: Revalidating saved run before explicit resume.") ||
		!strings.Contains(resumed.stderr, "Progress: Selected task "+before.Selected.TaskID) {
		t.Fatalf("explicit resume did not announce recovery of the saved selection: %q", resumed.stderr)
	}

	db, err = store.Open(storePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	recovered, err := db.Get(t.Context(), runID)
	if err != nil {
		t.Fatal(err)
	}
	var after struct {
		ResumePhase    string         `json:"resume_phase"`
		SelectionInput selectionInput `json:"selection_input"`
		Selected       struct {
			TaskID          string `json:"task_id"`
			CandidateSHA256 string `json:"candidate_sha256"`
		} `json:"selected_candidate"`
	}
	if err = json.Unmarshal(recovered.Checkpoint, &after); err != nil {
		t.Fatal(err)
	}
	if recovered.ID != crashed.ID || recovered.State != store.Paused ||
		after.SelectionInput.Repository != before.SelectionInput.Repository ||
		after.SelectionInput.Holder != before.SelectionInput.Holder ||
		after.SelectionInput.Policy.BaseCommit != before.SelectionInput.Policy.BaseCommit ||
		after.SelectionInput.Policy.PolicyDigest != before.SelectionInput.Policy.PolicyDigest ||
		after.Selected.TaskID != before.Selected.TaskID ||
		after.Selected.CandidateSHA256 != before.Selected.CandidateSHA256 {
		t.Fatalf("claim recovery changed run/task/base/policy identity: before=%+v after=%+v run=%+v", before, after, recovered)
	}
	effectsAfter, err := db.SideEffects(t.Context(), runID)
	if err != nil {
		t.Fatal(err)
	}
	completedClaims := 0
	for _, effect := range effectsAfter {
		if effect.Kind == "draft_pr" {
			t.Fatalf("crash recovery unexpectedly persisted a publication intent: %+v", effect)
		}
		if effect.Kind != "github_task_lease" {
			continue
		}
		if effect.Status != "complete" {
			t.Fatalf("recovered task lease effect status=%q, want complete", effect.Status)
		}
		if string(effect.Payload) != string(claimPayload) {
			t.Fatalf("recovered task lease intent changed: got %s want %s", effect.Payload, claimPayload)
		}
		completedClaims++
	}
	if completedClaims != 1 {
		t.Fatalf("recovered run has %d task lease effects, want exactly one", completedClaims)
	}
	if comments := acceptanceClaimComments(githubDir); len(comments) != 1 {
		t.Fatalf("resume submitted another claim comment: %q", comments)
	}
	events, err := db.Events(t.Context(), runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	selectedEvents := 0
	for _, event := range events {
		if event.Type == "task.selected" {
			selectedEvents++
		}
	}
	if selectedEvents != 1 {
		t.Fatalf("run recorded %d task.selected events, want exactly one", selectedEvents)
	}
	if strings.Contains(resumed.stdout+resumed.stderr+runStdout.String()+runStderr.String(), "ACCEPTANCE_SECRET") {
		t.Fatal("a provider or GitHub credential marker leaked in crash recovery output")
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
		"PATH":                        acceptanceStubPath(binDir),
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
	} else {
		var exitErr *exec.ExitError
		if !errors.As(waitErr, &exitErr) || exitErr.ExitCode() != 130 {
			t.Fatalf("cancelled run exited with %v, want documented exit code 130", waitErr)
		}
	}
	assertProcessTerminated(t, childPID)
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

// acceptanceStubPath puts the fixture stubs first so account, provider,
// executor, and Git commands resolve to controlled fakes. The host PATH stays
// available after them because Git for Windows locates its real shell/helper
// runtime through PATH even when the fixture delegates to an absolute git path.
func acceptanceStubPath(binDir string) string {
	existing := os.Getenv("PATH")
	if existing == "" {
		return binDir
	}
	return binDir + string(os.PathListSeparator) + existing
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
	pathValue := path
	if overrides["ALTRUFORGE_ACCEPTANCE_STUB"] == "1" {
		pathValue = acceptanceStubPath(path)
	}
	baseOverrides := map[string]string{
		"ALTRUFORGE_ACCEPTANCE_CHILD": "1",
		"ALTRUFORGE_ACCEPTANCE_ARGS":  string(encoded),
		"XDG_CONFIG_HOME":             config,
		"PATH":                        pathValue,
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

func TestProcessCancelWaitingPublicationMakesNoRemoteRequest(t *testing.T) {
	config := t.TempDir()
	if err := os.MkdirAll(filepath.Join(config, "altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(config, "altruforge", "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	ids := []string{store.NewID(), store.NewID()}
	for _, id := range ids {
		if _, err = db.CreateWithLimits(ctx, id, time.Minute, 1); err != nil {
			t.Fatal(err)
		}
		for i, state := range []store.State{
			store.Preflighting, store.Selecting, store.Claiming, store.Preparing,
			store.Implementing, store.Verifying, store.AwaitingConsent,
		} {
			data, _ := json.Marshal(map[string]string{"state": string(state)})
			if _, err = db.Transition(ctx, id, state, fmt.Sprintf("waiting-%s-%d", id, i),
				"run.state_changed", data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if count, err := db.RecoverInterrupted(ctx, "recovery-while-waiting"); err != nil || count != 0 {
		t.Fatalf("crash recovery changed waiting candidates: count=%d err=%v", count, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir()
	restarted := runAcceptanceCLIWithEnv(t, executable, config, path,
		[]string{"status", ids[0], "--json"}, map[string]string{})
	if restarted.code != 0 || !strings.Contains(restarted.stdout, `"state":"awaiting_consent"`) {
		t.Fatalf("waiting state was not durable across CLI process restart: code=%d stdout=%q stderr=%q", restarted.code, restarted.stdout, restarted.stderr)
	}
	for _, args := range [][]string{
		{"cancel-publication", ids[0], "--json"},
		{"stop", ids[1], "--json"},
	} {
		result := runAcceptanceCLIWithEnv(t, executable, config, path, args, map[string]string{})
		if result.code != 0 {
			t.Fatalf("waiting cancellation subprocess args=%v code=%d stdout=%q stderr=%q", args, result.code, result.stdout, result.stderr)
		}
	}
	db, err = store.Open(filepath.Join(config, "altruforge", "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, id := range ids {
		run, getErr := db.Get(ctx, id)
		if getErr != nil {
			t.Fatal(getErr)
		}
		effects, effectErr := db.SideEffects(ctx, id)
		if effectErr != nil {
			t.Fatal(effectErr)
		}
		if run.State != store.Cancelled || len(effects) != 0 {
			t.Fatalf("cancelled wait state=%s side effects=%+v", run.State, effects)
		}
	}
	if count, err := db.RecoverInterrupted(ctx, "recovery-after-wait"); err != nil || count != 0 {
		t.Fatalf("recovery changed waiting/cancelled runs: count=%d err=%v", count, err)
	}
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
