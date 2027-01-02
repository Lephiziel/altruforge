package coordinator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/Lephiziel/altruforge/internal/manifest"
)

type issueCommentEvent struct {
	Action     string `json:"action"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	Issue struct {
		Number      int             `json:"number"`
		PullRequest json.RawMessage `json:"pull_request"`
	} `json:"issue"`
	Sender struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
		Type  string `json:"type"`
	} `json:"sender"`
	Comment struct {
		ID   int64  `json:"id"`
		Body string `json:"body"`
		User struct {
			Login string `json:"login"`
			ID    int64  `json:"id"`
			Type  string `json:"type"`
		} `json:"user"`
	} `json:"comment"`
}

var (
	prRunMarkerPattern  = regexp.MustCompile(`<!-- altruforge-run:(run_[0-9a-f]{32}) -->`)
	prTaskMarkerPattern = regexp.MustCompile(`<!-- altruforge-task:(github:[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*) -->`)
)

// ProcessIssueComment accepts only a real issue_comment event for the configured
// repository. It treats the comment as a tiny data protocol and never executes it.
func ProcessIssueComment(ctx context.Context, eventPath, repo, projectDir, baseSHA, token string) error {
	return processIssueComment(ctx, eventPath, repo, projectDir, baseSHA, token, nil)
}

func processIssueComment(ctx context.Context, eventPath, repo, projectDir, baseSHA, token string, backend *GitHubBackend) error {
	event, err := readIssueComment(eventPath)
	if err != nil {
		return err
	}
	owner, name, err := parseRepository(repo)
	if err != nil {
		return err
	}
	if !strings.EqualFold(event.Repository.FullName, repo) {
		return errors.New("event repository does not match the configured target")
	}
	if event.Action != "created" || event.Issue.Number < 1 || event.Comment.ID < 1 {
		return errors.New("unsupported or incomplete issue-comment event")
	}
	if len(event.Issue.PullRequest) > 0 && string(event.Issue.PullRequest) != "null" {
		return errors.New("pull-request comments are not accepted as task lease requests")
	}
	if event.Sender.Type != "User" || event.Sender.ID < 1 || event.Sender.ID != event.Comment.User.ID || !strings.EqualFold(event.Sender.Login, event.Comment.User.Login) {
		return errors.New("GitHub event actor does not match the authenticated comment author")
	}
	if backend == nil {
		backend = &GitHubBackend{Owner: owner, Repository: name, Token: token}
	} else {
		backend.Owner, backend.Repository, backend.Token = owner, name, token
	}
	currentIssue, err := backend.issueState(ctx, event.Issue.Number)
	if err != nil {
		return err
	}
	if currentIssue.IsPullRequest {
		return errors.New("pull requests cannot be leased as issues")
	}
	actor := Holder{GitHubLogin: event.Sender.Login, GitHubUserID: event.Sender.ID}
	if len(baseSHA) != 40 && len(baseSHA) != 64 {
		return errors.New("trusted workflow must provide the pinned base commit")
	}
	manifestFile, err := os.Open(filepath.Join(projectDir, ".altruforge", "project.yaml"))
	if err != nil {
		return fmt.Errorf("open trusted project manifest: %w", err)
	}
	policy, err := manifest.Load(manifestFile, projectDir, baseSHA, manifest.ContributorLimits{})
	manifestFile.Close()
	if err != nil {
		return fmt.Errorf("load trusted project policy: %w", err)
	}
	if !strings.EqualFold(policy.Manifest.Project.Repository, repo) {
		return errors.New("project manifest repository does not match event repository")
	}
	if len(event.Comment.Body) > 2048 || strings.ContainsAny(event.Comment.Body, "\r\n") {
		return errors.New("coordinator command must be a single line under 2048 bytes")
	}
	fields := strings.Fields(event.Comment.Body)
	requestID := "comment-" + strconv.FormatInt(event.Comment.ID, 10)
	adminCommand := len(fields) > 1 && (fields[1] == "revoke" || fields[1] == "reconcile")
	command := ""
	if len(fields) > 1 {
		command = fields[1]
	}
	if !adminCommand && command != "release" && currentIssue.State != "open" {
		return errors.New("only open issues can be claimed, renewed, recovered, or published")
	}
	if len(fields) > 0 && fields[0] == "/altruforge" && len(fields) > 1 && fields[1] == "revoke" {
		if len(fields) != 3 {
			return errors.New("usage: /altruforge revoke <github-user-id>")
		}
		userID, parseErr := strconv.ParseInt(fields[2], 10, 64)
		if parseErr != nil || userID < 1 {
			return errors.New("GitHub user ID must be a positive integer")
		}
		maintainer, err := backend.maintainer(ctx, actor.GitHubLogin)
		if err != nil {
			return err
		}
		if !maintainer {
			return errors.New("GitHub actor lacks maintainer permission to revoke access")
		}
		if err = backend.EnsureStateBranch(ctx); err != nil {
			return err
		}
		engine := Engine{Backend: backend}
		if err = engine.Revoke(ctx, requestID, actor, userID, true); err != nil {
			return err
		}
		return backend.replyOnce(ctx, event.Issue.Number, requestID, fmt.Sprintf("GitHub account ID %d has been revoked from future lease operations.", userID))
	}
	if len(fields) > 0 && fields[0] == "/altruforge" && len(fields) > 1 && fields[1] == "reconcile" {
		if len(fields) != 4 {
			return errors.New("usage: /altruforge reconcile <lease-id> <generation>")
		}
		generation, parseErr := strconv.ParseUint(fields[3], 10, 64)
		if parseErr != nil || generation == 0 {
			return errors.New("generation must be a positive integer")
		}
		maintainer, err := backend.maintainer(ctx, actor.GitHubLogin)
		if err != nil {
			return err
		}
		if !maintainer {
			return errors.New("GitHub actor lacks maintainer permission to reconcile leases")
		}
		taskID := "github:" + repo + "#" + strconv.Itoa(event.Issue.Number)
		current, _, _, err := backend.Read(ctx)
		if err != nil {
			return err
		}
		reservation, ok := current.Reservations[taskID]
		if !ok || reservation.LeaseID != fields[2] || reservation.Generation != generation {
			return errors.New("no matching lease reservation exists for this issue")
		}
		prNumber, resultCommit, err := backend.openPullRequestForRun(ctx, reservation.RunID, taskID, reservation.BaseSHA, reservation.BaseRef)
		if err != nil {
			return err
		}
		engine := Engine{Backend: backend}
		if err = engine.ReconcileExpired(ctx, requestID, taskID, fields[2], generation, prNumber, resultCommit, true); err != nil {
			return err
		}
		message := "Expired lease reservation reconciled; no matching open PR remains."
		if prNumber > 0 {
			message = fmt.Sprintf("Expired lease reservation reconciled to open PR #%d.", prNumber)
		}
		return backend.replyOnce(ctx, event.Issue.Number, requestID, message)
	}
	if command == "recover" {
		request, parseErr := parseComment(event.Comment.Body, event.Comment.ID, event.Issue.Number, repo, actor)
		if parseErr != nil {
			return fmt.Errorf("invalid publication recovery request: %w", parseErr)
		}
		if currentIssue.State != "open" {
			return errors.New("publication recovery requires the original issue to remain open")
		}
		if !policy.CanStartContribution() {
			return errors.New("project contributions are disabled")
		}
		if request.TaskFingerprint != TaskFingerprint(currentIssue.Title, currentIssue.Body) {
			return errors.New("task title or body changed since the verified candidate was selected")
		}
		oldPolicy, loadErr := loadPolicyAt(ctx, projectDir, request.BaseSHA)
		if loadErr != nil {
			return fmt.Errorf("cannot revalidate the candidate's pinned policy: %w", loadErr)
		}
		if oldPolicy.PolicyDigest != strings.TrimPrefix(request.Policy, "sha256:") ||
			!reflect.DeepEqual(oldPolicy.Manifest, policy.Manifest) ||
			!reflect.DeepEqual(oldPolicy.Instructions, policy.Instructions) ||
			oldPolicy.Manifest.Project.DefaultBranch != policy.Manifest.Project.DefaultBranch ||
			request.BaseRef != policy.Manifest.Project.DefaultBranch {
			return errors.New("current project policy differs from the verified candidate's pinned policy")
		}
		if err = requireAncestor(ctx, projectDir, request.BaseSHA, baseSHA); err != nil {
			return fmt.Errorf("candidate base is not an ancestor of the current project base: %w", err)
		}
		state, _, _, err := backend.Read(ctx)
		if err != nil {
			return err
		}
		if record, exists := state.Requests[request.RequestID]; exists {
			if record.Request == nil || *record.Request != request || record.Result.Lease == nil {
				return errors.New("saved publication recovery request conflicts with this repeated command")
			}
			engine := Engine{Backend: backend, Limits: Limits{MaxActiveLeases: policy.Manifest.Tasks.MaxActiveLeases, MaxOpenPullRequests: policy.Manifest.Tasks.MaxOpenPullRequests}}
			result, replayErr := engine.Do(ctx, request)
			if replayErr != nil {
				return replayErr
			}
			if result.Lease == nil || result.Lease.LeaseID != record.Result.Lease.LeaseID {
				return errors.New("saved publication recovery result is no longer authoritative")
			}
			return backend.replyOnce(ctx, event.Issue.Number, request.RequestID, formatResult(request, result))
		}
		reservation, ok := state.Reservations[request.TaskID]
		if !ok || reservation.LeaseID != request.LeaseID || reservation.Generation != request.Generation ||
			reservation.RunID != request.RunID || reservation.Holder.GitHubUserID != actor.GitHubUserID {
			return errors.New("no matching expired reservation remains for this run and actor")
		}
		prNumber, _, err := backend.openPullRequestForRun(ctx, request.RunID, request.TaskID, request.BaseSHA, request.BaseRef)
		if err != nil {
			return fmt.Errorf("cannot establish publication absence: %w", err)
		}
		if prNumber > 0 {
			return errors.New("matching open pull request already exists; publication recovery is not available")
		}
		engine := Engine{Backend: backend, Limits: Limits{MaxActiveLeases: policy.Manifest.Tasks.MaxActiveLeases, MaxOpenPullRequests: policy.Manifest.Tasks.MaxOpenPullRequests}}
		result, err := engine.Do(ctx, request)
		if err != nil {
			return err
		}
		return backend.replyOnce(ctx, event.Issue.Number, request.RequestID, formatResult(request, result))
	}
	request, err := parseComment(event.Comment.Body, event.Comment.ID, event.Issue.Number, repo, actor)
	if err != nil {
		return fmt.Errorf("invalid lease request: %w", err)
	}
	if request.Action != "claim" && request.Action != "renew" && request.Action != "release" && request.Action != "publish" {
		return errors.New("unsupported issue-comment action")
	}
	if request.Action == "claim" {
		if !eligibleTaskLabels(currentIssue.Labels, policy.Manifest.Tasks.RequiredLabels, policy.Manifest.Tasks.ExcludedLabels) {
			return errors.New("issue labels do not satisfy project task eligibility policy")
		}
		request.BaseSHA = strings.ToLower(baseSHA)
		request.BaseRef = policy.Manifest.Project.DefaultBranch
		request.Policy = "sha256:" + policy.PolicyDigest
	}
	if request.Action == "publish" {
		state, _, _, readErr := backend.Read(ctx)
		if readErr != nil {
			return readErr
		}
		if record, exists := state.Requests[request.RequestID]; exists && record.Request != nil && matchesPublishReplay(*record.Request, request) {
			if record.Result.PullRequestNumber != request.PullRequestNumber {
				return errors.New("saved publication result does not match the repeated request")
			}
			if _, published := state.Published[request.PullRequestNumber]; !published {
				return errors.New("saved publication result has no authoritative published record")
			}
			engine := Engine{Backend: backend, Limits: Limits{MaxActiveLeases: policy.Manifest.Tasks.MaxActiveLeases, MaxOpenPullRequests: policy.Manifest.Tasks.MaxOpenPullRequests}}
			result, replayErr := engine.Do(ctx, *record.Request)
			if replayErr != nil {
				return replayErr
			}
			return backend.replyOnce(ctx, event.Issue.Number, request.RequestID, formatResult(*record.Request, result))
		}
		lease, ok := state.Leases[request.TaskID]
		if !ok || lease.LeaseID != request.LeaseID || lease.Generation != request.Generation || lease.Holder.GitHubUserID != actor.GitHubUserID {
			return errors.New("publish request is not from the current lease holder")
		}
		request.RunID, request.BaseSHA, request.BaseRef, request.Policy = lease.RunID, lease.BaseSHA, lease.BaseRef, lease.PolicyDigest
		if err = backend.verifyPullRequest(ctx, request.PullRequestNumber, lease.RunID, lease.TaskID, request.ResultCommit, lease.BaseSHA, lease.BaseRef); err != nil {
			return err
		}
	}
	if !policy.CanStartContribution() && request.Action != "release" {
		return errors.New("project contributions are disabled")
	}
	if request.Action == "claim" {
		if err = backend.EnsureStateBranch(ctx); err != nil {
			return err
		}
	}
	if err = validateRequest(request); err != nil {
		return fmt.Errorf("invalid lease request: %w", err)
	}
	engine := Engine{Backend: backend, Limits: Limits{MaxActiveLeases: policy.Manifest.Tasks.MaxActiveLeases, MaxOpenPullRequests: policy.Manifest.Tasks.MaxOpenPullRequests}}
	result, err := engine.Do(ctx, request)
	if err != nil {
		return err
	}
	body := formatResult(request, result)
	return backend.replyOnce(ctx, event.Issue.Number, "comment-"+strconv.FormatInt(event.Comment.ID, 10), body)
}

func loadPolicyAt(ctx context.Context, repoRoot, base string) (*manifest.Effective, error) {
	if !shaPattern.MatchString(base) {
		return nil, errors.New("candidate base must be a full commit ID")
	}
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "-C", repoRoot, "show", base+":.altruforge/project.yaml")
	cmd.Env = coordinatorGitEnv()
	raw, err := cmd.Output()
	if err != nil {
		return nil, errors.New("candidate-base manifest object is unavailable")
	}
	return manifest.Load(bytes.NewReader(raw), repoRoot, base, manifest.ContributorLimits{})
}

func requireAncestor(ctx context.Context, repoRoot, ancestor, descendant string) error {
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "-C", repoRoot, "merge-base", "--is-ancestor", ancestor, descendant)
	cmd.Env = coordinatorGitEnv()
	if err := cmd.Run(); err != nil {
		return errors.New("Git cannot prove the original candidate base is an ancestor")
	}
	return nil
}

func coordinatorGitEnv() []string {
	env := []string{"GIT_NO_LAZY_FETCH=1", "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null"}
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GIT_") || strings.HasPrefix(entry, "HOME=") {
			continue
		}
		env = append(env, entry)
	}
	return env
}

func matchesPublishReplay(saved, submitted Request) bool {
	return saved.Action == "publish" && submitted.Action == "publish" &&
		saved.RequestID == submitted.RequestID && saved.TaskID == submitted.TaskID &&
		saved.Holder == submitted.Holder && saved.LeaseID == submitted.LeaseID &&
		saved.Generation == submitted.Generation && saved.PullRequestNumber == submitted.PullRequestNumber &&
		saved.ResultCommit == submitted.ResultCommit
}

func eligibleTaskLabels(labels map[string]bool, required, excluded []string) bool {
	for _, label := range required {
		if !labels[strings.ToLower(label)] {
			return false
		}
	}
	for _, label := range excluded {
		if labels[strings.ToLower(label)] {
			return false
		}
	}
	return true
}

func ProcessPullRequestClosed(ctx context.Context, eventPath, repo, token string) error {
	data, err := os.Open(eventPath)
	if err != nil {
		return fmt.Errorf("read GitHub event: %w", err)
	}
	defer data.Close()
	var event struct {
		Action     string `json:"action"`
		Repository struct {
			FullName string `json:"full_name"`
		} `json:"repository"`
		PullRequest struct {
			Number   int    `json:"number"`
			ID       int64  `json:"id"`
			ClosedAt string `json:"closed_at"`
			Body     string `json:"body"`
		} `json:"pull_request"`
	}
	if err = json.NewDecoder(io.LimitReader(data, 1<<20)).Decode(&event); err != nil {
		return fmt.Errorf("parse GitHub event: %w", err)
	}
	if event.Action != "closed" || !strings.EqualFold(event.Repository.FullName, repo) || event.PullRequest.Number < 1 || event.PullRequest.ID < 1 || event.PullRequest.ClosedAt == "" {
		return errors.New("invalid pull-request-closed event origin")
	}
	owner, name, err := parseRepository(repo)
	if err != nil {
		return err
	}
	backend := &GitHubBackend{Owner: owner, Repository: name, Token: token}
	current, err := backend.issueState(ctx, event.PullRequest.Number)
	if err != nil {
		return err
	}
	if !current.IsPullRequest {
		return errors.New("closed event does not identify a pull request")
	}
	if current.State != "closed" {
		return nil
	}
	exists, err := backend.HasStateBranch(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return nil
	}
	runID, taskID := parsePRMarkers(event.PullRequest.Body)
	state, _, _, err := backend.Read(ctx)
	if err != nil {
		return err
	}
	_, tracked := state.Published[event.PullRequest.Number]
	pending := false
	if taskID != "" && runID != "" {
		if reservation, ok := state.Reservations[taskID]; ok && reservation.RunID == runID {
			pending = true
		}
	}
	if !tracked && !pending {
		return nil
	}
	engine := Engine{Backend: backend}
	return engine.ClosePullRequest(ctx, fmt.Sprintf("pr-closed-%d-%s", event.PullRequest.ID, event.PullRequest.ClosedAt), event.PullRequest.Number, taskID, runID)
}

func parsePRMarkers(body string) (runID, taskID string) {
	runs := prRunMarkerPattern.FindAllStringSubmatch(body, -1)
	tasks := prTaskMarkerPattern.FindAllStringSubmatch(body, -1)
	if len(runs) == 0 || len(tasks) == 0 {
		return "", ""
	}
	runID, taskID = runs[0][1], tasks[0][1]
	for _, match := range runs[1:] {
		if match[1] != runID {
			return "", ""
		}
	}
	for _, match := range tasks[1:] {
		if match[1] != taskID {
			return "", ""
		}
	}
	return runID, taskID
}

func readIssueComment(path string) (issueCommentEvent, error) {
	file, err := os.Open(path)
	if err != nil {
		return issueCommentEvent{}, fmt.Errorf("read GitHub event: %w", err)
	}
	defer file.Close()
	var event issueCommentEvent
	if err = json.NewDecoder(io.LimitReader(file, 1<<20)).Decode(&event); err != nil {
		return event, fmt.Errorf("parse GitHub event: %w", err)
	}
	return event, nil
}

func parseRepository(value string) (string, string, error) {
	parts := strings.Split(value, "/")
	component := regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	if len(parts) != 2 || !component.MatchString(parts[0]) || !component.MatchString(parts[1]) || parts[0] == "." || parts[0] == ".." || parts[1] == "." || parts[1] == ".." {
		return "", "", errors.New("repository must be owner/name")
	}
	return parts[0], parts[1], nil
}

func parseComment(body string, commentID int64, issue int, repo string, actor Holder) (Request, error) {
	if commentID < 1 || issue < 1 {
		return Request{}, errors.New("invalid GitHub comment identity")
	}
	if len(body) > 2048 || strings.ContainsAny(body, "\r\n") {
		return Request{}, errors.New("command must be a single line under 2048 bytes")
	}
	fields := strings.Fields(body)
	if len(fields) < 3 || fields[0] != "/altruforge" {
		return Request{}, errors.New("expected /altruforge claim, renew, or release")
	}
	task := "github:" + repo + "#" + strconv.Itoa(issue)
	r := Request{RequestID: "comment-" + strconv.FormatInt(commentID, 10), Action: fields[1], TaskID: task, Holder: actor}
	switch r.Action {
	case "claim":
		if len(fields) < 3 || len(fields) > 4 || !runIDPattern.MatchString(fields[2]) {
			return Request{}, errors.New("usage: /altruforge claim run_<32 lowercase hex> [duration-seconds]")
		}
		r.RunID = fields[2]
		r.DurationSeconds = 1800
		if len(fields) == 4 {
			n, err := strconv.ParseInt(fields[3], 10, 64)
			if err != nil {
				return Request{}, errors.New("duration-seconds must be an integer")
			}
			r.DurationSeconds = n
		}
	case "renew":
		if len(fields) < 4 || len(fields) > 5 {
			return Request{}, errors.New("usage: /altruforge renew <lease-id> <generation> [duration-seconds]")
		}
		r.LeaseID = fields[2]
		gen, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			return Request{}, errors.New("generation must be a positive integer")
		}
		r.Generation = gen
		r.DurationSeconds = 1800
		if len(fields) == 5 {
			n, err := strconv.ParseInt(fields[4], 10, 64)
			if err != nil {
				return Request{}, errors.New("duration-seconds must be an integer")
			}
			r.DurationSeconds = n
		}
	case "release":
		if len(fields) != 4 {
			return Request{}, errors.New("usage: /altruforge release <lease-id> <generation>")
		}
		r.LeaseID = fields[2]
		gen, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			return Request{}, errors.New("generation must be a positive integer")
		}
		r.Generation = gen
	case "publish":
		if len(fields) != 6 {
			return Request{}, errors.New("usage: /altruforge publish <lease-id> <generation> <pr-number> <result-commit>")
		}
		r.LeaseID = fields[2]
		gen, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil {
			return Request{}, errors.New("generation must be a positive integer")
		}
		r.Generation = gen
		number, err := strconv.Atoi(fields[4])
		if err != nil {
			return Request{}, errors.New("pull request number must be an integer")
		}
		r.PullRequestNumber = number
		r.ResultCommit = strings.ToLower(fields[5])
	case "recover":
		if len(fields) != 12 || !leaseIDPattern.MatchString(fields[2]) ||
			!runIDPattern.MatchString(fields[4]) || !shaPattern.MatchString(fields[5]) ||
			!validBaseRef(fields[6]) || !digestPattern.MatchString(fields[7]) ||
			!shaPattern.MatchString(fields[8]) || !digestPattern.MatchString(fields[9]) ||
			!digestHexPattern.MatchString(fields[10]) || !digestHexPattern.MatchString(fields[11]) {
			return Request{}, errors.New("usage: /altruforge recover <expired-lease-id> <generation> <run-id> <base-sha> <base-ref> <policy-digest> <result-sha> <tree-digest> <task-fingerprint> <request-token>")
		}
		generation, err := strconv.ParseUint(fields[3], 10, 64)
		if err != nil || generation == 0 {
			return Request{}, errors.New("generation must be a positive integer")
		}
		r.RequestID = "recovery-" + fields[11]
		r.LeaseID, r.Generation, r.RunID = fields[2], generation, fields[4]
		r.BaseSHA, r.BaseRef, r.Policy, r.ResultCommit = fields[5], fields[6], fields[7], fields[8]
		r.ResultTreeDigest, r.TaskFingerprint = fields[9], fields[10]
		r.DurationSeconds = PublicationRecoveryLeaseSeconds
	default:
		return Request{}, errors.New("unknown command")
	}
	if r.Action == "claim" {
		if r.DurationSeconds < 60 || r.DurationSeconds > 86400 {
			return Request{}, errors.New("lease duration must be between 60 and 86400 seconds")
		}
		return r, nil // Base and policy are derived from the trusted pinned project tree.
	}
	if r.Action == "publish" {
		if r.LeaseID == "" || r.Generation == 0 || r.Holder.GitHubUserID < 1 || r.PullRequestNumber < 1 || !shaPattern.MatchString(r.ResultCommit) {
			return Request{}, errors.New("publish command has invalid lease, actor, PR, or result identity")
		}
		return r, nil // Base and policy are read from the authoritative active lease.
	}
	return r, validateRequest(r)
}

func formatResult(r Request, result Result) string {
	if result.Lease != nil {
		l := result.Lease
		message := fmt.Sprintf("Task lease %s: **%s**, generation %d, expires %s (UTC). Base `%s`; policy `%s`. Based on authoritative state commit `%s`.", l.LeaseID, r.Action, l.Generation, l.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z"), l.BaseSHA, l.PolicyDigest, l.StateCommit)
		if l.Recovery != nil {
			message += fmt.Sprintf(" Recovered publication authority for run `%s`, result `%s`, tree `%s`; prior lease `%s` generation %d is fenced.", l.RunID, l.Recovery.ResultCommit, l.Recovery.ResultTreeDigest, l.Recovery.PreviousLeaseID, l.Recovery.PreviousGeneration)
		}
		return message
	}
	if r.Action == "publish" && result.PullRequestNumber > 0 {
		repository := strings.TrimPrefix(strings.SplitN(r.TaskID, "#", 2)[0], "github:")
		return fmt.Sprintf("Draft PR #%d is registered for review: https://github.com/%s/pull/%d. Upstream checks may still be pending; no merge was performed.", result.PullRequestNumber, repository, result.PullRequestNumber)
	}
	return fmt.Sprintf("Task lease request **%s** completed.", r.Action)
}
