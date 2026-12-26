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
	"unicode/utf8"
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

type branchRefConditions struct {
	RefName *struct {
		Include []string `json:"include"`
		Exclude []string `json:"exclude"`
	} `json:"ref_name"`
}

// OwnerBranchAvailable reports whether a branch is both absent and outside all
// active protection rules. Ruleset list responses are summaries; conditions
// are always read from each active branch ruleset's detail response.
func (c Client) OwnerBranchAvailable(ctx context.Context, slug, branch string) (bool, error) {
	exists, _, err := c.OwnerBranchState(ctx, slug, branch)
	if err != nil {
		return false, err
	}
	if exists {
		return false, errors.New("owner publication branch already exists")
	}
	return true, nil
}

// OwnerBranchState returns an exact branch head, when present, after checking
// active protection metadata. A caller can safely reconcile only a ref whose
// head equals its durable immutable result.
func (c Client) OwnerBranchState(ctx context.Context, slug, branch string) (bool, string, error) {
	exists, head, err := c.BranchRef(ctx, slug, branch)
	if err != nil {
		return false, "", err
	}
	protected, err := c.ownerBranchProtected(ctx, slug, branch)
	if err != nil {
		return false, "", err
	}
	if protected {
		return false, "", errors.New("owner publication branch matches a protected branch rule")
	}
	return exists, head, nil
}

// BranchRef returns the current immutable head for an exact public GitHub ref.
// Only a definitive 404 means absent; access and transport failures are errors.
func (c Client) BranchRef(ctx context.Context, slug, branch string) (bool, string, error) {
	if !validSlug(slug) || !validGitRef(branch) {
		return false, "", errors.New("owner publication branch identity is invalid")
	}
	out, err := c.runner().Run(ctx, "gh", "api", "--include",
		"repos/"+slug+"/git/ref/heads/"+url.PathEscape(branch))
	status := responseStatus(out)
	var exists bool
	var head string
	switch status {
	case 200:
		var ref struct {
			Object struct {
				SHA string `json:"sha"`
			} `json:"object"`
		}
		if json.Unmarshal(responseBody(out), &ref) != nil || !shaPatternGitHub.MatchString(ref.Object.SHA) {
			return false, "", errors.New("GitHub returned an invalid owner branch ref")
		}
		exists, head = true, ref.Object.SHA
	case 404:
	default:
		if err != nil {
			return false, "", classify(err, false)
		}
		return false, "", errors.New("GitHub did not provide a definitive owner branch lookup status")
	}
	return exists, head, nil
}

var shaPatternGitHub = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func (c Client) ownerBranchProtected(ctx context.Context, slug, branch string) (bool, error) {
	for page := 1; page <= 10; page++ {
		out, err := c.runner().Run(ctx, "gh", "api",
			fmt.Sprintf("repos/%s/rulesets?per_page=100&page=%d", slug, page))
		if err != nil {
			return false, classify(err, false)
		}
		var summaries []struct {
			ID          int64  `json:"id"`
			Target      string `json:"target"`
			Enforcement string `json:"enforcement"`
		}
		if json.Unmarshal(out, &summaries) != nil {
			return false, errors.New("GitHub returned invalid branch ruleset list data")
		}
		for _, summary := range summaries {
			if summary.Target != "branch" || summary.Enforcement != "active" {
				continue
			}
			if summary.ID < 1 {
				return false, errors.New("GitHub returned an active branch ruleset without an identity")
			}
			detailOut, detailErr := c.runner().Run(ctx, "gh", "api",
				fmt.Sprintf("repos/%s/rulesets/%d", slug, summary.ID))
			if detailErr != nil {
				return false, classify(detailErr, false)
			}
			var detail struct {
				ID          int64                `json:"id"`
				Target      string               `json:"target"`
				Enforcement string               `json:"enforcement"`
				Conditions  *branchRefConditions `json:"conditions"`
			}
			if json.Unmarshal(detailOut, &detail) != nil || detail.ID != summary.ID ||
				detail.Target != "branch" || detail.Enforcement != "active" {
				return false, errors.New("GitHub returned inconsistent branch ruleset details")
			}
			matched, matchErr := rulesetMatches(detail.Conditions, "refs/heads/"+branch)
			if matchErr != nil {
				return false, errors.New("GitHub returned unsupported active branch ruleset conditions")
			}
			if matched {
				return true, nil
			}
		}
		if len(summaries) < 100 {
			break
		}
		if page == 10 {
			return false, errors.New("GitHub branch ruleset pagination exceeded the safety limit")
		}
	}

	parts := strings.SplitN(slug, "/", 2)
	query := "query($owner:String!,$name:String!){repository(owner:$owner,name:$name){branchProtectionRules(first:100){nodes{pattern} pageInfo{hasNextPage}}}}"
	out, err := c.runner().Run(ctx, "gh", "api", "graphql", "-f", "query="+query,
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
		matched, matchErr := githubBranchPattern(protection.Pattern, branch)
		if matchErr != nil {
			return false, errors.New("GitHub returned unsupported classic branch-protection syntax")
		}
		if matched {
			return true, nil
		}
	}
	return false, nil
}

func rulesetMatches(conditions *branchRefConditions, ref string) (bool, error) {
	if conditions == nil || conditions.RefName == nil {
		return true, nil
	}
	matched := len(conditions.RefName.Include) == 0
	for _, pattern := range conditions.RefName.Include {
		if pattern == "~DEFAULT_BRANCH" {
			continue
		}
		ok, err := githubBranchPattern(pattern, ref)
		if err != nil {
			return false, err
		}
		matched = matched || ok
	}
	for _, pattern := range conditions.RefName.Exclude {
		ok, err := githubBranchPattern(pattern, ref)
		if err != nil {
			return false, err
		}
		if ok {
			matched = false
			break
		}
	}
	return matched, nil
}

func githubBranchPattern(pattern, ref string) (bool, error) {
	if !utf8.ValidString(pattern) || !utf8.ValidString(ref) {
		return false, errors.New("branch pattern or ref is not valid UTF-8")
	}
	if pattern == "~ALL" {
		return true, nil
	}
	if pattern == "~DEFAULT_BRANCH" {
		return false, nil
	}
	if strings.HasPrefix(pattern, "~") {
		return false, errors.New("unsupported GitHub branch-pattern keyword")
	}
	tokens, err := parseGitHubBranchPattern([]rune(pattern))
	if err != nil {
		return false, err
	}
	path := []rune(ref)
	type state struct{ pattern, path int }
	memo := make(map[state]bool)
	seen := make(map[state]bool)
	var matches func(int, int) bool
	matches = func(pi, ri int) bool {
		key := state{pattern: pi, path: ri}
		if seen[key] {
			return memo[key]
		}
		seen[key] = true
		if pi == len(tokens) {
			memo[key] = ri == len(path)
			return memo[key]
		}

		token := tokens[pi]
		switch token.kind {
		case branchLiteral:
			memo[key] = ri < len(path) && path[ri] == token.literal && matches(pi+1, ri+1)
		case branchQuestion:
			memo[key] = ri < len(path) && path[ri] != '/' && matches(pi+1, ri+1)
		case branchClass:
			memo[key] = ri < len(path) && path[ri] != '/' &&
				token.class.matches(path[ri]) && matches(pi+1, ri+1)
		case branchStar:
			memo[key] = matches(pi+1, ri)
			for end := ri; !memo[key] && end < len(path) && path[end] != '/'; end++ {
				memo[key] = matches(pi+1, end+1)
			}
		case branchGlobDirectories:
			// A recursive wildcard is only emitted for a complete **/
			// component. It consumes zero or more path components plus '/'.
			memo[key] = matches(pi+1, ri)
			for end := ri; !memo[key] && end < len(path); end++ {
				if path[end] == '/' {
					memo[key] = matches(pi+1, end+1)
				}
			}
		}
		return memo[key]
	}
	return matches(0, 0), nil
}

type branchPatternTokenKind uint8

const (
	branchLiteral branchPatternTokenKind = iota
	branchQuestion
	branchClass
	branchStar
	branchGlobDirectories
)

type branchRuneRange struct {
	first rune
	last  rune
}

type branchCharacterClass struct {
	negated bool
	ranges  []branchRuneRange
}

func (c branchCharacterClass) matches(candidate rune) bool {
	contained := false
	for _, interval := range c.ranges {
		if candidate >= interval.first && candidate <= interval.last {
			contained = true
			break
		}
	}
	if c.negated {
		return !contained
	}
	return contained
}

type branchPatternToken struct {
	kind    branchPatternTokenKind
	literal rune
	class   branchCharacterClass
}

func parseGitHubBranchPattern(pattern []rune) ([]branchPatternToken, error) {
	tokens := make([]branchPatternToken, 0, len(pattern))
	for i := 0; i < len(pattern); {
		switch pattern[i] {
		case '*':
			start := i
			for i < len(pattern) && pattern[i] == '*' {
				i++
			}
			if i-start >= 2 && (start == 0 || pattern[start-1] == '/') &&
				i < len(pattern) && pattern[i] == '/' {
				tokens = append(tokens, branchPatternToken{kind: branchGlobDirectories})
				i++
			} else {
				// Embedded or terminal double stars are ordinary pathname
				// wildcards and cannot consume '/'.
				tokens = append(tokens, branchPatternToken{kind: branchStar})
			}
		case '?':
			tokens = append(tokens, branchPatternToken{kind: branchQuestion})
			i++
		case '[':
			class, next, err := parseGitHubCharacterClass(pattern, i)
			if err != nil {
				return nil, err
			}
			tokens = append(tokens, branchPatternToken{kind: branchClass, class: class})
			i = next
		case '\\':
			return nil, errors.New("backslash escapes are unsupported in GitHub branch patterns")
		default:
			tokens = append(tokens, branchPatternToken{kind: branchLiteral, literal: pattern[i]})
			i++
		}
	}
	return tokens, nil
}

func parseGitHubCharacterClass(pattern []rune, start int) (branchCharacterClass, int, error) {
	end := start + 1
	for end < len(pattern) && pattern[end] != ']' {
		if pattern[end] == '[' || pattern[end] == '\\' {
			return branchCharacterClass{}, 0, errors.New("unsupported nested or escaped branch-pattern character class")
		}
		end++
	}
	if end == len(pattern) {
		return branchCharacterClass{}, 0, errors.New("unterminated branch-pattern character class")
	}
	content := pattern[start+1 : end]
	if len(content) == 0 {
		return branchCharacterClass{}, 0, errors.New("empty branch-pattern character class")
	}
	class := branchCharacterClass{}
	if content[0] == '!' || content[0] == '^' {
		class.negated = true
		content = content[1:]
	}
	if len(content) == 0 {
		return branchCharacterClass{}, 0, errors.New("empty negated branch-pattern character class")
	}
	for i := 0; i < len(content); {
		if i+2 < len(content) && content[i+1] == '-' {
			if content[i] > content[i+2] {
				return branchCharacterClass{}, 0, errors.New("descending range in branch-pattern character class")
			}
			class.ranges = append(class.ranges, branchRuneRange{first: content[i], last: content[i+2]})
			i += 3
			continue
		}
		class.ranges = append(class.ranges, branchRuneRange{first: content[i], last: content[i]})
		i++
	}
	return class, end + 1, nil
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

func responseBody(out []byte) []byte {
	if i := bytes.Index(out, []byte("\r\n\r\n")); i >= 0 {
		return out[i+4:]
	}
	if i := bytes.Index(out, []byte("\n\n")); i >= 0 {
		return out[i+2:]
	}
	return nil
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
