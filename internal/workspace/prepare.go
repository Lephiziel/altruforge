// Package workspace prepares pinned public GitHub contribution workspaces for
// the contributor-owned fork and explicit owner publication routes.
package workspace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	gh "github.com/Lephiziel/altruforge/internal/forge/github"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"gopkg.in/yaml.v3"
)

// GitRunner is injectable so workspace operations can be tested without a network.
type GitRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

type Preparer struct {
	Git    GitRunner
	GitHub gh.Client
}

type OptIn struct {
	Enabled bool `yaml:"enabled"`
	Project struct {
		Repository string `yaml:"repository"`
	} `yaml:"project"`
	Publication struct {
		Target       string `yaml:"target"`
		BranchPrefix string `yaml:"branch_prefix"`
	} `yaml:"publication"`
}

type Result struct {
	Path, BaseCommit, Branch, Fork string
	Target                         string
	OwnerAccountID                 int64
	ExistingFork                   bool
}

// TrustedProject is loaded from an immutable trusted default-branch commit.
// Inspect has no GitHub write side effects and is suitable for preflight before
// task selection.
type TrustedProject struct {
	Repository gh.Repository
	Account    string
	Effective  *manifest.Effective
}

func (p Preparer) Inspect(ctx context.Context, slug string, limits manifest.ContributorLimits) (TrustedProject, error) {
	if p.Git == nil {
		p.Git = gh.ExecRunner{}
	}
	account, err := p.GitHub.Account(ctx)
	if err != nil {
		return TrustedProject{}, err
	}
	repo, err := p.GitHub.PublicRepository(ctx, slug)
	if err != nil {
		return TrustedProject{}, err
	}
	if !strings.EqualFold(repo.FullName, slug) {
		return TrustedProject{}, errors.New("GitHub repository identity mismatch")
	}
	cloneURL, err := url.Parse(repo.CloneURL)
	if err != nil || cloneURL.Scheme != "https" || !strings.EqualFold(cloneURL.Host, "github.com") || !validBranch(repo.DefaultBranch) {
		return TrustedProject{}, errors.New("GitHub returned an unsupported repository identity")
	}
	root, err := os.MkdirTemp("", "altruforge-preflight-")
	if err != nil {
		return TrustedProject{}, fmt.Errorf("create trusted preflight directory: %w", err)
	}
	defer os.RemoveAll(root)
	checkout := filepath.Join(root, "source")
	// The coordinator and contributor must hash the same pinned instruction
	// bytes even when the host's Git defaults convert text files to CRLF.
	// Persist these settings only in the owned clone, including later checkouts.
	if _, err = p.Git.Run(ctx, "git", "clone", "--config", "core.autocrlf=false", "--config", "core.eol=lf", "--branch", repo.DefaultBranch, "--single-branch", "--", repo.CloneURL, checkout); err != nil {
		return TrustedProject{}, fmt.Errorf("clone public repository for preflight: %w", err)
	}
	base, err := p.Git.Run(ctx, "git", "-C", checkout, "rev-parse", "refs/remotes/origin/"+repo.DefaultBranch+"^{commit}")
	if err != nil {
		return TrustedProject{}, errors.New("cannot resolve trusted default-branch commit")
	}
	commit := strings.TrimSpace(string(base))
	if len(commit) != 40 {
		return TrustedProject{}, errors.New("Git returned an invalid base commit")
	}
	if _, err = p.Git.Run(ctx, "git", "-C", checkout, "checkout", "--detach", commit); err != nil {
		return TrustedProject{}, errors.New("cannot pin preflight checkout to trusted base")
	}
	manifestPath := ".altruforge/project.yaml"
	entry, err := p.Git.Run(ctx, "git", "-C", checkout, "ls-tree", "-z", commit, "--", manifestPath)
	if err != nil || !regularBlob(entry, manifestPath) {
		return TrustedProject{}, errors.New("public target has no regular project opt-in manifest at the trusted base")
	}
	data, err := p.Git.Run(ctx, "git", "-C", checkout, "cat-file", "blob", commit+":"+manifestPath)
	if err != nil {
		return TrustedProject{}, errors.New("cannot read project opt-in from trusted base")
	}
	var opt OptIn
	var document yaml.Node
	if err = yaml.Unmarshal(data, &document); err != nil || hasDuplicateKeys(&document) || document.Decode(&opt) != nil {
		return TrustedProject{}, errors.New("public target opt-in manifest is invalid")
	}
	if !opt.Enabled || !strings.EqualFold(opt.Project.Repository, repo.FullName) {
		return TrustedProject{}, errors.New("project has not opted in for this repository")
	}
	effective, err := manifest.Load(strings.NewReader(string(data)), checkout, commit, limits)
	if err != nil {
		return TrustedProject{}, fmt.Errorf("load trusted project policy: %w", err)
	}
	if !strings.EqualFold(effective.Manifest.Project.Repository, repo.FullName) {
		return TrustedProject{}, errors.New("trusted policy repository identity mismatch")
	}
	if effective.Manifest.Publication.Target == "owner" {
		ownerRepo, ownerLogin, ownerID, ownerErr := p.GitHub.OwnerTarget(
			ctx, repo.FullName, effective.Manifest.Publication.BranchPrefix)
		if ownerErr != nil {
			return TrustedProject{}, ownerErr
		}
		if !strings.EqualFold(ownerLogin, account) || ownerID < 1 {
			return TrustedProject{}, errors.New("active GitHub account changed during owner authorization")
		}
		repo = ownerRepo
	}
	return TrustedProject{Repository: repo, Account: account, Effective: effective}, nil
}

// Prepare reads only a public repository, validates its base-revision opt-in,
// pins that base, and configures a contributor-owned fork as the push remote.
func (p Preparer) Prepare(ctx context.Context, slug, path, branch string) (Result, error) {
	return p.PrepareTarget(ctx, slug, path, branch, "", "", "")
}

// PrepareTarget binds workspace setup to the already inspected immutable
// project policy. A moving default branch must not switch publication routes
// or trigger a fork side effect before the caller notices a stale base.
func (p Preparer) PrepareTarget(ctx context.Context, slug, path, branch, expectedTarget, expectedPrefix, expectedBase string) (Result, error) {
	if !validBranch(branch) {
		return Result{}, errors.New("branch name is invalid")
	}
	if p.Git == nil {
		p.Git = gh.ExecRunner{}
	}
	account, err := p.GitHub.Account(ctx)
	if err != nil {
		return Result{}, err
	}
	repo, err := p.GitHub.PublicRepository(ctx, slug)
	if err != nil {
		return Result{}, err
	}
	if !strings.EqualFold(repo.FullName, slug) {
		return Result{}, errors.New("GitHub repository identity mismatch")
	}
	cloneURL, err := url.Parse(repo.CloneURL)
	if err != nil || cloneURL.Scheme != "https" || !strings.EqualFold(cloneURL.Host, "github.com") {
		return Result{}, errors.New("GitHub returned an unsupported clone URL")
	}
	if path == "" {
		return Result{}, errors.New("workspace path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return Result{}, fmt.Errorf("resolve workspace path: %w", err)
	}
	if _, err := os.Lstat(abs); err == nil {
		return Result{}, errors.New("workspace path already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("inspect workspace path: %w", err)
	}
	// Create parent directories, but reserve the actual destination exclusively.
	if err := os.MkdirAll(filepath.Dir(abs), 0o700); err != nil {
		return Result{}, fmt.Errorf("create workspace parent: %w", err)
	}
	if err := os.Mkdir(abs, 0o700); err != nil {
		return Result{}, fmt.Errorf("reserve workspace: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(abs)
		}
	}()
	if _, err := p.Git.Run(ctx, "git", "clone", "--config", "core.autocrlf=false", "--config", "core.eol=lf", "--branch", repo.DefaultBranch, "--single-branch", "--", repo.CloneURL, abs); err != nil {
		return Result{}, fmt.Errorf("clone public repository: %w", err)
	}
	base, err := p.Git.Run(ctx, "git", "-C", abs, "rev-parse", "refs/remotes/origin/"+repo.DefaultBranch+"^{commit}")
	if err != nil {
		return Result{}, errors.New("cannot resolve trusted default-branch commit")
	}
	commit := strings.TrimSpace(string(base))
	if len(commit) != 40 {
		return Result{}, errors.New("Git returned an invalid base commit")
	}
	if expectedBase != "" && commit != expectedBase {
		return Result{}, errors.New("trusted repository base changed before publication target setup")
	}
	manifestPath := ".altruforge/project.yaml"
	entry, err := p.Git.Run(ctx, "git", "-C", abs, "ls-tree", "-z", commit, "--", manifestPath)
	if err != nil || !regularBlob(entry, manifestPath) {
		return Result{}, errors.New("public target has no regular project opt-in manifest at the trusted base")
	}
	data, err := p.Git.Run(ctx, "git", "-C", abs, "cat-file", "blob", commit+":"+manifestPath)
	if err != nil {
		return Result{}, errors.New("cannot read project opt-in from trusted base")
	}
	var opt OptIn
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil || hasDuplicateKeys(&document) {
		return Result{}, errors.New("public target opt-in manifest is invalid")
	}
	if err := document.Decode(&opt); err != nil {
		return Result{}, errors.New("public target opt-in manifest is invalid")
	}
	if !opt.Enabled || !strings.EqualFold(opt.Project.Repository, repo.FullName) {
		return Result{}, errors.New("project has not opted in for this repository")
	}
	target := opt.Publication.Target
	if target == "" {
		target = "fork"
	}
	prefix := opt.Publication.BranchPrefix
	if expectedBase != "" {
		expectedRoute := expectedTarget
		if expectedRoute == "" {
			expectedRoute = "fork"
		}
		if target != expectedRoute || prefix != expectedPrefix {
			return Result{}, errors.New("publication route or branch prefix changed from trusted project policy")
		}
		target = expectedRoute
	}
	var ownerID int64
	var fork gh.Repository
	if target == "owner" {
		var ownerLogin string
		fork, ownerLogin, ownerID, err = p.GitHub.OwnerTarget(ctx, repo.FullName, opt.Publication.BranchPrefix)
		if err != nil {
			return Result{}, err
		}
		if !strings.EqualFold(ownerLogin, account) {
			return Result{}, errors.New("active GitHub account changed during owner authorization")
		}
		target = "owner"
	} else {
		fork, err = p.GitHub.Fork(ctx, repo, account)
	}
	forkErr := err
	existingFork := isExistingFork(forkErr)
	if forkErr != nil && !existingFork {
		return Result{}, forkErr
	}
	if target == "fork" && (!fork.Fork || !strings.EqualFold(fork.Owner.Login, account) || !strings.EqualFold(fork.Parent.FullName, repo.FullName)) {
		return Result{}, errors.New("GitHub fork is not owned by the active contributor")
	}
	if target == "owner" && (!strings.EqualFold(fork.FullName, repo.FullName) ||
		fork.Owner.ID != ownerID || ownerID < 1 || !fork.Permissions.Push) {
		return Result{}, errors.New("GitHub owner target identity or effective push permission changed")
	}
	forkURL, err := url.Parse(fork.CloneURL)
	clonePath := strings.TrimSuffix(strings.TrimPrefix(forkURLPath(forkURL), "/"), ".git")
	if err != nil || forkURL.Scheme != "https" || !strings.EqualFold(forkURL.Host, "github.com") || fork.FullName == "" || !strings.EqualFold(clonePath, fork.FullName) {
		return Result{}, errors.New("GitHub returned an unsupported fork identity")
	}
	remote := "contributor"
	if target == "owner" {
		remote = "owner-publication"
	}
	if _, err := p.Git.Run(ctx, "git", "-C", abs, "remote", "add", remote, fork.CloneURL); err != nil {
		return Result{}, errors.New("cannot configure authorized publication remote")
	}
	if _, err := p.Git.Run(ctx, "git", "-C", abs, "checkout", "--detach", commit); err != nil {
		return Result{}, errors.New("cannot pin workspace to trusted base")
	}
	if _, err := p.Git.Run(ctx, "git", "-C", abs, "switch", "-c", branch, commit); err != nil {
		return Result{}, errors.New("cannot create contribution branch")
	}
	cleanup = false
	return Result{Path: abs, BaseCommit: commit, Branch: branch, Fork: fork.FullName, Target: target, OwnerAccountID: ownerID, ExistingFork: existingFork}, nil
}

func regularBlob(entry []byte, path string) bool {
	parts := strings.SplitN(strings.TrimSuffix(string(entry), "\x00"), "\t", 2)
	if len(parts) != 2 || parts[1] != path {
		return false
	}
	meta := strings.Fields(parts[0])
	return len(meta) == 3 && (meta[0] == "100644" || meta[0] == "100755") && meta[1] == "blob"
}

func forkURLPath(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.Path
}

func validBranch(s string) bool {
	return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, "\x00\r\n")
}
func isExistingFork(err error) bool {
	var e *gh.Error
	return errors.As(err, &e) && e.Class == gh.ExistingFork
}

func hasDuplicateKeys(node *yaml.Node) bool {
	if node == nil {
		return false
	}
	if node.Kind == yaml.MappingNode {
		seen := map[string]bool{}
		for i := 0; i+1 < len(node.Content); i += 2 {
			key := node.Content[i]
			if key.Kind != yaml.ScalarNode || seen[key.Value] {
				return true
			}
			seen[key.Value] = true
		}
	}
	for _, child := range node.Content {
		if hasDuplicateKeys(child) {
			return true
		}
	}
	return node.Kind == yaml.AliasNode
}
