package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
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
		type check struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
			Detail    string `json:"detail"`
		}
		checks := []check{}
		for _, name := range []string{"git", "gh", "codex", "docker"} {
			path, err := exec.LookPath(name)
			checks = append(checks, check{Name: name, Available: err == nil, Detail: map[bool]string{true: path, false: "not found on PATH"}[err == nil]})
		}
		// Capabilities are reported as unavailable until the production CLI
		// composition and host-specific isolation probes are wired.
		checks = append(checks, check{Name: "codex_workspace_only", Detail: "not verified by the CLI"})
		checks = append(checks, check{Name: "docker_linux_executor", Detail: "not verified by the CLI"})
		ready := true
		for _, c := range checks[:4] {
			ready = ready && c.Available
		}
		// Tool presence alone cannot certify authentication, the active Codex
		// permission profile, or the Linux-container executor boundary.
		ready = false
		if jsonMode {
			if err := output(cmd, true, map[string]any{"schema_version": "0.1", "host_os": runtime.GOOS, "ready": ready, "checks": checks}, ""); err != nil {
				return err
			}
			return exitError{code: 4, err: errors.New("required capabilities are not verified")}
		}
		for _, c := range checks {
			state := "missing"
			if c.Available {
				state = "available"
			}
			if c.Detail != "" {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: %s (%s)\n", c.Name, state, c.Detail)
			} else {
				fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", c.Name, state)
			}
		}
		if !ready {
			return exitError{code: 4, err: errors.New("one or more required tools are missing")}
		}
		return nil
	}
	return cmd
}

func newInitCommand() *cobra.Command {
	var path string
	cmd := &cobra.Command{Use: "init", Short: "Create a disabled project manifest and local instructions", Args: cobra.NoArgs}
	cmd.Flags().StringVar(&path, "path", ".", "Project directory")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		root, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		dir := filepath.Join(root, ".altruforge")
		if err = os.MkdirAll(dir, 0700); err != nil {
			return fmt.Errorf("create project configuration directory: %w", err)
		}
		manifestPath := filepath.Join(dir, "project.yaml")
		if _, err = os.Lstat(manifestPath); err == nil {
			return fmt.Errorf("refusing to overwrite %s", manifestPath)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		content := []byte(disabledManifest)
		if err = writeExclusive(manifestPath, content, 0600); err != nil {
			return err
		}
		instructions := filepath.Join(dir, "instructions.md")
		if _, err = os.Lstat(instructions); errors.Is(err, os.ErrNotExist) {
			if err = writeExclusive(instructions, []byte("# Project instructions\n\nAdd project-specific guidance for AI-assisted contributions.\n"), 0600); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Created disabled manifest: %s\nReview and edit it before enabling contributions.\n", manifestPath)
		return err
	}
	return cmd
}

const disabledManifest = `schema_version: '0.1'
enabled: false
project:
  repository: example/project
  default_branch: main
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
    allow_hosts: [proxy.golang.org, sum.golang.org]
  cpus: 2
  memory_mb: 4096
checks:
  - id: tests
    argv: [go, test, ./...]
    timeout_seconds: 600
    required: true
limits:
  max_duration_seconds: 1800
  max_attempts: 2
publication:
  draft: true
  auto_merge: false
  branch_prefix: altruforge/
`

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
		items := []item{{Name: "github", Detail: "gh authentication status is not queried by this command"}, {Name: "codex", Detail: "Codex login status is not queried by this command"}}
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
			fmt.Fprintf(cmd.OutOrStdout(), "%s: %s\n", i.Name, i.Detail)
		}
		return nil
	}
	github := &cobra.Command{Use: "github", Short: "Start GitHub CLI's supported browser sign-in flow", Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, _ []string) error {
		p, e := exec.LookPath("gh")
		if e != nil {
			return exitError{4, errors.New("GitHub CLI (gh) is required")}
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
			return exitError{4, errors.New("Codex CLI is required")}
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
			return errors.New("GitHub CLI credentials are user-owned; run `gh auth logout --hostname github.com` yourself")
		case "codex":
			return errors.New("Codex login is user-owned; run `codex logout` yourself")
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
			return exitError{2, errors.New("project must be owner/repo")}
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
			fmt.Fprintln(cmd.OutOrStdout(), v)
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
	cmd := unsupportedCommand("run <owner/repo>", "Start one bounded contribution run", "Run orchestration is not yet wired to production adapters")
	cmd.Args = cobra.ExactArgs(1)
	cmd.Flags().Duration("max-duration", 30*time.Minute, "Maximum run duration")
	cmd.Flags().Int("max-attempts", 2, "Maximum implementation attempts")
	return cmd
}
func newResumeCommand() *cobra.Command {
	cmd := unsupportedCommand("resume <run-id>", "Revalidate and resume a recoverable run", "Resume orchestration is not yet wired to production adapters")
	cmd.Args = cobra.ExactArgs(1)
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
				return getErr
			}
			runs = []store.Run{run}
		}
		items := make([]map[string]any, 0, len(runs))
		for _, run := range runs {
			items = append(items, map[string]any{
				"run_id": run.ID, "state": run.State, "attempts": run.Attempts,
				"max_attempts": run.MaxAttempts, "elapsed_seconds": run.Elapsed.Seconds(),
				"limit_seconds": run.RequestedLimit.Seconds(), "created_at": run.CreatedAt,
				"updated_at": run.UpdatedAt,
			})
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
		}
		return nil
	}
	return cmd
}
func newStopCommand() *cobra.Command {
	cmd := unsupportedCommand("stop <run-id>", "Stop a run after terminating its full job", "Safe process-tree cancellation is not yet wired to the CLI")
	cmd.Args = cobra.ExactArgs(1)
	return cmd
}
func unsupportedCommand(use, short, reason string) *cobra.Command {
	var jsonMode bool
	c := &cobra.Command{Use: use, Short: short, Args: cobra.ArbitraryArgs}
	c.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	c.RunE = func(cmd *cobra.Command, _ []string) error {
		if jsonMode {
			_ = output(cmd, true, map[string]any{"schema_version": "0.1", "implemented": false, "reason": reason}, "")
		}
		return exitError{code: 4, err: errors.New(reason)}
	}
	return c
}

var slugRE = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func projectsPath() (string, error) {
	dir, err := os.UserConfigDir()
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
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "altruforge", "runs.sqlite")
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	return store.Open(path)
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
	code int
	err  error
}

func (e exitError) Error() string { return e.err.Error() }
func (e exitError) Unwrap() error { return e.err }
func ExitCode(err error) int {
	var coded exitError
	if errors.As(err, &coded) {
		return coded.code
	}
	return 1
}
