package publish

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const gitCommandWaitDelay = 2 * time.Second

// GitPusher transfers one immutable commit without using Git configuration
// stored in the writable worker repository.
type GitPusher interface {
	Push(context.Context, string, string, string, string) error
}

// GitCommandRunner is injectable so configuration isolation can be tested
// without authenticating to or writing to GitHub.
type GitCommandRunner interface {
	Run(context.Context, []string, ...string) ([]byte, error)
}

type execGitCommandRunner struct{}

func (execGitCommandRunner) Run(ctx context.Context, env []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	configureGitProcessTree(cmd)
	cmd.WaitDelay = gitCommandWaitDelay
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return terminateGitProcessTree(cmd.Process)
	}
	cmd.Env = env
	output, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("git command failed (exit %d)", exit.ExitCode())
		}
		return nil, errors.New("git command could not be started")
	}
	return output, nil
}

type ExecGitPusher struct {
	Runner GitCommandRunner
}

func (p ExecGitPusher) runner() GitCommandRunner {
	if p.Runner != nil {
		return p.Runner
	}
	return execGitCommandRunner{}
}

func (p ExecGitPusher) Push(ctx context.Context, workspace, forkURL, resultSHA, branch string) error {
	if branch == "" || strings.HasPrefix(branch, "-") ||
		strings.ContainsAny(branch, " ~^:?*[\\\x00\r\n") || strings.Contains(branch, "..") ||
		strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") || strings.HasSuffix(branch, ".lock") {
		return errors.New("publication branch is outside the permitted branch namespace")
	}
	root, err := os.MkdirTemp("", "altruforge-publish-")
	if err != nil {
		return errors.New("cannot establish isolated Git publication directory")
	}
	defer os.RemoveAll(root)
	emptyConfig := filepath.Join(root, "empty.gitconfig")
	if err = os.WriteFile(emptyConfig, nil, 0600); err != nil {
		return errors.New("cannot establish isolated Git configuration")
	}
	repository := filepath.Join(root, "result.git")
	env := isolatedGitEnvironment(emptyConfig)
	runner := p.runner()

	// A local, no-hardlink clone copies the already-verified Git objects into a
	// publisher-owned repository. No checkout, filters, hooks, remote names, or
	// transport helpers from the worker workspace are used.
	if _, err = runner.Run(ctx, env,
		"-c", "init.templateDir=", "clone", "--no-hardlinks", "--no-checkout", "--no-tags",
		"--", workspace, repository); err != nil {
		return errors.New("cannot isolate immutable result from worker Git configuration")
	}
	resolved, err := runner.Run(ctx, env, "-C", repository, "rev-parse", "--verify", resultSHA+"^{commit}")
	if err != nil || strings.TrimSpace(string(resolved)) != resultSHA {
		return errors.New("immutable result commit is unavailable in isolated Git repository")
	}

	// The destination is an explicit validated HTTPS URL, not a named remote.
	// Global/system configuration is disabled and the only credential helper
	// is GitHub CLI's supported helper. Hooks and prompts are disabled.
	_, err = runner.Run(ctx, env,
		"-c", "core.hooksPath="+filepath.Join(root, "empty-hooks"),
		"-c", "credential.helper=", "-c", "credential.helper=!gh auth git-credential",
		"-C", repository, "push", "--porcelain", "--no-verify",
		"--force-with-lease=refs/heads/"+branch+":", "--",
		forkURL, resultSHA+":refs/heads/"+branch)
	if err != nil {
		return fmt.Errorf("push immutable result to explicit publication target (retry reconciles before writing): %w", err)
	}
	return nil
}

func isolatedGitEnvironment(globalConfig string) []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(key), "GIT_") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+globalConfig,
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_TERMINAL_PROMPT=0",
	)
	return env
}
