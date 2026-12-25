// Package github implements the supported GitHub CLI integration.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// Runner is the narrow process boundary used by the adapter and its tests.
type Runner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

// ExecRunner invokes programs using argument arrays (never a shell).
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return (ExecRunner{}).RunInput(ctx, name, nil, args...)
}

func (ExecRunner) RunInput(ctx context.Context, name string, input []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return out, &Error{Class: classifyText(stderr.String()), Err: fmt.Errorf("%s failed (exit %d)", name, exit.ExitCode())}
		}
		return out, fmt.Errorf("cannot run %s: %w", name, err)
	}
	return out, nil
}

// Failure classifies stable, actionable GitHub integration failures.
type Failure string

const (
	AuthenticationRevoked Failure = "authentication_revoked"
	MissingAccess         Failure = "missing_access"
	NetworkFailure        Failure = "network_failure"
	ExistingFork          Failure = "existing_fork"
	DependencyUnavailable Failure = "dependency_unavailable"
)

// Error is a redacted adapter failure; it never includes command output.
type Error struct {
	Class Failure
	Err   error
}

func (e *Error) Error() string { return string(e.Class) }
func (e *Error) Unwrap() error { return e.Err }

// Client relies on the user's existing gh authentication. It never owns or
// deletes that global session.
type Client struct{ Runner Runner }

func (c Client) runner() Runner {
	if c.Runner != nil {
		return c.Runner
	}
	return ExecRunner{}
}

// Account verifies gh authentication and returns the active login only.
func (c Client) Account(ctx context.Context) (string, error) {
	r := c.runner()
	if _, err := r.Run(ctx, "gh", "auth", "status", "--hostname", "github.com"); err != nil {
		return "", classify(err, true)
	}
	out, err := r.Run(ctx, "gh", "api", "user", "--jq", ".login")
	if err != nil {
		return "", classify(err, false)
	}
	login := strings.TrimSpace(string(out))
	if login == "" || strings.ContainsAny(login, "\r\n") {
		return "", errors.New("GitHub returned an invalid account login")
	}
	return login, nil
}

// AuthenticatedUser verifies the active gh account and returns only its public
// login and numeric user ID. No credential material is read from the CLI.
func (c Client) AuthenticatedUser(ctx context.Context) (string, int64, error) {
	r := c.runner()
	if _, err := r.Run(ctx, "gh", "auth", "status", "--hostname", "github.com"); err != nil {
		return "", 0, classify(err, true)
	}
	out, err := r.Run(ctx, "gh", "api", "user", "--jq", "{login: .login, id: .id}")
	if err != nil {
		return "", 0, classify(err, false)
	}
	var user struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
	}
	if json.Unmarshal(out, &user) != nil || user.Login == "" || strings.ContainsAny(user.Login, "\r\n") || user.ID < 1 {
		return "", 0, errors.New("GitHub returned an invalid authenticated account identity")
	}
	return user.Login, user.ID, nil
}

// Repository describes only the public repository fields needed by workspace setup.
type Repository struct {
	FullName      string `json:"full_name"`
	CloneURL      string `json:"clone_url"`
	DefaultBranch string `json:"default_branch"`
	Visibility    string `json:"visibility"`
	Fork          bool   `json:"fork"`
	Owner         struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
	} `json:"owner"`
	Permissions struct {
		Push  bool `json:"push"`
		Admin bool `json:"admin"`
	} `json:"permissions"`
	Parent struct {
		FullName string `json:"full_name"`
	} `json:"parent"`
}

// OwnerTarget resolves the authenticated numeric identity and effective
// repository permissions without performing a remote write. Owner publication
// is limited to the public repository's numeric owner with explicit push access.
func (c Client) OwnerTarget(ctx context.Context, slug, branchPrefix string) (Repository, string, int64, error) {
	login, id, err := c.AuthenticatedUser(ctx)
	if err != nil {
		return Repository{}, "", 0, err
	}
	repo, err := c.PublicRepository(ctx, slug)
	if err != nil {
		return Repository{}, "", 0, err
	}
	if !strings.EqualFold(repo.FullName, slug) || repo.Owner.ID < 1 ||
		repo.Owner.ID != id || !strings.EqualFold(repo.Owner.Login, login) {
		return Repository{}, "", 0, errors.New("owner publication requires an unambiguous numeric repository-owner match")
	}
	if !repo.Permissions.Push {
		return Repository{}, "", 0, &Error{Class: MissingAccess}
	}
	if !validBranchPrefix(branchPrefix) || strings.HasPrefix(repo.DefaultBranch, branchPrefix) {
		return Repository{}, "", 0, errors.New("owner publication branch prefix is invalid or overlaps the default branch")
	}
	return repo, login, id, nil
}

func validBranchPrefix(prefix string) bool {
	if !strings.HasSuffix(prefix, "/") || len(prefix) < 2 ||
		strings.HasPrefix(prefix, "/") || !validGitRef(strings.TrimSuffix(prefix, "/")) {
		return false
	}
	for _, segment := range strings.Split(strings.TrimSuffix(prefix, "/"), "/") {
		if segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// OwnerBranchAvailable reports a definitive GitHub 404 as an unused ref.
// Other failures, including 403, are ambiguous and fail closed.
func (c Client) OwnerBranchAvailable(ctx context.Context, slug, branch string) (bool, error) {
	if !validSlug(slug) || !validGitRef(branch) {
		return false, errors.New("owner publication branch identity is invalid")
	}
	out, err := c.runner().Run(ctx, "gh", "api", "--include",
		"repos/"+slug+"/git/ref/heads/"+url.PathEscape(branch))
	status := responseStatus(out)
	switch status {
	case 200:
		return false, errors.New("owner publication branch already exists")
	case 404:
		// A ruleset can protect a branch name before its ref exists. The API
		// request is read-only and must succeed before the publisher pushes.
	default:
		if err != nil {
			return false, classify(err, false)
		}
		return false, errors.New("GitHub did not provide a definitive owner branch lookup status")
	}
	out, err = c.runner().Run(ctx, "gh", "api", "repos/"+slug+"/rulesets?per_page=100")
	if err != nil {
		return false, classify(err, false)
	}
	var rulesets []struct {
		Enforcement string `json:"enforcement"`
		Target      string `json:"target"`
		Conditions  struct {
			RefName struct {
				Include []string `json:"include"`
				Exclude []string `json:"exclude"`
			} `json:"ref_name"`
		} `json:"conditions"`
	}
	if json.Unmarshal(out, &rulesets) != nil {
		return false, errors.New("GitHub returned invalid branch ruleset data")
	}
	ref := "refs/heads/" + branch
	for _, ruleset := range rulesets {
		if ruleset.Enforcement != "active" || ruleset.Target != "branch" {
			continue
		}
		include := ruleset.Conditions.RefName.Include
		matches := len(include) == 0
		for _, pattern := range include {
			if pattern == "~DEFAULT_BRANCH" {
				continue
			}
			if githubBranchPattern(pattern, ref) {
				matches = true
			}
		}
		for _, pattern := range ruleset.Conditions.RefName.Exclude {
			if githubBranchPattern(pattern, ref) {
				matches = false
				break
			}
		}
		if matches {
			return false, errors.New("owner publication branch is covered by an active protection ruleset")
		}
	}
	parts := strings.SplitN(slug, "/", 2)
	query := "query($owner:String!,$name:String!){repository(owner:$owner,name:$name){branchProtectionRules(first:100){nodes{pattern} pageInfo{hasNextPage}}}}"
	out, err = c.runner().Run(ctx, "gh", "api", "graphql", "-f", "query="+query,
		"-F", "owner="+parts[0], "-F", "name="+parts[1])
	if err != nil {
		return false, classify(err, false)
	}
	var protections struct {
		Data struct {
			Repository struct {
				BranchProtectionRules struct {
					Nodes []struct {
						Pattern string `json:"pattern"`
					} `json:"nodes"`
					PageInfo struct {
						HasNextPage bool `json:"hasNextPage"`
					} `json:"pageInfo"`
				} `json:"branchProtectionRules"`
			} `json:"repository"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(out, &protections) != nil || len(protections.Errors) != 0 ||
		protections.Data.Repository.BranchProtectionRules.Nodes == nil ||
		protections.Data.Repository.BranchProtectionRules.PageInfo.HasNextPage {
		return false, errors.New("GitHub did not provide definitive classic branch-protection data")
	}
	for _, protection := range protections.Data.Repository.BranchProtectionRules.Nodes {
		if githubBranchPattern(protection.Pattern, branch) {
			return false, errors.New("owner publication branch matches a classic protection rule")
		}
	}
	return true, nil
}

func githubBranchPattern(pattern, ref string) bool {
	if pattern == "~ALL" {
		return true
	}
	if strings.HasPrefix(pattern, "~") {
		return false
	}
	quoted := regexp.QuoteMeta(pattern)
	quoted = strings.ReplaceAll(quoted, `\*`, `.*`)
	quoted = strings.ReplaceAll(quoted, `\?`, `.`)
	matched, err := regexp.MatchString("^"+quoted+"$", ref)
	return err == nil && matched
}

func validGitRef(branch string) bool {
	if branch == "" || strings.HasPrefix(branch, "-") ||
		strings.ContainsAny(branch, " ~^:?*[\\\x00\r\n") || strings.Contains(branch, "..") ||
		strings.HasSuffix(branch, ".") || strings.HasSuffix(branch, ".lock") ||
		strings.Contains(branch, "@{") {
		return false
	}
	for _, segment := range strings.Split(branch, "/") {
		if strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".lock") {
			return false
		}
	}
	return true
}

func responseStatus(out []byte) int {
	line, _, _ := strings.Cut(string(out), "\n")
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 || !(strings.HasPrefix(fields[0], "HTTP/") || fields[0] == "HTTP") {
		return 0
	}
	var status int
	if _, err := fmt.Sscanf(fields[1], "%d", &status); err != nil {
		return 0
	}
	return status
}

func (c Client) PublicRepository(ctx context.Context, slug string) (Repository, error) {
	if !validSlug(slug) {
		return Repository{}, errors.New("repository must be owner/repo")
	}
	out, err := c.runner().Run(ctx, "gh", "api", "repos/"+slug)
	if err != nil {
		return Repository{}, classify(err, false)
	}
	var repo Repository
	if err := json.Unmarshal(out, &repo); err != nil {
		return Repository{}, errors.New("invalid GitHub repository response")
	}
	if repo.FullName == "" || repo.Visibility != "public" || repo.CloneURL == "" || repo.DefaultBranch == "" {
		return Repository{}, errors.New("target must be a public GitHub repository")
	}
	return repo, nil
}

func (c Client) Fork(ctx context.Context, repo Repository, account string) (Repository, error) {
	forkSlug := account + "/" + repo.FullName[strings.IndexByte(repo.FullName, '/')+1:]
	out, err := c.runner().Run(ctx, "gh", "api", "repos/"+repo.FullName+"/forks", "--paginate", "--jq", ".[] | select(.owner.login == "+jsonQuote(account)+")")
	if err != nil {
		return Repository{}, classify(err, false)
	}
	if strings.TrimSpace(string(out)) != "" {
		var existing Repository
		if json.Unmarshal(out, &existing) != nil || !existing.Fork {
			return Repository{}, &Error{Class: MissingAccess}
		}
		if !validSlug(existing.FullName) {
			return Repository{}, &Error{Class: MissingAccess}
		}
		out, err = c.runner().Run(ctx, "gh", "api", "repos/"+existing.FullName)
		if err != nil {
			return Repository{}, classify(err, false)
		}
		if json.Unmarshal(out, &existing) != nil || !existing.Fork {
			return Repository{}, &Error{Class: MissingAccess}
		}
		return existing, &Error{Class: ExistingFork}
	}
	if _, err = c.runner().Run(ctx, "gh", "repo", "fork", repo.FullName, "--clone=false"); err != nil {
		return Repository{}, classify(err, false)
	}
	out, err = c.runner().Run(ctx, "gh", "api", "repos/"+forkSlug)
	if err != nil {
		return Repository{}, classify(err, false)
	}
	var fork Repository
	if json.Unmarshal(out, &fork) != nil || !fork.Fork {
		return Repository{}, errors.New("GitHub did not return the created fork")
	}
	return fork, nil
}

func jsonQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

func validSlug(s string) bool {
	p := strings.Split(s, "/")
	if len(p) != 2 {
		return false
	}
	for _, v := range p {
		if v == "" || strings.ContainsAny(v, " .\\\t\r\n") {
			return false
		}
	}
	return true
}

func classify(err error, auth bool) error {
	if err == nil {
		return nil
	}
	var known *Error
	if errors.As(err, &known) {
		return known
	}
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return &Error{Class: DependencyUnavailable, Err: err}
	}
	class := classifyText(err.Error())
	if auth && class == NetworkFailure {
		class = AuthenticationRevoked
	}
	return &Error{Class: class, Err: err}
}

func classifyText(text string) Failure {
	s := strings.ToLower(text)
	switch {
	case strings.Contains(s, "401"), strings.Contains(s, "auth"):
		return AuthenticationRevoked
	case strings.Contains(s, "403"), strings.Contains(s, "404"), strings.Contains(s, "access"), strings.Contains(s, "permission"):
		return MissingAccess
	case strings.Contains(s, "token"):
		return AuthenticationRevoked
	default:
		return NetworkFailure
	}
}
