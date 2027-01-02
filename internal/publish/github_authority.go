package publish

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
)

// GitHubAuthority reads public coordinator state and submits the existing
// trusted issue-comment publish command through gh api. GitHub CLI owns
// authentication; this adapter never extracts its credential.
type GitHubAuthority struct {
	Runner       forgegithub.InputRunner
	Client       *http.Client
	APIURL       string
	PollInterval time.Duration
	WaitTimeout  time.Duration
}

func (a GitHubAuthority) httpClient() *http.Client {
	if a.Client != nil {
		return a.Client
	}
	client := forgegithub.APIClient(a.Runner)
	client.Timeout = 20 * time.Second
	return client
}

func (a GitHubAuthority) apiURL() string {
	if a.APIURL != "" {
		return strings.TrimRight(a.APIURL, "/")
	}
	return "https://api.github.com"
}

func (a GitHubAuthority) request(ctx context.Context, method, target string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return a.httpClient().Do(req)
}

func (a GitHubAuthority) endpoint(repo, suffix string) string {
	parts := strings.SplitN(repo, "/", 2)
	return a.apiURL() + "/repos/" + url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]) + suffix
}

func decodeAPI(resp *http.Response, into any) error {
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("GitHub API returned HTTP %d", resp.StatusCode)
	}
	if into == nil {
		_, err := io.Copy(io.Discard, resp.Body)
		return err
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(into); err != nil {
		return errors.New("GitHub API returned an invalid response")
	}
	return nil
}

func (a GitHubAuthority) readState(ctx context.Context, repo string) (coordinator.State, time.Time, error) {
	refPath := "/git/ref/heads/" + url.PathEscape(coordinator.StateBranch)
	resp, err := a.request(ctx, http.MethodGet, a.endpoint(repo, refPath), nil)
	if err != nil {
		return coordinator.State{}, time.Time{}, errors.New("cannot read authoritative coordinator ref")
	}
	now, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		resp.Body.Close()
		return coordinator.State{}, time.Time{}, errors.New("coordinator response has no valid server Date")
	}
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err = decodeAPI(resp, &ref); err != nil || !shaPattern.MatchString(ref.Object.SHA) {
		return coordinator.State{}, time.Time{}, errors.New("coordinator ref is invalid")
	}
	query := url.Values{"ref": {ref.Object.SHA}}
	target := a.endpoint(repo, "/contents/"+url.PathEscape(coordinator.StatePath)) + "?" + query.Encode()
	resp, err = a.request(ctx, http.MethodGet, target, nil)
	if err != nil {
		return coordinator.State{}, time.Time{}, errors.New("cannot read authoritative coordinator state")
	}
	var content struct {
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err = decodeAPI(resp, &content); err != nil || content.Encoding != "base64" {
		return coordinator.State{}, time.Time{}, errors.New("coordinator state content is invalid")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(content.Content, "\n", ""))
	if err != nil {
		return coordinator.State{}, time.Time{}, errors.New("coordinator state encoding is invalid")
	}
	var state coordinator.State
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&state) != nil || decoder.Decode(new(any)) != io.EOF || state.Validate() != nil {
		return coordinator.State{}, time.Time{}, errors.New("authoritative coordinator state failed validation")
	}
	return state, now.UTC(), nil
}

func (a GitHubAuthority) Authorize(ctx context.Context, e Evidence) error {
	if err := a.verifyActor(ctx, e); err != nil {
		return err
	}
	if err := a.verifyTarget(ctx, e); err != nil {
		return err
	}
	state, now, err := a.readState(ctx, e.Repository)
	if err != nil {
		return err
	}
	if state.Revoked[e.ActorID] {
		return errors.New("GitHub contributor is revoked by the coordinator")
	}
	if published, ok := matchingPublished(state, e); ok {
		if published.HolderUserID == e.ActorID {
			return nil
		}
	}
	lease, ok := state.Leases[e.TaskID]
	if !ok || !leaseMatches(lease, e) || !lease.ExpiresAt.After(now) {
		return errors.New("current coordinator lease generation, actor, base, policy, or expiry does not match")
	}
	return nil
}

// RecoverPublication requests a new coordinator generation for the same
// immutable verified result. requestToken is durably persisted by the caller
// before this method may create an issue comment.
func (a GitHubAuthority) RecoverPublication(ctx context.Context, e Evidence, taskFingerprint, requestToken string) (coordinator.Lease, error) {
	if err := validate(e); err != nil {
		return coordinator.Lease{}, err
	}
	if !snapshotHash.MatchString(taskFingerprint) || !snapshotHash.MatchString(requestToken) {
		return coordinator.Lease{}, errors.New("publication recovery request identity is invalid")
	}
	if err := a.verifyActor(ctx, e); err != nil {
		return coordinator.Lease{}, err
	}
	if err := a.verifyTarget(ctx, e); err != nil {
		return coordinator.Lease{}, err
	}
	request := coordinator.Request{
		RequestID: "recovery-" + requestToken, Action: "recover", TaskID: e.TaskID, RunID: e.RunID,
		Holder:  coordinator.Holder{GitHubLogin: e.ActorLogin, GitHubUserID: e.ActorID},
		BaseSHA: e.BaseSHA, BaseRef: e.BaseRef, Policy: e.PolicyDigest,
		LeaseID: e.LeaseID, Generation: e.Generation,
		DurationSeconds: coordinator.PublicationRecoveryLeaseSeconds,
		ResultCommit:    e.ResultSHA, ResultTreeDigest: e.ResultTreeDigest, TaskFingerprint: taskFingerprint,
	}
	state, now, err := a.readState(ctx, e.Repository)
	if err != nil {
		return coordinator.Lease{}, err
	}
	if state.Revoked[e.ActorID] {
		return coordinator.Lease{}, errors.New("GitHub contributor is revoked by the coordinator")
	}
	if record, exists := state.Requests[request.RequestID]; exists {
		if record.Request == nil || *record.Request != request || record.Result.Lease == nil {
			return coordinator.Lease{}, errors.New("coordinator recovery idempotency record conflicts with the saved request")
		}
		return validateRecoveryGrant(state, now, e, taskFingerprint, record.Result.Lease)
	}
	old, ok := state.Reservations[e.TaskID]
	if !ok || !leaseMatches(old, e) || old.RunID != e.RunID || old.ExpiresAt.After(now) ||
		state.Generation[e.TaskID] != e.Generation {
		return coordinator.Lease{}, errors.New("expired reservation is absent, live, revoked, or superseded")
	}
	active, ok := state.Leases[e.TaskID]
	if !ok || !sameCoordinatorLease(active, old) {
		return coordinator.Lease{}, errors.New("expired reservation has no matching lease record")
	}
	for _, published := range state.Published {
		if published.TaskID == e.TaskID || published.RunID == e.RunID {
			return coordinator.Lease{}, errors.New("publication recovery is blocked by an existing coordinator publication")
		}
	}
	issue, err := taskIssue(e.TaskID)
	if err != nil {
		return coordinator.Lease{}, err
	}
	command := fmt.Sprintf("/altruforge recover %s %d %s %s %s %s %s %s %s %s",
		e.LeaseID, e.Generation, e.RunID, e.BaseSHA, e.BaseRef, e.PolicyDigest,
		e.ResultSHA, e.ResultTreeDigest, taskFingerprint, requestToken)
	_, err = a.findOrCreateCommand(ctx, e.Repository, issue, e.ActorLogin, command)
	if err != nil {
		return coordinator.Lease{}, fmt.Errorf("request fresh publication authority: %w", err)
	}
	timeout := a.WaitTimeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	interval := a.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		current, currentTime, readErr := a.readState(waitCtx, e.Repository)
		if readErr == nil {
			if current.Revoked[e.ActorID] {
				return coordinator.Lease{}, errors.New("GitHub contributor was revoked during publication recovery")
			}
			if record, exists := current.Requests[request.RequestID]; exists {
				if record.Request == nil || *record.Request != request || record.Result.Lease == nil {
					return coordinator.Lease{}, errors.New("coordinator recovery idempotency record conflicts with the saved request")
				}
				return validateRecoveryGrant(current, currentTime, e, taskFingerprint, record.Result.Lease)
			}
		}
		select {
		case <-waitCtx.Done():
			return coordinator.Lease{}, errors.New("publication authority recovery is pending or unavailable; retry the same saved request token")
		case <-ticker.C:
		}
	}
}

func validateRecoveryGrant(state coordinator.State, _ time.Time, e Evidence, taskFingerprint string, granted *coordinator.Lease) (coordinator.Lease, error) {
	if granted == nil {
		return coordinator.Lease{}, errors.New("coordinator recovery request has no grant result")
	}
	active, activeOK := state.Leases[e.TaskID]
	reservation, reservationOK := state.Reservations[e.TaskID]
	binding := granted.Recovery
	if !activeOK || !reservationOK || !sameCoordinatorLease(active, *granted) ||
		!sameCoordinatorLease(reservation, *granted) ||
		state.Generation[e.TaskID] != granted.Generation ||
		granted.Generation != e.Generation+1 ||
		granted.RunID != e.RunID || granted.Holder.GitHubUserID != e.ActorID ||
		granted.BaseSHA != e.BaseSHA || granted.BaseRef != e.BaseRef ||
		granted.PolicyDigest != e.PolicyDigest || binding == nil ||
		binding.PreviousLeaseID != e.LeaseID || binding.PreviousGeneration != e.Generation ||
		binding.ResultCommit != e.ResultSHA || binding.ResultTreeDigest != e.ResultTreeDigest ||
		binding.TaskFingerprint != taskFingerprint {
		return coordinator.Lease{}, errors.New("coordinator recovery grant is stale or does not bind the exact candidate")
	}
	for _, published := range state.Published {
		if published.TaskID == e.TaskID || published.RunID == e.RunID {
			return coordinator.Lease{}, errors.New("publication appeared while authority recovery was pending")
		}
	}
	// A grant that expired before local adoption is still a real, fenced
	// generation. Return it only while it remains the exact coordinator
	// reservation so the client can durably adopt that history and explicitly
	// request the next generation. The caller must not issue consent unless a
	// separate live Authorize check succeeds.
	return *granted, nil
}

func sameCoordinatorLease(a, b coordinator.Lease) bool {
	if a.SchemaVersion != b.SchemaVersion || a.LeaseID != b.LeaseID || a.TaskID != b.TaskID ||
		a.RunID != b.RunID || a.Holder != b.Holder || a.Generation != b.Generation ||
		!a.IssuedAt.Equal(b.IssuedAt) || !a.ExpiresAt.Equal(b.ExpiresAt) ||
		a.BaseSHA != b.BaseSHA || a.BaseRef != b.BaseRef ||
		a.PolicyDigest != b.PolicyDigest || a.StateCommit != b.StateCommit {
		return false
	}
	if a.Recovery == nil || b.Recovery == nil {
		return a.Recovery == nil && b.Recovery == nil
	}
	return *a.Recovery == *b.Recovery
}

func (a GitHubAuthority) RecordPublished(ctx context.Context, e Evidence, pr PullRequest) error {
	if err := checkPR(pr, e); err != nil {
		return err
	}
	if err := a.verifyActor(ctx, e); err != nil {
		return err
	}
	if err := a.verifyTarget(ctx, e); err != nil {
		return err
	}
	state, now, err := a.readState(ctx, e.Repository)
	if err != nil {
		return err
	}
	if state.Revoked[e.ActorID] {
		return errors.New("GitHub contributor is revoked by the coordinator")
	}
	if published, ok := state.Published[pr.Number]; ok {
		if publishedMatches(published, e, pr) {
			return nil
		}
		return errors.New("pull request is already registered to another publication")
	}
	lease, ok := state.Leases[e.TaskID]
	if !ok || !leaseMatches(lease, e) || !lease.ExpiresAt.After(now) {
		return errors.New("current coordinator lease generation is stale or expired")
	}
	issue, err := taskIssue(e.TaskID)
	if err != nil {
		return err
	}
	command := fmt.Sprintf("/altruforge publish %s %d %d %s", e.LeaseID, e.Generation, pr.Number, e.ResultSHA)
	comment, err := a.findOrCreateCommand(ctx, e.Repository, issue, e.ActorLogin, command)
	if err != nil {
		return err
	}
	return a.waitForRegistration(ctx, e, pr, issue, comment.ID)
}

func (a GitHubAuthority) verifyActor(ctx context.Context, e Evidence) error {
	resp, err := a.request(ctx, http.MethodGet, a.apiURL()+"/user", nil)
	if err != nil {
		return errors.New("cannot verify active GitHub CLI account")
	}
	var user struct {
		Login string `json:"login"`
		ID    int64  `json:"id"`
	}
	if err = decodeAPI(resp, &user); err != nil || user.ID != e.ActorID || !strings.EqualFold(user.Login, e.ActorLogin) {
		return errors.New("active GitHub CLI account does not match the selected lease holder")
	}
	return nil
}

// BaseIsAncestor confirms that a historical candidate base remains in the
// current default-branch history without rebasing or changing candidate data.
func (a GitHubAuthority) BaseIsAncestor(ctx context.Context, repo, ancestor, head string) error {
	if !repoPattern.MatchString(repo) || !shaPattern.MatchString(ancestor) || !shaPattern.MatchString(head) {
		return errors.New("base ancestry query has invalid repository or commit identity")
	}
	if ancestor == head {
		return nil
	}
	target := a.endpoint(repo, "/compare/"+url.PathEscape(ancestor+"..."+head))
	resp, err := a.request(ctx, http.MethodGet, target, nil)
	if err != nil {
		return errors.New("cannot establish candidate-base ancestry")
	}
	var comparison struct {
		Status     string `json:"status"`
		BaseCommit struct {
			SHA string `json:"sha"`
		} `json:"base_commit"`
		MergeBaseCommit struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	if err = decodeAPI(resp, &comparison); err != nil ||
		comparison.BaseCommit.SHA != ancestor ||
		comparison.MergeBaseCommit.SHA != ancestor ||
		(comparison.Status != "ahead" && comparison.Status != "identical") {
		return errors.New("current project base does not descend from the immutable candidate base")
	}
	// GitHub's compare response does not include a top-level head_commit. The
	// `commits` array may be truncated/paginated, so verify the requested target
	// SHA independently through the immutable commit endpoint instead of
	// inferring it from the last item in that array.
	resp, err = a.request(ctx, http.MethodGet, a.endpoint(repo, "/commits/"+url.PathEscape(head)), nil)
	if err != nil {
		return errors.New("cannot establish the exact current project head commit")
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err = decodeAPI(resp, &commit); err != nil || commit.SHA != head {
		return errors.New("GitHub commit lookup did not match the requested current project head")
	}
	return nil
}

func (a GitHubAuthority) verifyFork(ctx context.Context, e Evidence) error {
	resp, err := a.request(ctx, http.MethodGet, a.endpoint(e.Fork, ""), nil)
	if err != nil {
		return errors.New("cannot verify contributor fork identity")
	}
	var fork struct {
		FullName string `json:"full_name"`
		Fork     bool   `json:"fork"`
		Owner    struct {
			Login string `json:"login"`
			ID    int64  `json:"id"`
		} `json:"owner"`
		Parent struct {
			FullName string `json:"full_name"`
		} `json:"parent"`
	}
	if err = decodeAPI(resp, &fork); err != nil ||
		!fork.Fork || !strings.EqualFold(fork.FullName, e.Fork) ||
		!strings.EqualFold(fork.Owner.Login, e.ActorLogin) || fork.Owner.ID != e.ActorID ||
		!strings.EqualFold(fork.Parent.FullName, e.Repository) {
		return errors.New("configured contributor repository is not the authenticated account's fork of the selected upstream")
	}
	return nil
}

func (a GitHubAuthority) verifyTarget(ctx context.Context, e Evidence) error {
	switch e.Target {
	case "", "fork":
		// Preserve the contributor-fork identity and parent checks unchanged.
		return a.verifyFork(ctx, e)
	case "owner":
		return a.verifyOwner(ctx, e)
	default:
		return errors.New("publication target mode is unsupported by GitHub authority")
	}
}

func (a GitHubAuthority) verifyOwner(ctx context.Context, e Evidence) error {
	if e.TargetOwnerID < 1 || e.TargetOwnerID != e.ActorID ||
		!strings.EqualFold(e.Fork, e.Repository) ||
		!strings.EqualFold(strings.SplitN(e.Repository, "/", 2)[0], e.ActorLogin) ||
		!validBranchPrefix(e.BranchPrefix) {
		return errors.New("owner publication identity or branch policy is invalid")
	}
	resp, err := a.request(ctx, http.MethodGet, a.endpoint(e.Repository, ""), nil)
	if err != nil {
		return errors.New("cannot verify owner publication repository")
	}
	var repo struct {
		FullName   string `json:"full_name"`
		Visibility string `json:"visibility"`
		Owner      struct {
			Login string `json:"login"`
			ID    int64  `json:"id"`
		} `json:"owner"`
		Permissions struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	if err = decodeAPI(resp, &repo); err != nil ||
		!strings.EqualFold(repo.FullName, e.Repository) || repo.Visibility != "public" ||
		repo.Owner.ID != e.ActorID || repo.Owner.ID != e.TargetOwnerID ||
		!strings.EqualFold(repo.Owner.Login, e.ActorLogin) || !repo.Permissions.Push {
		return errors.New("configured owner target is not the authenticated account's public repository with push permission")
	}
	return nil
}

func leaseMatches(l coordinator.Lease, e Evidence) bool {
	matches := l.LeaseID == e.LeaseID && l.TaskID == e.TaskID && l.RunID == e.RunID &&
		l.Generation == e.Generation && l.Holder.GitHubUserID == e.ActorID &&
		strings.EqualFold(l.Holder.GitHubLogin, e.ActorLogin) && l.BaseSHA == e.BaseSHA &&
		l.BaseRef == e.BaseRef && l.PolicyDigest == e.PolicyDigest
	if !matches {
		return false
	}
	if l.Recovery != nil {
		return l.Recovery.ResultCommit == e.ResultSHA && l.Recovery.ResultTreeDigest == e.ResultTreeDigest
	}
	return true
}

func matchingPublished(s coordinator.State, e Evidence) (coordinator.PullRequest, bool) {
	for _, pr := range s.Published {
		if pr.TaskID == e.TaskID && pr.RunID == e.RunID && pr.LeaseID == e.LeaseID &&
			pr.Generation == e.Generation && pr.HolderUserID == e.ActorID &&
			pr.BaseSHA == e.BaseSHA && pr.BaseRef == e.BaseRef &&
			pr.PolicyDigest == e.PolicyDigest && pr.ResultCommit == e.ResultSHA {
			return pr, true
		}
	}
	return coordinator.PullRequest{}, false
}

func publishedMatches(p coordinator.PullRequest, e Evidence, pr PullRequest) bool {
	return p.Number == pr.Number && p.TaskID == e.TaskID && p.RunID == e.RunID &&
		p.LeaseID == e.LeaseID && p.Generation == e.Generation &&
		p.HolderUserID == e.ActorID && p.BaseSHA == e.BaseSHA &&
		p.BaseRef == e.BaseRef && p.PolicyDigest == e.PolicyDigest &&
		p.ResultCommit == e.ResultSHA
}

func taskIssue(taskID string) (int, error) {
	parts := strings.SplitN(taskID, "#", 2)
	if len(parts) != 2 {
		return 0, errors.New("invalid GitHub task issue identity")
	}
	n, err := strconv.Atoi(parts[1])
	if err != nil || n < 1 {
		return 0, errors.New("invalid GitHub task issue number")
	}
	return n, nil
}

type issueComment struct {
	ID   int64  `json:"id"`
	Body string `json:"body"`
	User struct {
		Login string `json:"login"`
		Type  string `json:"type"`
	} `json:"user"`
}

func (a GitHubAuthority) issueComments(ctx context.Context, repo string, issue int) ([]issueComment, error) {
	var found []issueComment
	for page := 1; page <= 10; page++ {
		query := url.Values{"per_page": {"100"}, "page": {strconv.Itoa(page)}}
		resp, err := a.request(ctx, http.MethodGet,
			a.endpoint(repo, "/issues/"+strconv.Itoa(issue)+"/comments")+"?"+query.Encode(), nil)
		if err != nil {
			return nil, errors.New("cannot inspect issue comments for publication request")
		}
		var current []issueComment
		if err = decodeAPI(resp, &current); err != nil {
			return nil, err
		}
		found = append(found, current...)
		if len(current) < 100 {
			return found, nil
		}
	}
	return nil, errors.New("issue-comment reconciliation exceeded the 1000-comment safety limit")
}

func (a GitHubAuthority) findOrCreateCommand(ctx context.Context, repo string, issue int, actor, command string) (issueComment, error) {
	find := func() (issueComment, bool, error) {
		comments, err := a.issueComments(ctx, repo, issue)
		if err != nil {
			return issueComment{}, false, err
		}
		var match *issueComment
		for i := range comments {
			if comments[i].User.Login == actor && strings.TrimSpace(comments[i].Body) == command {
				if match != nil {
					return issueComment{}, false, errors.New("multiple identical publish commands exist; refusing ambiguous coordinator request")
				}
				match = &comments[i]
			}
		}
		if match == nil {
			return issueComment{}, false, nil
		}
		return *match, true, nil
	}
	if prior, ok, err := find(); err != nil {
		return issueComment{}, err
	} else if ok {
		return prior, nil
	}
	target := a.endpoint(repo, "/issues/"+strconv.Itoa(issue)+"/comments")
	resp, postErr := a.request(ctx, http.MethodPost, target, map[string]string{"body": command})
	if postErr == nil {
		var created issueComment
		if decodeAPI(resp, &created) == nil && created.ID > 0 {
			return created, nil
		}
	} else if resp != nil {
		resp.Body.Close()
	}
	// POST may have succeeded while its response was lost. Reconcile the exact
	// author/body pair before permitting another request to be created.
	if prior, ok, findErr := find(); findErr == nil && ok {
		return prior, nil
	}
	return issueComment{}, errors.New("publish coordinator request outcome is ambiguous; retry the same run to reconcile")
}

func (a GitHubAuthority) waitForRegistration(ctx context.Context, e Evidence, pr PullRequest, issue int, commentID int64) error {
	timeout := a.WaitTimeout
	if timeout <= 0 {
		timeout = 90 * time.Second
	}
	interval := a.PollInterval
	if interval <= 0 {
		interval = 2 * time.Second
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	marker := fmt.Sprintf("<!-- altruforge-request:comment-%d -->", commentID)
	for {
		state, _, err := a.readState(waitCtx, e.Repository)
		if err == nil {
			if record, ok := state.Published[pr.Number]; ok {
				if publishedMatches(record, e, pr) {
					return nil
				}
				return errors.New("coordinator registered the pull request to a different result")
			}
			if state.Revoked[e.ActorID] {
				return errors.New("GitHub contributor was revoked during publication")
			}
			if lease, ok := state.Leases[e.TaskID]; ok && !leaseMatches(lease, e) {
				return errors.New("coordinator lease generation changed during publication")
			}
		}
		comments, commentErr := a.issueComments(waitCtx, e.Repository, issue)
		if commentErr == nil {
			for _, comment := range comments {
				if comment.User.Type == "Bot" && strings.HasPrefix(comment.Body, marker+"\n") {
					if !strings.Contains(comment.Body, fmt.Sprintf("https://github.com/%s/pull/%d", e.Repository, pr.Number)) {
						return errors.New("coordinator response did not confirm the requested Draft PR")
					}
				}
			}
		}
		select {
		case <-waitCtx.Done():
			return errors.New("timed out waiting for authoritative coordinator publication; retry to reconcile")
		case <-ticker.C:
		}
	}
}
