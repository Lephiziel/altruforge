package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/task"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type previewSnapshot struct {
	Policy   manifest.Manifest
	Base     string
	Revision string
	Now      time.Time
	Issues   []task.Candidate
	PRTasks  map[string]bool
	State    coordinator.State
}

type previewReader interface {
	ReadPreview(*cobra.Command, string) (previewSnapshot, error)
}

type previewBackend interface {
	Read(context.Context) (coordinator.State, string, time.Time, error)
}

type githubPreviewReader struct {
	runner  task.CommandRunner
	backend previewBackend
}

func (r githubPreviewReader) ReadPreview(cmd *cobra.Command, repository string) (previewSnapshot, error) {
	runner := r.runner
	if runner == nil {
		runner = forgegithub.ExecRunner{}
	}
	policy, base, err := readPreviewPolicy(cmd.Context(), runner, repository)
	if err != nil {
		return previewSnapshot{}, err
	}
	source := task.GitHubSource{Repository: repository, Runner: runner}
	issues, err := source.ListIssues(cmd.Context())
	if err != nil {
		return previewSnapshot{}, classifyPreviewReadError("issues", err)
	}
	prTasks, err := source.OpenHarnessPRTasks(cmd.Context())
	if err != nil {
		return previewSnapshot{}, classifyPreviewReadError("pull requests", err)
	}
	parts := strings.SplitN(repository, "/", 2)
	backend := r.backend
	if backend == nil {
		backend = &coordinator.GitHubBackend{Owner: parts[0], Repository: parts[1]}
	}
	state, revision, now, err := backend.Read(cmd.Context())
	if err != nil {
		return previewSnapshot{}, classifyPreviewReadError("coordinator", err)
	}
	return previewSnapshot{
		Policy: policy, Base: base, Revision: revision, Now: now.UTC(),
		Issues: issues, PRTasks: prTasks, State: state,
	}, nil
}

var previewCommitPattern = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

func readPreviewPolicy(ctx context.Context, runner task.CommandRunner, repository string) (manifest.Manifest, string, error) {
	run := func(args ...string) ([]byte, error) {
		return runner.Run(ctx, "gh", args...)
	}
	repoData, err := run("api", "repos/"+repository)
	if err != nil {
		return manifest.Manifest{}, "", classifyPreviewReadError("project policy", err)
	}
	var repo struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
		Private       bool   `json:"private"`
		Visibility    string `json:"visibility"`
	}
	if json.Unmarshal(repoData, &repo) != nil || repo.Private || repo.Visibility != "public" || !strings.EqualFold(repo.FullName, repository) || repo.DefaultBranch == "" {
		return manifest.Manifest{}, "", exitError{code: 2, err: errors.New("GitHub repository identity or visibility is invalid")}
	}
	commitData, err := run("api", "repos/"+repository+"/commits/"+url.PathEscape(repo.DefaultBranch), "--jq", ".sha")
	if err != nil {
		return manifest.Manifest{}, "", classifyPreviewReadError("project policy", err)
	}
	base := strings.TrimSpace(string(commitData))
	if !previewCommitPattern.MatchString(base) {
		return manifest.Manifest{}, "", exitError{code: 5, err: errors.New("GitHub returned an invalid project base revision")}
	}
	manifestData, err := readPreviewFile(ctx, runner, repository, ".altruforge/project.yaml", base)
	if err != nil {
		return manifest.Manifest{}, "", err
	}
	var declared manifest.Manifest
	if err = yaml.Unmarshal(manifestData, &declared); err != nil {
		return manifest.Manifest{}, "", exitError{code: 2, err: errors.New("project policy is malformed")}
	}
	files := make(map[string]string, len(declared.Instructions))
	for _, file := range declared.Instructions {
		if !safePreviewPath(file) {
			return manifest.Manifest{}, "", exitError{code: 2, err: errors.New("project policy contains an invalid instruction path")}
		}
		data, readErr := readPreviewFile(ctx, runner, repository, file, base)
		if readErr != nil {
			return manifest.Manifest{}, "", readErr
		}
		files[file] = string(data)
	}
	effective, err := manifest.LoadFiles(strings.NewReader(string(manifestData)), base, manifest.ContributorLimits{}, files)
	if err != nil {
		return manifest.Manifest{}, "", exitError{code: 2, err: errors.New("project policy is invalid")}
	}
	return effective.Manifest, base, nil
}

func readPreviewFile(ctx context.Context, runner task.CommandRunner, repository, file, base string) ([]byte, error) {
	target := "repos/" + repository + "/contents/" + escapeGitHubPath(file) + "?ref=" + url.QueryEscape(base)
	output, err := runner.Run(ctx, "gh", "api", target)
	if err != nil {
		return nil, classifyPreviewReadError("project policy", err)
	}
	if len(output) > 16<<20 {
		return nil, exitError{code: 5, err: errors.New("project policy response exceeded its safety limit")}
	}
	var response struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	if json.Unmarshal(output, &response) != nil || response.Type != "file" || response.Encoding != "base64" {
		return nil, exitError{code: 2, err: errors.New("project policy file is missing or malformed")}
	}
	content, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(response.Content, "\n", ""))
	if err != nil {
		return nil, exitError{code: 2, err: errors.New("project policy file encoding is invalid")}
	}
	return content, nil
}

func escapeGitHubPath(file string) string {
	parts := strings.Split(file, "/")
	for i := range parts {
		parts[i] = url.PathEscape(parts[i])
	}
	return strings.Join(parts, "/")
}

func safePreviewPath(file string) bool {
	if file == "" || strings.HasPrefix(file, "/") || strings.ContainsAny(file, "\\:\x00\r\n") || path.Clean(file) != file {
		return false
	}
	for _, segment := range strings.Split(file, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func classifyPreviewReadError(source string, err error) error {
	message := strings.ToLower(err.Error())
	switch {
	case source == "project policy" && strings.Contains(message, "http 404"):
		return exitError{code: 2, err: errors.New("project policy or declared instruction file is missing")}
	case strings.Contains(message, "http 401"), strings.Contains(message, "http 403"), strings.Contains(message, "permission"), strings.Contains(message, "authentication"):
		return exitError{code: 4, err: fmt.Errorf("preview requires read access to GitHub %s", source)}
	case strings.Contains(message, "pagination"), strings.Contains(message, "10000"), strings.Contains(message, "1000 records"):
		return exitError{code: 5, err: fmt.Errorf("GitHub %s pagination was incomplete", source)}
	case source == "coordinator":
		return exitError{code: 5, err: errors.New("coordinator state is unavailable or malformed")}
	default:
		return exitError{code: 5, err: fmt.Errorf("cannot read GitHub %s", source)}
	}
}

func newPreviewCommand() *cobra.Command {
	var jsonMode bool
	return newPreviewCommandWithReader(githubPreviewReader{}, &jsonMode)
}

func newPreviewCommandWithReader(reader previewReader, jsonMode *bool) *cobra.Command {
	cmd := &cobra.Command{Use: "preview <owner/repo>", Short: "Preview eligible issues without claiming work", Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(jsonMode, "json", false, "Write structured JSON")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		repository := args[0]
		if !slugRE.MatchString(repository) {
			return exitError{code: 2, err: errors.New("repository must be owner/name")}
		}
		snapshot, err := reader.ReadPreview(cmd, repository)
		if err != nil {
			return err
		}
		if !strings.EqualFold(snapshot.Policy.Project.Repository, repository) {
			return exitError{code: 5, err: errors.New("project policy repository does not match the requested repository")}
		}
		if snapshot.Policy.Tasks.Source != "github_issues" ||
			snapshot.Policy.Tasks.Selection != "oldest_first" && snapshot.Policy.Tasks.Selection != "agent_ranked" ||
			snapshot.Policy.Tasks.MaxActiveLeases < 1 || snapshot.Policy.Tasks.MaxOpenPullRequests < 1 ||
			snapshot.Policy.Limits.MaxDurationSeconds < 1 || snapshot.Policy.Limits.MaxDurationSeconds > 86400 {
			return exitError{code: 2, err: errors.New("project task policy is invalid or unsupported")}
		}
		summary, err := task.FilterCandidates(repository, snapshot.Issues, snapshot.PRTasks, snapshot.State, snapshot.Now, snapshot.Policy)
		if err != nil {
			return exitError{code: 5, err: errors.New("project eligibility snapshot is invalid")}
		}
		activeLeases := 0
		for _, lease := range snapshot.State.Leases {
			if lease.ExpiresAt.After(snapshot.Now) {
				activeLeases++
			}
		}
		seenTasks := make(map[string]bool)
		for _, pull := range snapshot.State.Published {
			seenTasks[pull.TaskID] = true
		}
		for taskID := range snapshot.State.Reservations {
			seenTasks[taskID] = true
		}
		for taskID := range snapshot.PRTasks {
			seenTasks[taskID] = true
		}
		openPRs := len(seenTasks)
		leaseRemaining := max(0, snapshot.Policy.Tasks.MaxActiveLeases-activeLeases)
		prRemaining := max(0, snapshot.Policy.Tasks.MaxOpenPullRequests-openPRs)
		remaining := min(leaseRemaining, prRemaining)
		issues := make([]int, 0, len(summary.Candidates))
		for _, candidate := range summary.Candidates {
			issues = append(issues, candidate.Number)
		}
		reason := "Eligible issues are a snapshot; a later run revalidates before claiming."
		switch {
		case !snapshot.Policy.Enabled:
			reason = "Project is disabled; ask a maintainer to enable it before running."
		case leaseRemaining == 0 && prRemaining == 0:
			reason = "Active-lease and open-PR capacity are full; wait for a lease to expire or an open PR/reservation to close."
		case leaseRemaining == 0:
			reason = "Active-lease capacity is full; wait for a lease to expire or be released."
		case prRemaining == 0:
			reason = "Open-PR capacity is full; wait for an open harness PR or reservation to close."
		case len(issues) == 0:
			reason = "No eligible issues; add required labels and explicit acceptance criteria, or resolve the listed exclusions."
		}
		result := map[string]any{
			"schema_version": "0.1", "repository": repository, "base_revision": snapshot.Base, "coordinator_revision": snapshot.Revision,
			"server_time": snapshot.Now.Format(time.RFC3339), "enabled": snapshot.Policy.Enabled,
			"permitted_paths": sanitizePolicyStrings(snapshot.Policy.Policy.AllowedPaths), "selection_strategy": snapshot.Policy.Tasks.Selection,
			"denied_paths": sanitizePolicyStrings(snapshot.Policy.Policy.DeniedPaths),
			"budgets": map[string]int{
				"max_active_leases":      snapshot.Policy.Tasks.MaxActiveLeases,
				"max_open_pull_requests": snapshot.Policy.Tasks.MaxOpenPullRequests,
				"max_duration_seconds":   snapshot.Policy.Limits.MaxDurationSeconds,
				"max_attempts":           snapshot.Policy.Limits.MaxAttempts,
			},
			"required_checks": requiredCheckIDs(snapshot.Policy), "active_leases": activeLeases, "open_harness_pull_requests": openPRs,
			"remaining_capacity": map[string]int{"active_leases": leaseRemaining, "open_pull_requests": prRemaining, "available_slots": remaining},
			"eligible_issues":    issues, "excluded": summary.Excluded, "reason": reason,
		}
		if !*jsonMode {
			return writePreviewHuman(cmd, result)
		}
		return output(cmd, true, result, "")
	}
	return cmd
}

func sanitizePolicyStrings(values []string) []string {
	sanitized := make([]string, len(values))
	for i, value := range values {
		var output strings.Builder
		for _, character := range value {
			if unicode.IsControl(character) {
				fmt.Fprintf(&output, "\\u%04x", character)
			} else {
				output.WriteRune(character)
			}
		}
		sanitized[i] = output.String()
	}
	return sanitized
}

func requiredCheckIDs(policy manifest.Manifest) []string {
	var ids []string
	for _, check := range policy.Checks {
		if check.Required {
			ids = append(ids, check.ID)
		}
	}
	return ids
}

func writePreviewHuman(cmd *cobra.Command, result map[string]any) error {
	capacity := result["remaining_capacity"].(map[string]int)
	_, err := fmt.Fprintf(cmd.OutOrStdout(), "Preview: %s\nBase revision: %s\nCoordinator revision: %s\nServer time: %s\nEnabled: %t\nSelection: %s\nPermitted paths: %s\nDenied paths: %s\nBudgets: active leases %v, open PRs %v, run duration %v seconds, attempts %v\nRemaining capacity: %d lease slots, %d open-PR slots\nRequired checks: %v\nEligible issues: %v\nExcluded: %s\n%s\n",
		result["repository"], result["base_revision"], result["coordinator_revision"], result["server_time"], result["enabled"], result["selection_strategy"],
		strings.Join(anyStrings(result["permitted_paths"]), ", "), strings.Join(anyStrings(result["denied_paths"]), ", "),
		result["budgets"].(map[string]int)["max_active_leases"], result["budgets"].(map[string]int)["max_open_pull_requests"],
		result["budgets"].(map[string]int)["max_duration_seconds"], result["budgets"].(map[string]int)["max_attempts"],
		capacity["active_leases"], capacity["open_pull_requests"],
		result["required_checks"], result["eligible_issues"], formatExclusions(result["excluded"].(map[string]int)), result["reason"])
	return err
}

func formatExclusions(excluded map[string]int) string {
	keys := make([]string, 0, len(excluded))
	for key := range excluded {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", key, excluded[key]))
	}
	return strings.Join(parts, ", ")
}

func anyStrings(value any) []string {
	values, _ := value.([]string)
	return values
}
