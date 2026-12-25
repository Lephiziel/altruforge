package workspace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// LocalRequest describes an explicitly authorized local execution workspace.
// The source checkout is never used as the worker directory.
type LocalRequest struct {
	Repository  string
	TaskID      string
	Destination string
	Authorized  bool
}

// LocalResult identifies the clean, disposable snapshot used for local work.
type LocalResult struct {
	Path       string
	Repository string
	BaseCommit string
	TaskID     string
}

// InspectLocal resolves the immutable base and canonical origin without
// modifying a checkout. It is used to reject changed repository identity on
// explicit local-run recovery.
func InspectLocal(ctx context.Context, repository string) (LocalResult, error) {
	root, err := filepath.Abs(repository)
	if err != nil {
		return LocalResult{}, err
	}
	root, err = gitOutput(ctx, root, "rev-parse", "--show-toplevel")
	if err != nil {
		return LocalResult{}, errors.New("selected path is not a Git repository")
	}
	root = strings.TrimSpace(root)
	remotes, err := gitOutput(ctx, root, "remote")
	if err != nil {
		return LocalResult{}, err
	}
	origin, err := gitOutput(ctx, root, "remote", "get-url", "origin")
	if err != nil || strings.TrimSpace(remotes) != "origin" {
		return LocalResult{}, errors.New("local repository identity is missing or ambiguous")
	}
	identity, err := canonicalRepository(strings.TrimSpace(origin))
	if err != nil {
		return LocalResult{}, errors.New("local repository origin is not a supported canonical identity")
	}
	pushURL, err := gitOutput(ctx, root, "remote", "get-url", "--push", "origin")
	if err != nil {
		return LocalResult{}, errors.New("local repository push identity is unavailable")
	}
	pushIdentity, err := canonicalRepository(strings.TrimSpace(pushURL))
	if err != nil || pushIdentity != identity {
		return LocalResult{}, errors.New("local repository fetch and push identities are ambiguous")
	}
	base, err := gitOutput(ctx, root, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return LocalResult{}, errors.New("local repository has no resolvable base commit")
	}
	return LocalResult{Repository: identity, BaseCommit: strings.TrimSpace(base)}, nil
}

// PrepareLocal snapshots a local repository at HEAD into an isolated clone.
// It refuses ambiguous remotes and removes the clone's origin before returning,
// so the worker has no configured push target. Dirty source files are ignored
// and remain untouched in the original checkout.
func PrepareLocal(ctx context.Context, req LocalRequest) (LocalResult, error) {
	if !req.Authorized {
		return LocalResult{}, errors.New("explicit local-run authorization is required")
	}
	if strings.TrimSpace(req.TaskID) == "" || strings.ContainsAny(req.TaskID, "\x00\r\n") {
		return LocalResult{}, errors.New("one explicit task ID is required")
	}
	if req.Destination == "" {
		return LocalResult{}, errors.New("local workspace destination is required")
	}
	source, err := filepath.Abs(req.Repository)
	if err != nil {
		return LocalResult{}, fmt.Errorf("resolve local repository: %w", err)
	}
	root, err := gitOutput(ctx, source, "rev-parse", "--show-toplevel")
	if err != nil {
		return LocalResult{}, errors.New("selected path is not a Git repository")
	}
	root = strings.TrimSpace(root)
	identityResult, err := InspectLocal(ctx, root)
	if err != nil {
		return LocalResult{}, err
	}
	identity, base := identityResult.Repository, identityResult.BaseCommit
	if len(base) != 40 && len(base) != 64 {
		return LocalResult{}, errors.New("Git returned an invalid base revision")
	}
	destination, err := filepath.Abs(req.Destination)
	if err != nil {
		return LocalResult{}, err
	}
	if _, err = os.Lstat(destination); err == nil {
		return LocalResult{}, errors.New("local workspace destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return LocalResult{}, fmt.Errorf("inspect local workspace destination: %w", err)
	}
	realSource, err := filepath.EvalSymlinks(root)
	if err != nil {
		return LocalResult{}, fmt.Errorf("resolve source repository path: %w", err)
	}
	realDestination, err := resolveProspectivePath(filepath.Dir(destination), filepath.Base(destination))
	if err != nil {
		return LocalResult{}, fmt.Errorf("resolve local workspace destination: %w", err)
	}
	if withinPath(realSource, realDestination) {
		return LocalResult{}, errors.New("disposable workspace must be outside the source checkout")
	}
	if err = os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return LocalResult{}, fmt.Errorf("create local workspace parent: %w", err)
	}
	if err = runGit(ctx, "", "clone", "--config", "core.autocrlf=false", "--config", "core.eol=lf", "--no-hardlinks", "--no-checkout", "--", root, destination); err != nil {
		_ = os.RemoveAll(destination)
		return LocalResult{}, fmt.Errorf("clone local repository snapshot: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(destination)
		}
	}()
	if err = runGit(ctx, destination, "checkout", "--detach", base); err != nil {
		return LocalResult{}, fmt.Errorf("pin local workspace base: %w", err)
	}
	if err = runGit(ctx, destination, "remote", "remove", "origin"); err != nil {
		return LocalResult{}, fmt.Errorf("remove local workspace remote: %w", err)
	}
	cleanup = false
	return LocalResult{Path: destination, Repository: identity, BaseCommit: base, TaskID: req.TaskID}, nil
}

// resolveProspectivePath resolves existing symlink components while preserving
// the not-yet-created suffix, so containment can be checked before mkdir.
func resolveProspectivePath(parent, leaf string) (string, error) {
	abs, err := filepath.Abs(parent)
	if err != nil {
		return "", err
	}
	current := abs
	var missing []string
	for {
		_, statErr := os.Lstat(current)
		if statErr == nil {
			break
		}
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", statErr
		}
		missing = append(missing, filepath.Base(current))
		next := filepath.Dir(current)
		if next == current {
			return "", errors.New("no existing ancestor for workspace destination")
		}
		current = next
	}
	resolved, err := filepath.EvalSymlinks(current)
	if err != nil {
		return "", err
	}
	for i := len(missing) - 1; i >= 0; i-- {
		resolved = filepath.Join(resolved, missing[i])
	}
	return filepath.Join(resolved, leaf), nil
}

func withinPath(root, candidate string) bool {
	rel, err := filepath.Rel(root, candidate)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

func canonicalRepository(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	if u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("unsupported origin")
	}
	name := strings.Trim(strings.TrimSuffix(u.Path, ".git"), "/")
	parts := strings.Split(name, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(name, " \t\r\n") {
		return "", errors.New("invalid repository")
	}
	return strings.ToLower(parts[0]) + "/" + strings.ToLower(parts[1]), nil
}

func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.Output()
	return string(out), err
}

func runGit(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Stdout, cmd.Stderr = nil, nil
	return cmd.Run()
}
