package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
	"gopkg.in/yaml.v3"
)

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestExecuteRejectsNilOutputWriters(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		stdout io.Writer
		stderr io.Writer
	}{
		{name: "nil stdout/no arguments", stderr: io.Discard},
		{name: "nil stdout/help", args: []string{"--help"}, stderr: io.Discard},
		{name: "nil stderr/no arguments", stdout: io.Discard},
		{name: "nil stderr/help", args: []string{"--help"}, stdout: io.Discard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("Execute(%q) panicked: %v", tc.args, recovered)
				}
			}()

			err := Execute(tc.args, tc.stdout, tc.stderr)
			if err == nil {
				t.Fatalf("Execute(%q) succeeded; want nil output writer error", tc.args)
			}
			message := strings.ToLower(err.Error())
			for _, fragment := range []string{"output writer", "must not be nil"} {
				if !strings.Contains(message, fragment) {
					t.Errorf("Execute(%q) error = %q; want fragment %q", tc.args, err, fragment)
				}
			}
		})
	}
}

func TestRootHelpPropagatesWriteError(t *testing.T) {
	failure := errors.New("help output failed")
	for _, args := range [][]string{nil, {"--help"}, {"-h"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			err := Execute(args, failingWriter{err: failure}, io.Discard)
			if !errors.Is(err, failure) {
				t.Fatalf("Execute(%q) = %v; want underlying writer failure", args, err)
			}
		})
	}
}

func TestRootHelp(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"-h"}} {
		var output bytes.Buffer
		if err := Execute(args, &output, io.Discard); err != nil {
			t.Fatalf("Execute(%q): %v", args, err)
		}
		if !strings.Contains(output.String(), "Usage:") || !strings.Contains(output.String(), "altruforge") {
			t.Fatalf("Execute(%q) produced incomplete help: %q", args, output.String())
		}
	}
}

func TestUnsupportedCommandsFail(t *testing.T) {
	for _, arg := range []string{"unknown", "login", "publish", "--unknown"} {
		if err := Execute([]string{arg}, io.Discard, io.Discard); err == nil {
			t.Errorf("Execute(%q) succeeded", arg)
		}
	}
}

func TestHelpListsOnlyDocumentedCommands(t *testing.T) {
	var out bytes.Buffer
	if err := Execute([]string{"--help"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"doctor", "init", "validate", "auth", "projects", "run", "status", "resume", "stop"} {
		if !strings.Contains(out.String(), name) {
			t.Errorf("help omits %q", name)
		}
	}
	if strings.Contains(out.String(), "login") {
		t.Fatal("help advertises unsupported login command")
	}
}

func TestInitCreatesDisabledManifestWithoutOverwriting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project with spaces 日本語")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Execute([]string{"init", "--path", dir, "--repository", "owner/repo", "--default-branch", "main"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".altruforge", "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("enabled: false")) {
		t.Fatalf("manifest is not disabled: %s", data)
	}
	if _, err = os.Stat(filepath.Join(dir, ".altruforge", "instructions.md")); err != nil {
		t.Fatal(err)
	}
	if err = Execute([]string{"validate", "--path", dir, "--json"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("validate generated disabled manifest: %v", err)
	}
	if err = Execute([]string{"init", "--path", dir, "--repository", "owner/repo", "--default-branch", "main"}, io.Discard, io.Discard); err == nil {
		t.Fatal("second init overwrote existing manifest")
	}
}

func TestInitDetectIsReadOnlyAndExplicitGenerationIsDisabledAndPinned(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/demo\ngo 1.24\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = Execute([]string{"init", "--path", dir, "--detect"}, &out, io.Discard); err != nil {
		t.Fatalf("detect: %v: %s", err, out.String())
	}
	after, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(before) != len(after) || len(after) != 1 || after[0].Name() != "go.mod" {
		t.Fatalf("inspection changed filesystem: before=%v after=%v", before, after)
	}
	if !strings.Contains(out.String(), "go.mod") || !strings.Contains(out.String(), "Approved check commands") {
		t.Fatalf("proposal lacks evidence/unresolved choices: %s", out.String())
	}
	if err = Execute([]string{"init", "--path", dir, "--repository", "owner/repo", "--default-branch", "main", "--detect", "--write", "--coordinator"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("generate: %v", err)
	}
	manifestPath := filepath.Join(dir, ".altruforge", "project.yaml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	workflow, err := os.ReadFile(filepath.Join(dir, ".github", "workflows", "altruforge-coordinator.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "enabled: false") || !strings.Contains(string(workflow), "81960bd1c403f2d1df2805f0cf14b347df0fdabe") {
		t.Fatalf("generated config enabled or lost reviewed pin: %s", text)
	}
	if err = Execute([]string{"validate", "--path", dir}, io.Discard, io.Discard); err != nil {
		t.Fatalf("generated config failed CLI validation: %v", err)
	}
	if err = Execute([]string{"init", "--path", dir, "--repository", "owner/repo", "--default-branch", "main", "--detect", "--write", "--coordinator"}, io.Discard, io.Discard); err == nil {
		t.Fatal("repeat generation should refuse existing files")
	}
}

func TestInitJSONContractAndUnsupportedCombinationsHaveNoSideEffects(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/demo\ngo 1.24\n"), 0600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := Execute([]string{"init", "--detect", "--json", "--path", dir}, &out, io.Discard); err != nil {
		t.Fatalf("detect JSON: %v: %s", err, out.String())
	}
	var response struct {
		SchemaVersion string `json:"schema_version"`
		Stack         string `json:"stack"`
		Evidence      []struct {
			Path string `json:"path"`
		} `json:"evidence"`
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("decode JSON response: %v: %q", err, out.String())
	}
	if response.SchemaVersion != "0.1" || response.Stack != "go_module" ||
		len(response.Evidence) != 1 || response.Evidence[0].Path != "go.mod" ||
		strings.Contains(out.String(), "Detected layout:") {
		t.Fatalf("unexpected JSON contract: %#v; raw=%q", response, out.String())
	}

	for _, args := range [][]string{
		{"init", "--path", dir, "--json"},
		{"init", "--path", dir, "--detect", "--json", "--write"},
		{"init", "--path", dir, "--detect", "--coordinator"},
		{"init", "--path", dir, "--write"},
	} {
		before, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		var stdout bytes.Buffer
		if err = Execute(args, &stdout, io.Discard); err == nil {
			t.Errorf("expected unsupported flags to fail: %v", args)
			continue
		}
		after, readErr := os.ReadDir(dir)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if len(before) != len(after) {
			t.Errorf("unsupported flags %v changed filesystem: before=%v after=%v", args, before, after)
		}
		if _, statErr := os.Stat(filepath.Join(dir, ".altruforge")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("unsupported flags %v created configuration directory: stat err=%v", args, statErr)
		}
	}
}

func TestInitCoordinatorUsesSameImmutablePinAndPreservesFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project with spaces 日本語")
	if err := os.MkdirAll(filepath.Join(dir, ".github", "workflows"), 0700); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(dir, ".github", "workflows", "keep.yml")
	if err := os.WriteFile(existing, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Execute([]string{"init", "--path", dir, "--repository", "Lephiziel/altruforge", "--default-branch", "main", "--coordinator"}, &out, io.Discard); err != nil {
		t.Fatalf("init: %v: %s", err, out.String())
	}
	manifestPath := filepath.Join(dir, ".altruforge", "project.yaml")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("enabled: false")) || bytes.Contains(data, []byte("example/project")) ||
		!bytes.Contains(data, []byte(`repository: "Lephiziel/altruforge"`)) ||
		!bytes.Contains(data, []byte("allow_hosts: [proxy.golang.org, sum.golang.org, storage.googleapis.com]")) {
		t.Fatalf("unexpected generated manifest:\n%s", data)
	}
	if err = Execute([]string{"validate", "--path", dir}, io.Discard, io.Discard); err != nil {
		t.Fatalf("validate generated manifest: %v", err)
	}
	workflow, err := os.ReadFile(filepath.Join(dir, ".github", "workflows", "altruforge-coordinator.yml"))
	if err != nil {
		t.Fatal(err)
	}
	pin := "81960bd1c403f2d1df2805f0cf14b347df0fdabe"
	if bytes.Count(workflow, []byte(pin)) != 2 || bytes.Contains(workflow, []byte("main@")) ||
		!bytes.Contains(workflow, []byte("cancel-in-progress: false")) ||
		!bytes.Contains(workflow, []byte("pull_request_target:\n    types: [closed]")) ||
		!bytes.Contains(workflow, []byte("issue_comment:\n    types: [created]")) ||
		bytes.Contains(workflow, []byte("\n  pull_request:\n")) ||
		bytes.Contains(workflow, []byte("\n  push:\n")) ||
		!bytes.Contains(workflow, []byte("contents: read")) ||
		!bytes.Contains(workflow, []byte("contents: write")) ||
		!bytes.Contains(workflow, []byte("pull-requests: read")) ||
		bytes.Contains(workflow, []byte("actions/checkout")) ||
		bytes.Contains(workflow, []byte("persist-credentials: true")) {
		t.Fatalf("unexpected coordinator workflow:\n%s", workflow)
	}
	example, err := os.ReadFile(filepath.Join("..", "..", "examples", "github-coordinator", "altruforge-coordinator.yml"))
	if err != nil || !bytes.Equal(bytes.TrimSpace(workflow), bytes.TrimSpace(example)) {
		t.Fatalf("generated caller differs from reviewed example: err=%v", err)
	}
	var workflowDocument map[string]any
	if err = yaml.Unmarshal(workflow, &workflowDocument); err != nil {
		t.Fatalf("generated caller is invalid YAML: %v", err)
	}
	reusable, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "lease-coordinator.yml"))
	if err != nil {
		t.Fatal(err)
	}
	reusableText := string(reusable)
	for _, required := range []string{
		"ref: ${{ github.sha }}",
		"ref: ${{ inputs.integration_sha }}",
		"persist-credentials: false",
		"run: go run ./cmd/altruforge coordinator",
	} {
		if !strings.Contains(reusableText, required) {
			t.Errorf("trusted reusable workflow missing %q", required)
		}
	}
	if strings.Contains(reusableText, "github.event.pull_request.head.sha") ||
		strings.Contains(reusableText, "github.event.comment.body") ||
		strings.Contains(reusableText, "GITHUB_TOKEN") {
		t.Fatal("trusted reusable workflow appears to execute untrusted event/PR content with write authority")
	}
	kept, err := os.ReadFile(existing)
	if err != nil || string(kept) != "keep" {
		t.Fatalf("existing file changed: %q, %v", kept, err)
	}
}

func TestInitWithExplicitIdentityNeedsNoExternalCommands(t *testing.T) {
	t.Setenv("PATH", "")
	dir := filepath.Join(t.TempDir(), "No tools 日本語")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := Execute([]string{"init", "--path", dir, "--repository", "owner/repo", "--default-branch", "main"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("local init required an external command: %v", err)
	}
	if err := Execute([]string{"validate", "--path", dir}, io.Discard, io.Discard); err != nil {
		t.Fatalf("local validate required an external command: %v", err)
	}
}

func TestRepositoryFromGitRemoteRedactsCredentialsAndRequiresGitHub(t *testing.T) {
	const marker = "synthetic-origin-token-never-print"
	tests := []struct {
		name     string
		remote   string
		wantRepo string
		wantErr  bool
	}{
		{name: "https with userinfo", remote: "https://alice:" + marker + "@github.com/acme/demo.git", wantRepo: "acme/demo"},
		{name: "ssh URL", remote: "ssh://git:" + marker + "@github.com/acme/demo.git", wantRepo: "acme/demo"},
		{name: "git URL", remote: "git://github.com/acme/demo.git", wantRepo: "acme/demo"},
		{name: "scp style SSH", remote: "git@github.com:acme/demo.git", wantRepo: "acme/demo"},
		{name: "credentials without repository path", remote: "https://alice:" + marker + "@github.com", wantErr: true},
		{name: "malformed path with credentials", remote: "https://alice:" + marker + "@github.com/%zz", wantErr: true},
		{name: "unknown host", remote: "https://alice:" + marker + "@gitlab.example/acme/demo.git", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := repositoryFromGitRemote(tt.remote)
			if (err != nil) != tt.wantErr || got != tt.wantRepo {
				t.Fatalf("repositoryFromGitRemote() = %q, %v; want %q, error=%v", got, err, tt.wantRepo, tt.wantErr)
			}
			if err != nil && strings.Contains(err.Error(), marker) {
				t.Fatalf("origin credentials leaked in error: %v", err)
			}
		})
	}
}

func TestInitRejectsUnsupportedOriginAndInvalidGitBranchBeforeWriting(t *testing.T) {
	repoDir := filepath.Join(t.TempDir(), "gitlab-origin")
	if err := os.MkdirAll(repoDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-b", "main"},
		{"config", "user.email", "test@example.invalid"},
		{"config", "user.name", "Test"},
		{"commit", "--allow-empty", "-m", "init"},
		{"remote", "add", "origin", "https://gitlab.example/acme/demo.git"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main"},
	} {
		cmd := exec.Command("git", append([]string{"-C", repoDir}, args...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	err := Execute([]string{"init", "--path", repoDir, "--default-branch", "main"}, io.Discard, io.Discard)
	if err == nil || ExitCode(err) != 2 {
		t.Fatalf("unsupported origin error=%v exit=%d, want exit 2", err, ExitCode(err))
	}
	if _, statErr := os.Stat(filepath.Join(repoDir, ".altruforge", "project.yaml")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("unsupported origin wrote files: %v", statErr)
	}

	const marker = "synthetic-init-origin-token-never-print"
	setOrigin := exec.Command("git", "-C", repoDir, "remote", "set-url", "origin", "https://alice:"+marker+"@github.com")
	if output, setErr := setOrigin.CombinedOutput(); setErr != nil {
		t.Fatalf("set credential-bearing origin: %v: %s", setErr, output)
	}
	err = Execute([]string{"init", "--path", repoDir, "--default-branch", "main"}, io.Discard, io.Discard)
	if err == nil || ExitCode(err) != 2 || strings.Contains(err.Error(), marker) {
		t.Fatalf("credential-bearing origin diagnostic leaked token or wrong exit: err=%v exit=%d", err, ExitCode(err))
	}

	t.Setenv("PATH", "")
	for _, branch := range []string{"bad..branch", ".bad", "-bad", "bad/", "bad//branch", "bad.lock", "bad@{name}", "bad branch"} {
		dir := filepath.Join(t.TempDir(), "no git required")
		err = Execute([]string{"init", "--path", dir, "--repository", "acme/demo", "--default-branch", branch}, io.Discard, io.Discard)
		if err == nil || ExitCode(err) != 2 {
			t.Errorf("branch %q error=%v exit=%d, want exit 2", branch, err, ExitCode(err))
		}
		if _, statErr := os.Stat(filepath.Join(dir, ".altruforge", "project.yaml")); !errors.Is(statErr, os.ErrNotExist) {
			t.Errorf("invalid branch %q wrote files: %v", branch, statErr)
		}
	}
}

func TestInitLocalMetadataAndWriteFailureAreTruthful(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "local repo")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-b", "main"}, {"config", "user.email", "test@example.invalid"}, {"config", "user.name", "Test"}, {"commit", "--allow-empty", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	for _, args := range [][]string{{"remote", "add", "origin", "https://github.com/acme/demo.git"}, {"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk"}} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	var out bytes.Buffer
	if err := Execute([]string{"init", "--path", dir}, &out, io.Discard); err != nil {
		t.Fatalf("local metadata init: %v: %s", err, out.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, ".altruforge", "project.yaml"))
	if err != nil || !bytes.Contains(data, []byte(`repository: "acme/demo"`)) || !bytes.Contains(data, []byte(`default_branch: "trunk"`)) {
		t.Fatalf("local Git metadata not reflected: err=%v manifest=%q", err, data)
	}

	failed := filepath.Join(t.TempDir(), "partial")
	if err = os.MkdirAll(failed, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(failed, ".github"), []byte("not a directory"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	err = Execute([]string{"init", "--path", failed, "--repository", "acme/demo", "--default-branch", "main", "--coordinator"}, &out, io.Discard)
	if err == nil || strings.Contains(out.String(), "Created disabled manifest") {
		t.Fatalf("write failure reported success: err=%v output=%q", err, out.String())
	}
	if _, statErr := os.Stat(filepath.Join(failed, ".altruforge", "project.yaml")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial files were not cleaned after write failure: %v", statErr)
	}
}

func TestInitRejectsWorkflowDirectorySymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, ".github")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	var out bytes.Buffer
	err := Execute([]string{"init", "--path", root, "--repository", "owner/repo", "--default-branch", "main", "--coordinator"}, &out, io.Discard)
	if err == nil || strings.Contains(out.String(), "Created disabled manifest") {
		t.Fatalf("symlink path result: err=%v output=%q", err, out.String())
	}
	if _, statErr := os.Stat(filepath.Join(root, ".altruforge", "project.yaml")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial manifest remained: %v", statErr)
	}
	entries, readErr := os.ReadDir(outside)
	if readErr != nil || len(entries) != 0 {
		t.Fatalf("wrote through workflow symlink: entries=%v err=%v", entries, readErr)
	}
}

func TestInitRejectsInvalidInputsAndConflictsBeforeSuccess(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	err := Execute([]string{"init", "--path", dir, "--repository", "not-a-repository", "--default-branch", "main"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 2 || strings.Contains(out.String(), "Created disabled manifest") {
		t.Fatalf("invalid repository result: err=%v exit=%d output=%q", err, ExitCode(err), out.String())
	}
	err = Execute([]string{"init", "--path", dir, "--repository", "owner/repo", "--default-branch", "main"}, io.Discard, io.Discard)
	if err != nil {
		t.Fatalf("first init: %v", err)
	}
	conflict := filepath.Join(dir, ".altruforge", "instructions.md")
	if err = os.WriteFile(conflict, []byte("maintainer content"), 0600); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(t.TempDir(), "conflict")
	if err = os.MkdirAll(filepath.Join(fresh, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	conflict = filepath.Join(fresh, ".altruforge", "instructions.md")
	if err = os.WriteFile(conflict, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	err = Execute([]string{"init", "--path", fresh, "--repository", "owner/repo", "--default-branch", "main"}, &out, io.Discard)
	if err == nil || strings.Contains(out.String(), "Created disabled manifest") {
		t.Fatalf("conflict result: err=%v output=%q", err, out.String())
	}
	if _, statErr := os.Stat(filepath.Join(fresh, ".altruforge", "project.yaml")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("partial manifest remained after conflict: %v", statErr)
	}
	kept, readErr := os.ReadFile(conflict)
	if readErr != nil || string(kept) != "keep" {
		t.Fatalf("conflicting user file changed: contents=%q err=%v", kept, readErr)
	}
}

func TestRunPreflightFailsClosedWhenCodexIsMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	var out bytes.Buffer
	err := Execute([]string{"run", "owner/repo", "--json"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 4 {
		t.Fatalf("run error=%v, exit=%d; want missing dependency exit 4", err, ExitCode(err))
	}
	var got map[string]any
	if e := json.Unmarshal(out.Bytes(), &got); e != nil {
		t.Fatalf("JSON output: %v (%s)", e, out.String())
	}
	failure, ok := got["error"].(map[string]any)
	if !ok || failure["code"] != float64(4) {
		t.Fatalf("unexpected result: %#v", got)
	}
}

func TestLocalRunRequiresExplicitModelAuthorizationBeforePreflight(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	err := Execute([]string{"run-local", "/not/a/repository", "task-1", "--task", "fixture task", "--authorize-local"}, io.Discard, io.Discard)
	if err == nil || ExitCode(err) != 4 || !strings.Contains(err.Error(), "--allow-model-use") {
		t.Fatalf("local run error=%v exit=%d; want explicit model-use authorization", err, ExitCode(err))
	}
}

func TestInvalidArgumentsUseContractExitCode(t *testing.T) {
	err := Execute([]string{"projects", "add"}, io.Discard, io.Discard)
	if err == nil || ExitCode(err) != 2 {
		t.Fatalf("error=%v, exit=%d; want invalid-arguments exit 2", err, ExitCode(err))
	}
}

func TestInvalidArgumentsInJSONModeReturnStructuredError(t *testing.T) {
	var out bytes.Buffer
	err := Execute([]string{"run", "--json"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 2 {
		t.Fatalf("error=%v exit=%d", err, ExitCode(err))
	}
	var got struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if decodeErr := json.Unmarshal(out.Bytes(), &got); decodeErr != nil {
		t.Fatalf("JSON: %v (%s)", decodeErr, out.String())
	}
	if got.Error.Code != 2 {
		t.Fatalf("JSON error code=%d; want 2", got.Error.Code)
	}
}

func TestLogoutLeavesSharedSessionsOwnedByTheirTools(t *testing.T) {
	for _, backend := range []string{"github", "codex"} {
		var out bytes.Buffer
		if err := Execute([]string{"auth", "logout", backend}, &out, io.Discard); err != nil {
			t.Fatalf("logout %s: %v", backend, err)
		}
		if !strings.Contains(out.String(), "user-owned") {
			t.Fatalf("logout %s did not explain session ownership: %q", backend, out.String())
		}
	}
}

func TestDoctorJSONReportsUnverifiedCapabilitiesAsNotReady(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	err := Execute([]string{"doctor", "--json"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 4 {
		t.Fatalf("doctor error=%v, exit=%d; want capability-not-ready exit 4", err, ExitCode(err))
	}
	var got struct {
		Details struct {
			Ready  bool `json:"ready"`
			Checks []struct {
				Name   string `json:"name"`
				Detail string `json:"detail"`
			} `json:"checks"`
		} `json:"details"`
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if e := json.Unmarshal(out.Bytes(), &got); e != nil {
		t.Fatalf("JSON output: %v (%s)", e, out.String())
	}
	if got.Error.Code != 4 {
		t.Fatalf("doctor error=%+v", got.Error)
	}
	if got.Details.Ready {
		t.Fatal("doctor claimed readiness without verified capabilities")
	}
}

func TestCodexVersionDiagnosticUsesAdapterAllowlist(t *testing.T) {
	for _, tc := range []struct {
		name        string
		output      string
		err         error
		wantOK      bool
		wantMessage string
	}{
		{name: "supported baseline", output: "codex-cli 0.171.0\n", wantOK: true, wantMessage: "compatible codex-cli 0.171.0"},
		{name: "unqualified candidate", output: "codex-cli 0.178.0\n", wantMessage: "found codex-cli 0.178.0; require 0.171.0"},
		{name: "unknown version", output: "codex-cli nightly\n", wantMessage: "found codex-cli nightly; require 0.171.0"},
		{name: "malformed output", output: "unexpected version output\n", wantMessage: "incompatible version; require codex-cli 0.171.0"},
		{name: "version command failed", err: errors.New("synthetic process failure"), wantMessage: "cannot determine Codex version"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gotOK, gotMessage := codexVersionDiagnostic([]byte(tc.output), tc.err)
			if gotOK != tc.wantOK || gotMessage != tc.wantMessage {
				t.Fatalf("codexVersionDiagnostic() = (%t, %q), want (%t, %q)", gotOK, gotMessage, tc.wantOK, tc.wantMessage)
			}
		})
	}
}

func TestGenericExecutionFailureUsesExitCodeFive(t *testing.T) {
	if got := ExitCode(errors.New("verification failed")); got != 5 {
		t.Fatalf("ExitCode = %d; want execution failure 5", got)
	}
}

func TestStatusReadsPersistedRunByID(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "altruforge")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	const id = "run_0123456789abcdef0123456789abcdef"
	if _, err = db.CreateWithLimits(context.Background(), id, 30*60*1e9, 2); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = Execute([]string{"status", id, "--json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	runs, ok := got["runs"].([]any)
	if !ok || len(runs) != 1 {
		t.Fatalf("status runs=%#v", got["runs"])
	}
	run := runs[0].(map[string]any)
	if run["run_id"] != id || run["state"] != "created" {
		t.Fatalf("status=%#v", got)
	}
}

func TestStopPersistsRequestAndWaitsForTerminalRun(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	stubStopCleanup(t, func(context.Context, string) error { return nil })
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	id := "run_0123456789abcdef0123456789abcdef"
	if _, err = db.CreateWithLimits(context.Background(), id, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(context.Background(), id, store.Preflighting, "stop-test-preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(context.Background(), id, store.Selecting, "stop-test-selecting", "run.state_changed", json.RawMessage(`{"state":"selecting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(context.Background(), id, store.Claiming, "stop-test-claiming", "run.state_changed", json.RawMessage(`{"state":"claiming"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(context.Background(), id, store.Preparing, "stop-test-preparing", "run.state_changed", json.RawMessage(`{"state":"preparing"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(context.Background(), id, store.Implementing, "stop-test-implementing", "run.state_changed", json.RawMessage(`{"state":"implementing"}`)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	releaseOwner, owner, err := acquireRuntimeLock(id)
	if err != nil || releaseOwner == nil || owner != "" {
		t.Fatalf("acquire test runtime owner: release=%v owner=%q err=%v", releaseOwner != nil, owner, err)
	}
	path, err := stopRequestPath(id)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		defer releaseOwner()
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for range ticker.C {
			if _, statErr := os.Stat(path); statErr == nil {
				_ = os.Remove(path)
				break
			}
		}
		other, openErr := openRunStore()
		if openErr == nil {
			defer other.Close()
			_, _ = other.Transition(context.Background(), id, store.Cancelled, "stop-test-cancelled", "run.state_changed", json.RawMessage(`{"state":"cancelled"}`))
		}
	}()
	var out bytes.Buffer
	if err = Execute([]string{"stop", id}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "termination confirmed") {
		t.Fatalf("stop did not confirm cancellation: %q", out.String())
	}
}

func TestStopPausedHandoffDoesNotClaimWorkerTermination(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	stubStopCleanup(t, func(context.Context, string) error { return nil })
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	const id = "run_3123456789abcdef0123456789abcdef"
	ctx := context.Background()
	if _, err = db.CreateWithLimits(ctx, id, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, id, store.Preflighting, "paused-preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, id, store.Paused, "paused-handoff", "run.state_changed", json.RawMessage(`{"state":"paused"}`)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	var out bytes.Buffer
	if err = Execute([]string{"stop", id, "--json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var report struct {
		TerminationConfirmed bool `json:"termination_confirmed"`
		Cancelled            bool `json:"cancelled"`
	}
	if err = json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if !report.TerminationConfirmed || report.Cancelled {
		t.Fatalf("quiescent paused run should report no cancellation and confirmed no active worker: %s", out.String())
	}
}

func TestStopCancelsLivePausedPublicationContinuation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	stubStopCleanup(t, func(context.Context, string) error { return nil })
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	const id = "run_4123456789abcdef0123456789abcdef"
	ctx := context.Background()
	if _, err = db.CreateWithLimits(ctx, id, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, id, store.Preflighting, "live-paused-preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, id, store.Paused, "live-paused-handoff", "run.state_changed", json.RawMessage(`{"state":"paused"}`)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	ownerRelease, owner, err := acquireRuntimeLock(id)
	if err != nil || ownerRelease == nil || owner != "" {
		t.Fatalf("acquire simulated owner lock: release=%v owner=%q err=%v", ownerRelease != nil, owner, err)
	}
	ownerCtx, ownerCancel := context.WithCancel(context.Background())
	defer ownerCancel()
	go func() {
		watchStopRequest(ownerCtx, id, ownerCancel)
		ownerRelease()
	}()
	var out bytes.Buffer
	if err = Execute([]string{"stop", id, "--json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var report struct {
		State                store.State `json:"state"`
		Cancelled            bool        `json:"cancelled"`
		TerminationConfirmed bool        `json:"termination_confirmed"`
	}
	if err = json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if report.State != store.Paused || !report.Cancelled || !report.TerminationConfirmed {
		t.Fatalf("live publication continuation was not cancelled and awaited: %s", out.String())
	}
}

func TestStopPausedRunDoesNotWaitForUnrelatedRuntimeOwner(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	cleanedRun := ""
	stubStopCleanup(t, func(_ context.Context, runID string) error {
		cleanedRun = runID
		return nil
	})
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	const pausedID = "run_8123456789abcdef0123456789abcdef"
	const activeID = "run_9123456789abcdef0123456789abcdef"
	ctx := context.Background()
	if _, err = db.CreateWithLimits(ctx, pausedID, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, pausedID, store.Preflighting, "other-owner-preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, pausedID, store.Paused, "other-owner-paused", "run.state_changed", json.RawMessage(`{"state":"paused"}`)); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()

	releaseOwner, owner, err := acquireRuntimeLock(activeID)
	if err != nil || releaseOwner == nil || owner != "" {
		t.Fatalf("acquire unrelated runtime owner: release=%v owner=%q err=%v", releaseOwner != nil, owner, err)
	}
	defer releaseOwner()
	var out bytes.Buffer
	if err = Execute([]string{"stop", pausedID, "--json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var report struct {
		State                store.State `json:"state"`
		Cancelled            bool        `json:"cancelled"`
		TerminationConfirmed bool        `json:"termination_confirmed"`
	}
	if err = json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	stopPath, err := stopRequestPath(pausedID)
	if err != nil {
		t.Fatal(err)
	}
	if report.State != store.Paused || report.Cancelled || !report.TerminationConfirmed {
		t.Fatalf("stop for an inactive run was confused by unrelated owner %s: %s", activeID, out.String())
	}
	if cleanedRun != pausedID {
		t.Fatalf("stop cleaned run %q; want only requested run %q", cleanedRun, pausedID)
	}
	if _, err = os.Stat(stopPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stop request was incorrectly sent to inactive run: stat err=%v", err)
	}
}

func TestStopPausedRunDoesNotConfirmWhenUnrelatedOwnerPreventsCleanup(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	stubStopCleanup(t, func(context.Context, string) error {
		return errors.New("Docker worker cleanup could not be confirmed")
	})
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	const pausedID = "run_a123456789abcdef0123456789abcdef"
	const activeID = "run_b123456789abcdef0123456789abcdef"
	ctx := context.Background()
	if _, err = db.CreateWithLimits(ctx, pausedID, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, pausedID, store.Preflighting, "paused-cleanup-preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, pausedID, store.Paused, "paused-cleanup-handoff", "run.state_changed", json.RawMessage(`{"state":"paused"}`)); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	releaseOwner, owner, err := acquireRuntimeLock(activeID)
	if err != nil || releaseOwner == nil || owner != "" {
		t.Fatalf("acquire unrelated runtime owner: release=%v owner=%q err=%v", releaseOwner != nil, owner, err)
	}
	defer releaseOwner()
	var out bytes.Buffer
	err = Execute([]string{"stop", pausedID, "--json"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 5 {
		t.Fatalf("stop error=%v, exit=%d; want unconfirmed cleanup exit 5", err, ExitCode(err))
	}
	if strings.Contains(out.String(), `"termination_confirmed":true`) {
		t.Fatalf("stop claimed termination while cleanup failed: %s", out.String())
	}
}

func TestStopOwnerHandoffRequiresCleanupOfRequestedRunWorkers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	cleanupRun := ""
	stubStopCleanup(t, func(_ context.Context, runID string) error {
		cleanupRun = runID
		return errors.New("requested run worker remains")
	})
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	const runA = "run_a123456789abcdef0123456789abcdef"
	const runB = "run_b123456789abcdef0123456789abcdef"
	if _, err = db.CreateWithLimits(context.Background(), runA, time.Minute, 1); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	releaseA, owner, err := acquireRuntimeLock(runA)
	if err != nil || releaseA == nil || owner != "" {
		t.Fatalf("acquire run A lock: release=%v owner=%q err=%v", releaseA != nil, owner, err)
	}
	result := make(chan error, 1)
	output := make(chan string, 1)
	go func() {
		var out bytes.Buffer
		stopErr := Execute([]string{"stop", runA, "--json"}, &out, io.Discard)
		output <- out.String()
		result <- stopErr
	}()

	stopPath, err := stopRequestPath(runA)
	if err != nil {
		releaseA()
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, statErr := os.Stat(stopPath); statErr == nil {
			break
		}
		if time.Now().After(deadline) {
			releaseA()
			t.Fatal("stop A did not create its cancellation request")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A exits after stop begins waiting. B takes over before the stop loop's
	// next poll, while the injected cleanup reports A's worker is still alive.
	releaseA()
	releaseB, owner, err := acquireRuntimeLock(runB)
	if err != nil || releaseB == nil || owner != "" {
		t.Fatalf("run B did not acquire the handed-off lock: release=%v owner=%q err=%v", releaseB != nil, owner, err)
	}
	defer releaseB()

	select {
	case err = <-result:
	case <-time.After(5 * time.Second):
		t.Fatal("stop A did not finish after lock ownership changed to B")
	}
	if err == nil || ExitCode(err) != 5 {
		t.Fatalf("stop A error=%v, exit=%d; want unconfirmed worker cleanup exit 5", err, ExitCode(err))
	}
	select {
	case out := <-output:
		if strings.Contains(out, `"termination_confirmed":true`) {
			t.Fatalf("stop A confirmed termination while its worker remained: %s", out)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stop A did not return its output")
	}
	if cleanupRun != runA {
		t.Fatalf("owner handoff cleaned run %q; want only requested run %q", cleanupRun, runA)
	}
	probeRelease, currentOwner, err := acquireRuntimeLock("")
	if err != nil {
		t.Fatalf("inspect B lock after stop A: %v", err)
	}
	if probeRelease != nil || currentOwner != runB {
		if probeRelease != nil {
			probeRelease()
		}
		t.Fatalf("stop A disturbed B's runtime lock: acquired=%v owner=%q", probeRelease != nil, currentOwner)
	}
}

func TestStopRepeatedAfterCleanupFailureDoesNotConfirmTermination(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	cleanupCalls := 0
	stubStopCleanup(t, func(context.Context, string) error {
		cleanupCalls++
		return errors.New("owned worker remains")
	})
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	const id = "run_5123456789abcdef0123456789abcdef"
	ctx := context.Background()
	if _, err = db.CreateWithLimits(ctx, id, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	for _, state := range []store.State{
		store.Preflighting, store.Selecting, store.Claiming,
		store.Preparing, store.Implementing,
	} {
		if _, err = db.Transition(ctx, id, state, "cleanup-failure-"+string(state), "run.state_changed", json.RawMessage(`{"state":"`+string(state)+`"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}

	releaseOwner, owner, err := acquireRuntimeLock(id)
	if err != nil || releaseOwner == nil || owner != "" {
		t.Fatalf("acquire test runtime owner: release=%v owner=%q err=%v", releaseOwner != nil, owner, err)
	}
	stopPath, err := stopRequestPath(id)
	if err != nil {
		releaseOwner()
		t.Fatal(err)
	}
	recoveredToPaused := make(chan error, 1)
	go func() {
		defer releaseOwner()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		ticker := time.NewTicker(5 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-deadline.C:
				recoveredToPaused <- errors.New("stop request was not observed")
				return
			case <-ticker.C:
				if _, statErr := os.Stat(stopPath); statErr == nil {
					_ = os.Remove(stopPath)
					other, openErr := openRunStore()
					if openErr != nil {
						recoveredToPaused <- openErr
						return
					}
					_, transitionErr := other.Transition(context.Background(), id, store.Paused, "cleanup-failure-paused", "run.state_changed", json.RawMessage(`{"state":"paused"}`))
					_ = other.Close()
					recoveredToPaused <- transitionErr
					return
				}
			}
		}
	}()

	for attempt := 0; attempt < 2; attempt++ {
		var out bytes.Buffer
		stopCtx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		err = ExecuteContext(stopCtx, []string{"stop", id, "--json"}, &out, io.Discard)
		cancel()
		if err == nil || ExitCode(err) != 5 {
			t.Fatalf("stop attempt %d error=%v exit=%d; want cleanup failure 5", attempt+1, err, ExitCode(err))
		}
		if strings.Contains(out.String(), `"termination_confirmed":true`) {
			t.Fatalf("stop attempt %d claimed termination while owned worker remained: %s", attempt+1, out.String())
		}
		if attempt == 0 {
			if err = <-recoveredToPaused; err != nil {
				t.Fatalf("simulate first stop pause: %v", err)
			}
			stored, getErr := openRunStore()
			if getErr != nil {
				t.Fatal(getErr)
			}
			run, getErr := stored.Get(context.Background(), id)
			_ = stored.Close()
			if getErr != nil || run.State != store.Paused {
				t.Fatalf("first stop did not leave run paused: state=%s err=%v", run.State, getErr)
			}
		}
	}
	if cleanupCalls != 2 {
		t.Fatalf("cleanup invoked %d times, want one attempt per stop", cleanupCalls)
	}
}

func TestStopCleanupTimeoutDoesNotConfirmTermination(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	stubStopCleanup(t, func(ctx context.Context, _ string) error {
		<-ctx.Done()
		return ctx.Err()
	})
	db, err := openRunStore()
	if err != nil {
		t.Fatal(err)
	}
	const id = "run_6123456789abcdef0123456789abcdef"
	if _, err = db.CreateWithLimits(context.Background(), id, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(context.Background(), id, store.Preflighting, "cleanup-timeout-preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(context.Background(), id, store.Paused, "cleanup-timeout-paused", "run.state_changed", json.RawMessage(`{"state":"paused"}`)); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	var out bytes.Buffer
	err = ExecuteContext(ctx, []string{"stop", id, "--json"}, &out, io.Discard)
	if err == nil {
		t.Fatalf("stop unexpectedly confirmed termination: %s", out.String())
	}
	if strings.Contains(out.String(), `"termination_confirmed":true`) {
		t.Fatalf("stop claimed termination after cleanup timed out: %s", out.String())
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("stop cleanup exceeded its context deadline by too much: %s", elapsed)
	}
}

func stubStopCleanup(t *testing.T, cleanup func(context.Context, string) error) {
	t.Helper()
	previous := stopWorkerCleanup
	stopWorkerCleanup = cleanup
	t.Cleanup(func() { stopWorkerCleanup = previous })
}

func TestPublishedStatusExposesOnlyHandoffMetadata(t *testing.T) {
	raw := []byte(`{"publication":{"pull_request":{"url":"https://github.com/o/r/pull/12","number":12,"draft":true,"head_sha":"abc","upstream_checks":"unknown"}},"provider_ref":"private-thread"}`)
	got := publishedStatus(raw)
	if got["url"] != "https://github.com/o/r/pull/12" || got["upstream_checks"] != "unknown" {
		t.Fatalf("published status=%#v", got)
	}
	if _, ok := got["provider_ref"]; ok {
		t.Fatalf("status leaked unrelated checkpoint data: %#v", got)
	}
}

func TestProjectsAreStoredLocally(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	if err := Execute([]string{"projects", "add", "owner/repo"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Execute([]string{"projects", "list", "--json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"owner/repo"`) {
		t.Fatalf("project not listed: %s", out.String())
	}
	if err := Execute([]string{"projects", "remove", "owner/repo"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}
