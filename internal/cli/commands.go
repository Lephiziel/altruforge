package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/agent/codex"
	"github.com/Lephiziel/altruforge/internal/executor"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/onboarding"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

func output(cmd *cobra.Command, jsonMode bool, value any, human string) error {
	if jsonMode {
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetEscapeHTML(false)
		return enc.Encode(value)
	}
	_, err := fmt.Fprintln(cmd.OutOrStdout(), human)
	return err
}

func newDoctorCommand() *cobra.Command {
	var jsonMode bool
	cmd := &cobra.Command{Use: "doctor", Short: "Check required local tools and capabilities", Args: cobra.NoArgs}
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
		defer cancel()
		type check struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
			Detail    string `json:"detail"`
		}
		checks := []check{}
		gitPath, gitErr := exec.LookPath("git")
		checks = append(checks, check{Name: "git", Available: gitErr == nil, Detail: availablePath(gitPath, gitErr)})
		ghPath, ghErr := exec.LookPath("gh")
		checks = append(checks, check{Name: "github_cli", Available: ghErr == nil, Detail: availablePath(ghPath, ghErr)})
		if ghErr == nil {
			ghStatus := exec.CommandContext(ctx, ghPath, "auth", "status", "--hostname", "github.com")
			ghStatus.Stdout, ghStatus.Stderr = io.Discard, io.Discard
			authErr := ghStatus.Run()
			checks = append(checks, check{Name: "github_auth", Available: authErr == nil, Detail: statusDetail(authErr, "authenticated", "not authenticated or status unavailable")})
		} else {
			checks = append(checks, check{Name: "github_auth", Detail: "GitHub CLI is not installed"})
		}
		codexPath, codexErr := exec.LookPath("codex")
		checks = append(checks, check{Name: "codex_cli", Available: codexErr == nil, Detail: availablePath(codexPath, codexErr)})
		codexVersionOK, codexAuthOK := false, false
		if codexErr == nil {
			versionOut, versionErr := exec.CommandContext(ctx, codexPath, "--version").Output()
			versionOK, detail := codexVersionDiagnostic(versionOut, versionErr)
			codexVersionOK = versionOK
			checks = append(checks, check{Name: "codex_version", Available: versionOK, Detail: detail})
			login := exec.CommandContext(ctx, codexPath, "login", "status")
			login.Stdout, login.Stderr = io.Discard, io.Discard
			loginErr := login.Run()
			codexAuthOK = loginErr == nil
			checks = append(checks, check{Name: "codex_auth", Available: loginErr == nil, Detail: statusDetail(loginErr, "authenticated", "not authenticated or status unavailable")})
		} else {
			checks = append(checks, check{Name: "codex_version", Detail: "Codex CLI is not installed"}, check{Name: "codex_auth", Detail: "Codex CLI is not installed"})
		}
		dockerPath, dockerErr := exec.LookPath("docker")
		checks = append(checks, check{Name: "docker_cli", Available: dockerErr == nil, Detail: availablePath(dockerPath, dockerErr)})
		var dockerErrDetail string
		if dockerErr == nil {
			if capabilityErr := (executor.Executor{Docker: dockerPath}).CheckCapabilities(ctx); capabilityErr != nil {
				dockerErrDetail = capabilityErr.Error()
			}
		}
		dockerReady := dockerErr == nil && dockerErrDetail == ""
		dockerDetail := "Docker daemon resource limits are available"
		if dockerErr != nil {
			dockerDetail = "Docker CLI is not installed"
		} else if dockerErrDetail != "" {
			dockerDetail = "Docker Engine unavailable or missing required resource limits"
		}
		checks = append(checks, check{Name: "docker_executor", Available: dockerReady, Detail: dockerDetail})
		profileOK := false
		profileDetail := "Codex CLI is not installed"
		if codexErr == nil && codexVersionOK && codexAuthOK {
			workingDir, cwdErr := os.Getwd()
			if cwdErr != nil {
				profileDetail = "cannot determine working directory"
			} else if profileErr := (&codex.Agent{Binary: codexPath}).VerifyProfile(ctx, workingDir); profileErr != nil {
				profileDetail = "workspace-only profile verification failed"
			} else {
				profileOK = true
				profileDetail = "active workspace-only profile verified by Codex app-server"
			}
		} else if codexErr == nil {
			profileDetail = "compatible authenticated Codex CLI is required"
		}
		checks = append(checks, check{Name: "codex_workspace_only", Available: profileOK, Detail: profileDetail})
		ready := gitErr == nil && ghErr == nil && codexErr == nil && dockerErr == nil && dockerReady
		for _, c := range checks {
			if (c.Name == "github_auth" || c.Name == "codex_version" || c.Name == "codex_auth" || c.Name == "codex_workspace_only") && !c.Available {
				ready = false
			}
		}
		report := map[string]any{"schema_version": "0.1", "host_os": runtime.GOOS, "ready": ready, "checks": checks}
		if !ready {
			if jsonMode {
				return exitError{code: 4, err: errors.New("one or more required dependencies or capabilities are unavailable"), details: report}
			}
			for _, c := range checks {
				state := "unavailable"
				if c.Available {
					state = "ready"
				}
				if c.Detail != "" {
					if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: %s (%s)\n", c.Name, state, c.Detail); err != nil {
						return err
					}
				} else if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", c.Name, state); err != nil {
					return err
				}
			}
			return exitError{code: 4, err: errors.New("one or more required dependencies or capabilities are unavailable")}
		}
		if jsonMode {
			if err := output(cmd, true, report, ""); err != nil {
				return err
			}
			return nil
		}
		for _, c := range checks {
			state := "unavailable"
			if c.Available {
				state = "ready"
			}
			if c.Detail != "" {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: %s (%s)\n", c.Name, state, c.Detail); err != nil {
					return err
				}
			} else {
				if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", c.Name, state); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return cmd
}

func availablePath(path string, err error) string {
	if err != nil {
		return "not found on PATH"
	}
	return path
}
func codexVersionDiagnostic(output []byte, err error) (bool, string) {
	if err != nil {
		return false, "cannot determine Codex version"
	}
	fields := strings.Fields(string(output))
	if len(fields) != 2 || fields[0] != "codex-cli" {
		return false, "incompatible version; require codex-cli " + codex.SupportedCLIVersion
	}
	if !codex.IsSupportedCLIVersion(fields[1]) {
		return false, "found codex-cli " + fields[1] + "; require " + codex.SupportedCLIVersion
	}
	return true, "compatible codex-cli " + fields[1]
}

func statusDetail(err error, success, failure string) string {
	if err == nil {
		return success
	}
	return failure
}

func newInitCommand() *cobra.Command {
	var path, repository, defaultBranch string
	var coordinator, detect, writeDetected, jsonMode bool
	cmd := &cobra.Command{Use: "init", Short: "Create a disabled project manifest and local instructions", Args: cobra.NoArgs}
	cmd.Flags().StringVar(&path, "path", ".", "Project directory")
	cmd.Flags().StringVar(&repository, "repository", "", "Target repository as owner/name (defaults to local origin)")
	cmd.Flags().StringVar(&defaultBranch, "default-branch", "", "Target repository default branch (defaults to local origin/HEAD)")
	cmd.Flags().BoolVar(&coordinator, "coordinator", false, "Also create the pinned GitHub lease-coordinator caller workflow")
	cmd.Flags().BoolVar(&detect, "detect", false, "Inspect allowlisted repository metadata and propose settings")
	cmd.Flags().BoolVar(&writeDetected, "write", false, "Write the disabled configuration after detection (requires --detect)")
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		// Reject unsupported output/generation combinations before inspecting the
		// project or creating directories. Plain init remains human-output only.
		if writeDetected && !detect {
			return exitError{code: 2, err: errors.New("--write requires --detect")}
		}
		if jsonMode && !detect {
			return exitError{code: 2, err: errors.New("--json is supported only with --detect")}
		}
		if writeDetected && jsonMode {
			return exitError{code: 2, err: errors.New("--json cannot be combined with --write")}
		}
		if detect && coordinator && !writeDetected {
			return exitError{code: 2, err: errors.New("--coordinator with --detect requires --write")}
		}
		root, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if detect {
			proposal, detectErr := onboarding.Detect(root)
			if detectErr != nil {
				return exitError{code: 2, err: fmt.Errorf("inspect repository: %w", detectErr)}
			}
			if jsonMode {
				if err = output(cmd, true, proposal, ""); err != nil {
					return err
				}
			} else if err = printProposal(cmd, proposal); err != nil {
				return err
			}
			if !writeDetected {
				return nil
			}
			return createInitFiles(root, repository, defaultBranch, coordinator, cmd)
		}
		return createInitFiles(root, repository, defaultBranch, coordinator, cmd)
	}
	return cmd
}

func printProposal(cmd *cobra.Command, proposal onboarding.Proposal) error {
	if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Detected layout: %s (%s confidence)\n", proposal.Stack, proposal.Confidence); err != nil {
		return err
	}
	for _, item := range proposal.Evidence {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Evidence: %s — %s\n", item.Path, item.Detail); err != nil {
			return err
		}
	}
	for _, item := range proposal.Suggested {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Suggestion: %s\n", item); err != nil {
			return err
		}
	}
	for _, item := range proposal.Unresolved {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Review required: %s\n", item); err != nil {
			return err
		}
	}
	for _, item := range proposal.Untrusted {
		if _, err := fmt.Fprintf(cmd.OutOrStdout(), "Untrusted (not read/executed): %s\n", item); err != nil {
			return err
		}
	}
	return nil
}

func createInitFiles(root, repository, defaultBranch string, coordinator bool, cmd *cobra.Command) error {
	var err error
	if repository == "" {
		repository, err = localRepository(root)
		if err != nil {
			return exitError{code: 2, err: fmt.Errorf("cannot determine target repository: %w (pass --repository owner/name)", err)}
		}
	}
	if !repositoryPattern.MatchString(repository) {
		return exitError{code: 2, err: errors.New("invalid repository: expected owner/name")}
	}
	if defaultBranch == "" {
		defaultBranch, err = localDefaultBranch(root)
		if err != nil {
			return exitError{code: 2, err: fmt.Errorf("cannot determine target default branch: %w (pass --default-branch)", err)}
		}
	}
	if !validGitBranchName(defaultBranch) {
		return exitError{code: 2, err: errors.New("invalid default branch: expected a valid Git branch name")}
	}
	dir := filepath.Join(root, ".altruforge")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create project configuration directory: %w", err)
	}
	manifestPath := filepath.Join(dir, "project.yaml")
	instructions := filepath.Join(dir, "instructions.md")
	targets := []struct {
		path string
		data []byte
	}{
		{manifestPath, []byte(strings.NewReplacer("{{repository}}", strconv.Quote(repository), "{{default_branch}}", strconv.Quote(defaultBranch)).Replace(disabledManifest))},
		{instructions, []byte("# Project instructions\n\nAdd project-specific guidance for AI-assisted contributions.\n")},
	}
	if coordinator {
		targets = append(targets, struct {
			path string
			data []byte
		}{filepath.Join(root, ".github", "workflows", "altruforge-coordinator.yml"), []byte(coordinatorCallerWorkflow)})
	}
	for _, target := range targets {
		if _, statErr := os.Lstat(target.path); statErr == nil {
			return fmt.Errorf("refusing to overwrite existing file %s", target.path)
		} else if !errors.Is(statErr, os.ErrNotExist) {
			return fmt.Errorf("inspect %s: %w", target.path, statErr)
		}
	}
	created := make([]string, 0, len(targets))
	for _, target := range targets {
		if err = checkSafeParent(root, target.path); err != nil {
			removeCreatedFiles(created)
			return fmt.Errorf("onboarding incomplete; cannot write %s: %w", target.path, err)
		}
		if err = os.MkdirAll(filepath.Dir(target.path), 0700); err != nil {
			removeCreatedFiles(created)
			return fmt.Errorf("create directory for %s: %w", target.path, err)
		}
		if err = writeExclusive(target.path, target.data, 0600); err != nil {
			removeCreatedFiles(created)
			return fmt.Errorf("onboarding incomplete; create %s: %w", target.path, err)
		}
		created = append(created, target.path)
	}
	if _, err = fmt.Fprintf(cmd.OutOrStdout(), "Created disabled manifest: %s\nCreated local instructions: %s\n", manifestPath, instructions); err != nil {
		removeCreatedFiles(created)
		return fmt.Errorf("onboarding files were created but success output failed: %w", err)
	}
	if coordinator {
		if _, err = fmt.Fprintf(cmd.OutOrStdout(), "Created pinned coordinator caller: %s\n", targets[2].path); err != nil {
			removeCreatedFiles(created)
			return fmt.Errorf("onboarding files were created but success output failed: %w", err)
		}
	}
	_, err = fmt.Fprintln(cmd.OutOrStdout(), "Review the generated policy and integration; the project remains disabled.")
	return err
}

const disabledManifest = `schema_version: '0.1'
enabled: false
project:
  repository: {{repository}}
  default_branch: {{default_branch}}
tasks:
  source: github_issues
  required_labels: [agent-ready]
  excluded_labels: [security, needs-design]
  selection: agent_ranked
  max_active_leases: 1
  max_open_pull_requests: 2
instructions: [.altruforge/instructions.md]
policy:
  allowed_paths: [cmd/**, internal/**, docs/**, spec/**, README.md]
  denied_paths: [.altruforge/**, .github/**, LICENSE, NOTICE]
agent:
  backend: codex
  independent_review: true
execution:
  backend: docker
  image: docker.io/library/golang:1.27
  platform: linux/amd64
  network:
    mode: allowlist
    # proxy.golang.org may redirect module archives to this exact storage host.
    allow_hosts: [proxy.golang.org, sum.golang.org, storage.googleapis.com]
  cpus: 2
  memory_mb: 4096
checks:
  - id: tests
    argv: [go, test, ./...]
    timeout_seconds: 600
    required: true
  - id: vet
    argv: [go, vet, ./...]
    timeout_seconds: 300
    required: true
limits:
  max_duration_seconds: 1800
  max_attempts: 2
publication:
  mode: review
  draft: true
  auto_merge: false
  branch_prefix: altruforge/
`

const coordinatorCallerWorkflow = `name: Altruforge task coordination

on:
  issue_comment:
    types: [created]
  pull_request_target:
    types: [closed]

permissions:
  contents: read
  issues: read
  pull-requests: read

concurrency:
  group: altruforge-coordinator-${{ github.repository }}-${{ github.event.issue.number || github.event.pull_request.number }}
  cancel-in-progress: false

jobs:
  coordinator:
    permissions:
      contents: write
      issues: write
      pull-requests: read
    uses: Lephiziel/altruforge/.github/workflows/lease-coordinator.yml@81960bd1c403f2d1df2805f0cf14b347df0fdabe
    with:
      integration_sha: 81960bd1c403f2d1df2805f0cf14b347df0fdabe
`

var repositoryPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func localRepository(root string) (string, error) {
	out, err := exec.Command("git", "-C", root, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return "", errors.New("cannot read local origin URL")
	}
	return repositoryFromGitRemote(string(out))
}

func repositoryFromGitRemote(remote string) (string, error) {
	remote = strings.TrimSpace(remote)
	var host, remotePath string
	if !strings.Contains(remote, "://") {
		sshTarget := remote
		if at := strings.LastIndex(sshTarget, "@"); at >= 0 {
			sshTarget = sshTarget[at+1:]
		}
		if candidateHost, candidatePath, found := strings.Cut(sshTarget, ":"); found && !strings.Contains(candidateHost, "/") {
			host, remotePath = candidateHost, candidatePath
		}
	}
	if host == "" {
		parsed, err := url.Parse(remote)
		if err != nil {
			return "", errors.New("origin URL is invalid; pass --repository owner/name")
		}
		if parsed.Scheme != "https" && parsed.Scheme != "ssh" && parsed.Scheme != "git" {
			return "", errors.New("origin is not a supported GitHub URL; pass --repository owner/name")
		}
		host, remotePath = parsed.Hostname(), parsed.Path
		if parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Opaque != "" {
			return "", errors.New("origin URL must identify a GitHub repository without query or fragment; pass --repository owner/name")
		}
	}
	if !strings.EqualFold(host, "github.com") {
		return "", errors.New("origin host is not GitHub; pass --repository owner/name")
	}
	remotePath = strings.Trim(remotePath, "/")
	parts := strings.Split(remotePath, "/")
	if len(parts) != 2 {
		return "", errors.New("origin URL does not identify a GitHub owner/repository; pass --repository owner/name")
	}
	repository := strings.TrimSuffix(parts[1], ".git")
	result := parts[0] + "/" + repository
	if !repositoryPattern.MatchString(result) {
		return "", errors.New("origin URL does not identify a valid GitHub owner/repository; pass --repository owner/name")
	}
	return result, nil
}

func validGitBranchName(branch string) bool {
	if branch == "" || len(branch) > 1024 || branch != strings.TrimSpace(branch) ||
		branch == "@" || strings.Contains(branch, "..") || strings.Contains(branch, "@{") ||
		strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") ||
		strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") ||
		strings.ContainsAny(branch, " ~^:?*[\\") {
		return false
	}
	for _, char := range branch {
		if char < 0x20 || char == 0x7f {
			return false
		}
	}
	for _, component := range strings.Split(branch, "/") {
		if component == "" || strings.HasPrefix(component, ".") || strings.HasSuffix(component, ".lock") {
			return false
		}
	}
	return true
}

func localDefaultBranch(root string) (string, error) {
	out, err := exec.Command("git", "-C", root, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD").Output()
	if err != nil {
		return "", err
	}
	branch := strings.TrimSpace(string(out))
	branch = strings.TrimPrefix(branch, "origin/")
	if branch == "" || strings.ContainsAny(branch, "\r\n") {
		return "", errors.New("origin/HEAD is not configured")
	}
	return branch, nil
}

func removeCreatedFiles(paths []string) {
	for _, path := range paths {
		_ = os.Remove(path)
	}
}

func checkSafeParent(root, target string) error {
	relative, err := filepath.Rel(root, filepath.Dir(target))
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return errors.New("target is outside the project directory")
	}
	current := root
	if info, statErr := os.Lstat(current); statErr == nil && info.Mode()&os.ModeSymlink != 0 {
		return errors.New("project directory is a symbolic link")
	} else if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return statErr
	}
	if relative == "." {
		return nil
	}
	for _, component := range strings.Split(relative, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, statErr := os.Lstat(current)
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if statErr != nil {
			return statErr
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link", current)
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is not a directory", current)
		}
	}
	return nil
}

func writeExclusive(path string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if _, err = f.Write(data); err != nil {
		f.Close()
		os.Remove(path)
		return err
	}
	if err = f.Close(); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

func newValidateCommand() *cobra.Command {
	var path string
	var jsonMode bool
	cmd := &cobra.Command{Use: "validate", Short: "Validate the project manifest without running project code", Args: cobra.NoArgs}
	cmd.Flags().StringVar(&path, "path", ".", "Project directory or manifest file")
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		file := path
		if st, err := os.Stat(file); err == nil && st.IsDir() {
			file = filepath.Join(file, ".altruforge", "project.yaml")
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return exitError{code: 2, err: fmt.Errorf("read manifest: %w", err)}
		}
		var m manifest.Manifest
		dec := yaml.NewDecoder(bytes.NewReader(data))
		dec.KnownFields(true)
		if err = dec.Decode(&m); err != nil {
			return exitError{code: 2, err: err}
		}
		// Load resolves instruction files. Validation is local and executes no project code.
		root := filepath.Dir(filepath.Dir(file))
		effective, err := manifest.Load(bytes.NewReader(data), root, strings.Repeat("0", 40), manifest.ContributorLimits{})
		if err != nil {
			return exitError{code: 2, err: err}
		}
		msg := "valid"
		if !effective.CanStartContribution() {
			msg = "valid; disabled (cannot start contributions)"
		}
		return output(cmd, jsonMode, map[string]any{"schema_version": "0.1", "valid": true, "enabled": m.Enabled, "result": msg}, msg)
	}
	return cmd
}

func newAuthCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "auth", Short: "Connect and inspect supported account tools", Args: cobra.NoArgs}
	status := &cobra.Command{Use: "status", Short: "Report sign-in status without credential values", Args: cobra.NoArgs}
	var jsonMode bool
	status.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	status.RunE = func(cmd *cobra.Command, _ []string) error {
		type item struct {
			Name          string `json:"name"`
			Authenticated bool   `json:"authenticated"`
			Detail        string `json:"detail"`
		}
		items := []item{{Name: "github", Detail: "not authenticated or status unavailable"}, {Name: "codex", Detail: "not authenticated or status unavailable"}}
		for i, n := range []string{"gh", "codex"} {
			if p, e := exec.LookPath(n); e == nil {
				c := exec.CommandContext(contextForCommand(cmd), p, "auth", "status")
				if n == "gh" {
					c = exec.CommandContext(contextForCommand(cmd), p, "auth", "status", "--hostname", "github.com")
				} else {
					c = exec.CommandContext(contextForCommand(cmd), p, "login", "status")
				}
				c.Stdout = io.Discard
				c.Stderr = io.Discard
				items[i].Authenticated = c.Run() == nil
				if items[i].Authenticated {
					items[i].Detail = "authenticated"
				} else {
					items[i].Detail = "not authenticated or status unavailable"
				}
			}
		}
		if jsonMode {
			return output(cmd, true, map[string]any{"schema_version": "0.1", "accounts": items}, "")
		}
		for _, i := range items {
			if _, err := fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", i.Name, i.Detail); err != nil {
				return err
			}
		}
		return nil
	}
	github := &cobra.Command{Use: "github", Short: "Start GitHub CLI's supported browser sign-in flow", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		p, e := exec.LookPath("gh")
		if e != nil {
			return exitError{code: 4, err: errors.New("GitHub CLI (gh) is required")}
		}
		c := exec.CommandContext(cmd.Context(), p, "auth", "login", "--hostname", "github.com", "--web", "--git-protocol", "https")
		c.Stdin = cmd.InOrStdin()
		c.Stdout = cmd.OutOrStdout()
		c.Stderr = cmd.ErrOrStderr()
		return c.Run()
	}}
	codex := &cobra.Command{Use: "codex", Short: "Start Codex's provider-supported sign-in flow", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		p, e := exec.LookPath("codex")
		if e != nil {
			return exitError{code: 4, err: errors.New("Codex CLI is required")}
		}
		c := exec.CommandContext(cmd.Context(), p, "login")
		c.Stdin = cmd.InOrStdin()
		c.Stdout = cmd.OutOrStdout()
		c.Stderr = cmd.ErrOrStderr()
		return c.Run()
	}}
	logout := &cobra.Command{Use: "logout <backend>", Short: "Explain ownership of shared account sessions", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		switch args[0] {
		case "github":
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "GitHub CLI credentials are user-owned; to disconnect, run `gh auth logout --hostname github.com`.")
			return err
		case "codex":
			_, err := fmt.Fprintln(cmd.OutOrStdout(), "Codex login is user-owned; to disconnect, run `codex logout`.")
			return err
		default:
			return fmt.Errorf("unsupported backend %q", args[0])
		}
	}}
	cmd.AddCommand(github, codex, status, logout)
	return cmd
}

func newProjectsCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "projects", Short: "Manage locally selected projects", Args: cobra.NoArgs}
	add := &cobra.Command{Use: "add <owner/repo>", Short: "Select a project locally", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		if !slugRE.MatchString(args[0]) {
			return exitError{code: 2, err: errors.New("project must be owner/repo")}
		}
		projects, err := loadProjects()
		if err != nil {
			return err
		}
		for _, p := range projects {
			if p == args[0] {
				return output(cmd, false, nil, "Project already selected: "+p)
			}
		}
		projects = append(projects, args[0])
		sort.Strings(projects)
		if err = saveProjects(projects); err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Selected project: "+args[0])
		return err
	}}
	var jsonMode bool
	list := &cobra.Command{Use: "list", Short: "List locally selected projects", Args: cobra.NoArgs}
	list.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	list.RunE = func(cmd *cobra.Command, _ []string) error {
		p, err := loadProjects()
		if err != nil {
			return err
		}
		if jsonMode {
			return output(cmd, true, map[string]any{"schema_version": "0.1", "projects": p}, "")
		}
		for _, v := range p {
			if _, err = fmt.Fprintln(cmd.OutOrStdout(), v); err != nil {
				return err
			}
		}
		return nil
	}
	remove := &cobra.Command{Use: "remove <owner/repo>", Short: "Remove a local project selection", Args: cobra.ExactArgs(1), RunE: func(cmd *cobra.Command, args []string) error {
		p, err := loadProjects()
		if err != nil {
			return err
		}
		out := p[:0]
		found := false
		for _, v := range p {
			if v == args[0] {
				found = true
				continue
			}
			out = append(out, v)
		}
		if !found {
			return errors.New("project is not selected")
		}
		if err = saveProjects(out); err != nil {
			return err
		}
		_, err = fmt.Fprintln(cmd.OutOrStdout(), "Removed local selection: "+args[0])
		return err
	}}
	cmd.AddCommand(add, list, remove)
	return cmd
}

func newRunCommand() *cobra.Command {
	var maxDuration time.Duration
	var maxAttempts int
	var jsonMode bool
	cmd := &cobra.Command{Use: "run <owner/repo>", Short: "Start one bounded contribution run", Args: cobra.ExactArgs(1)}
	cmd.Flags().DurationVar(&maxDuration, "max-duration", 30*time.Minute, "Maximum run duration")
	cmd.Flags().IntVar(&maxAttempts, "max-attempts", 2, "Maximum implementation attempts")
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runContribution(cmd, args[0], maxDuration, maxAttempts, "", jsonMode)
	}
	return cmd
}
func newResumeCommand() *cobra.Command {
	var jsonMode bool
	cmd := &cobra.Command{Use: "resume <run-id>", Short: "Revalidate and resume a recoverable run", Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runContribution(cmd, "", time.Second, 1, args[0], jsonMode)
	}
	return cmd
}

func newLocalResumeCommand() *cobra.Command {
	var authorized, allowModel, jsonMode bool
	cmd := &cobra.Command{
		Use:   "resume-local <run-id> <repository-path>",
		Short: "Revalidate and explicitly resume a paused local candidate run",
		Args:  cobra.ExactArgs(2),
	}
	cmd.Flags().BoolVar(&authorized, "authorize-local", false, "Confirm authorization to continue the selected local run")
	cmd.Flags().BoolVar(&allowModel, "allow-model-use", false, "Explicitly allow the configured Codex account to be used")
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured candidate metadata")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !authorized || !allowModel {
			return exitError{code: 4, err: errors.New("resume-local requires --authorize-local and --allow-model-use")}
		}
		return resumeLocalCandidate(cmd, args[0], args[1], jsonMode)
	}
	return cmd
}
func newStatusCommand() *cobra.Command {
	var jsonMode bool
	cmd := &cobra.Command{Use: "status [run-id]", Short: "Read persisted run state and result", Args: cobra.MaximumNArgs(1)}
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		db, err := openRunStore()
		if err != nil {
			return err
		}
		defer db.Close()
		runs, err := db.List(cmd.Context())
		if err != nil {
			return err
		}
		if len(args) == 1 {
			run, getErr := db.Get(cmd.Context(), args[0])
			if getErr != nil {
				return exitError{code: 2, err: fmt.Errorf("run %q was not found: %w", args[0], getErr)}
			}
			runs = []store.Run{run}
		}
		items := make([]map[string]any, 0, len(runs))
		for _, run := range runs {
			items = append(items, map[string]any{
				"run_id": run.ID, "state": run.State, "attempts": run.Attempts,
				"max_attempts": run.MaxAttempts, "elapsed_seconds": run.Elapsed.Seconds(),
				"limit_seconds": run.RequestedLimit.Seconds(), "created_at": run.CreatedAt,
				"updated_at": run.UpdatedAt, "mode": run.Mode,
			})
			if publication := publishedStatus(run.Checkpoint); publication != nil {
				items[len(items)-1]["pull_request"] = publication
			}
			if candidate := localCandidateStatus(run.Checkpoint); candidate != nil {
				items[len(items)-1]["local_candidate"] = candidate
			}
		}
		if jsonMode {
			return output(cmd, true, map[string]any{"schema_version": "0.1", "runs": items}, "")
		}
		if len(runs) == 0 {
			_, err = fmt.Fprintln(cmd.OutOrStdout(), "No runs.")
			return err
		}
		for _, run := range runs {
			if _, err = fmt.Fprintf(cmd.OutOrStdout(), "Run %s: %s (%d/%d attempts, %.0fs/%.0fs)\n", run.ID, run.State, run.Attempts, run.MaxAttempts, run.Elapsed.Seconds(), run.RequestedLimit.Seconds()); err != nil {
				return err
			}
			if publication := publishedStatus(run.Checkpoint); publication != nil {
				if _, err = fmt.Fprintf(cmd.OutOrStdout(), "Draft PR: %s (upstream checks: %s)\n", publication["url"], publication["upstream_checks"]); err != nil {
					return err
				}
			}
			if candidate := localCandidateStatus(run.Checkpoint); candidate != nil {
				if candidate["invalidated"] == true {
					if _, err = fmt.Fprintf(cmd.OutOrStdout(), "Local candidate: %s (invalidated; publication authorized: no)\nDiff: %s\n", candidate["candidate_id"], candidate["diff_path"]); err != nil {
						return err
					}
					continue
				}
				if _, err = fmt.Fprintf(cmd.OutOrStdout(), "Local candidate: %s (review: %s, publication authorized: no)\nDiff: %s\n", candidate["candidate_id"], candidate["review_status"], candidate["diff_path"]); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return cmd
}
func localCandidateStatus(checkpoint json.RawMessage) map[string]any {
	var data struct {
		Candidate map[string]any `json:"local_candidate"`
	}
	if json.Unmarshal(checkpoint, &data) != nil || data.Candidate == nil {
		return nil
	}
	return data.Candidate
}
func publishedStatus(checkpoint json.RawMessage) map[string]string {
	var data struct {
		Publication struct {
			PullRequest struct {
				URL    string `json:"url"`
				Checks string `json:"upstream_checks"`
			} `json:"pull_request"`
		} `json:"publication"`
	}
	if json.Unmarshal(checkpoint, &data) != nil || data.Publication.PullRequest.URL == "" {
		return nil
	}
	checks := data.Publication.PullRequest.Checks
	if checks == "" {
		checks = "unknown"
	}
	return map[string]string{"url": data.Publication.PullRequest.URL, "upstream_checks": checks}
}
func newStopCommand() *cobra.Command {
	var jsonMode bool
	cmd := &cobra.Command{Use: "stop <run-id>", Short: "Cancel a run and wait for worker termination", Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return stopRun(cmd, args[0], jsonMode)
	}
	return cmd
}
func unsupportedCommand(use, short, reason string) *cobra.Command {
	var jsonMode bool
	c := &cobra.Command{Use: use, Short: short, Args: cobra.ArbitraryArgs}
	c.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		_ = jsonMode
		return exitError{code: 4, err: errors.New(reason), details: map[string]any{"implemented": false, "reason": reason}}
	}
	return c
}

var slugRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func projectsPath() (string, error) {
	dir, err := userConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "altruforge", "projects.json"), nil
}
func loadProjects() ([]string, error) {
	p, err := projectsPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var list []string
	if err = json.Unmarshal(b, &list); err != nil {
		return nil, fmt.Errorf("read local project selections: %w", err)
	}
	return list, nil
}
func saveProjects(list []string) error {
	p, err := projectsPath()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(p, append(b, '\n'))
}

func openRunStore() (*store.Store, error) {
	dir, err := userConfigDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "altruforge", "runs.sqlite")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	return store.Open(path)
}

func userConfigDir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		if !filepath.IsAbs(dir) {
			return "", errors.New("XDG_CONFIG_HOME must be an absolute path")
		}
		return dir, nil
	}
	return os.UserConfigDir()
}

func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".projects-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(name, path)
}

type exitError struct {
	code    int
	err     error
	details any
}

func (e exitError) Error() string { return e.err.Error() }
func (e exitError) Unwrap() error { return e.err }
func ExitCode(err error) int {
	var coded exitError
	if errors.As(err, &coded) {
		return coded.code
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	return 5
}
