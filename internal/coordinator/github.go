package coordinator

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
	"strings"
	"time"

	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
)

const StateBranch = "altruforge/leases"
const StatePath = ".altruforge/lease-state.json"

// GitHubBackend stores coordinator state as a single file on a dedicated branch.
// It relies on GitHub's non-forced ref update as the cross-run compare-and-swap.
type GitHubBackend struct {
	Owner      string
	Repository string
	Token      string
	APIURL     string
	Branch     string
	Client     *http.Client
}

type refResponse struct {
	Object struct {
		SHA string `json:"sha"`
	} `json:"object"`
}
type commitResponse struct {
	Tree struct {
		SHA string `json:"sha"`
	} `json:"tree"`
}
type contentResponse struct {
	Content  string `json:"content"`
	Encoding string `json:"encoding"`
}

func (b *GitHubBackend) defaults() error {
	if b.Owner == "" || b.Repository == "" {
		return errors.New("GitHub owner and repository are required")
	}
	if b.APIURL == "" {
		b.APIURL = "https://api.github.com"
	}
	if b.Branch == "" {
		b.Branch = StateBranch
	}
	if b.Client == nil {
		if b.Token == "" {
			b.Client = forgegithub.APIClient(nil)
			b.Client.Timeout = 20 * time.Second
		} else {
			b.Client = &http.Client{Timeout: 20 * time.Second}
		}
	}
	return nil
}

func (b *GitHubBackend) endpoint(path string, query url.Values) string {
	base := strings.TrimRight(b.APIURL, "/")
	u := base + "/repos/" + url.PathEscape(b.Owner) + "/" + url.PathEscape(b.Repository) + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

func (b *GitHubBackend) request(ctx context.Context, method, target string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if b.Token != "" {
		req.Header.Set("Authorization", "Bearer "+b.Token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return b.Client.Do(req)
}

func decodeResponse(resp *http.Response, target any) error {
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("GitHub API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	if target == nil {
		_, err := io.Copy(io.Discard, resp.Body)
		return err
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(target); err != nil {
		return fmt.Errorf("decode GitHub API response: %w", err)
	}
	return nil
}

func (b *GitHubBackend) Read(ctx context.Context) (State, string, time.Time, error) {
	if err := b.defaults(); err != nil {
		return State{}, "", time.Time{}, err
	}
	branch := url.PathEscape(b.Branch)
	refURL := b.endpoint("/git/ref/heads/"+branch, nil)
	resp, err := b.request(ctx, http.MethodGet, refURL, nil)
	if err != nil {
		return State{}, "", time.Time{}, err
	}
	date, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		resp.Body.Close()
		return State{}, "", time.Time{}, errors.New("GitHub response omitted a valid server Date; refusing local-clock lease authority")
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return emptyState(), "", date.UTC(), nil
	}
	var ref refResponse
	if err = decodeResponse(resp, &ref); err != nil {
		return State{}, "", time.Time{}, err
	}
	if !shaPattern.MatchString(ref.Object.SHA) {
		return State{}, "", time.Time{}, errors.New("GitHub lease ref returned an invalid commit ID")
	}
	commitURL := b.endpoint("/git/commits/"+url.PathEscape(ref.Object.SHA), nil)
	resp, err = b.request(ctx, http.MethodGet, commitURL, nil)
	if err != nil {
		return State{}, "", time.Time{}, err
	}
	var commit commitResponse
	if err = decodeResponse(resp, &commit); err != nil {
		return State{}, "", time.Time{}, err
	}
	if !shaPattern.MatchString(commit.Tree.SHA) {
		return State{}, "", time.Time{}, errors.New("GitHub lease commit returned an invalid tree ID")
	}
	query := url.Values{"ref": {ref.Object.SHA}}
	contentURL := b.endpoint("/contents/"+StatePath, query)
	resp, err = b.request(ctx, http.MethodGet, contentURL, nil)
	if err != nil {
		return State{}, "", time.Time{}, err
	}
	var content contentResponse
	if err = decodeResponse(resp, &content); err != nil {
		return State{}, "", time.Time{}, err
	}
	if content.Encoding != "base64" {
		return State{}, "", time.Time{}, errors.New("lease state content is not base64 encoded")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(content.Content, "\n", ""))
	if err != nil {
		return State{}, "", time.Time{}, fmt.Errorf("decode lease state: %w", err)
	}
	var state State
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&state); err != nil {
		return State{}, "", time.Time{}, fmt.Errorf("parse lease state at %s: %w", ref.Object.SHA, err)
	}
	if err = decoder.Decode(new(any)); err != io.EOF {
		return State{}, "", time.Time{}, errors.New("lease state contains trailing JSON data")
	}
	if err = state.validate(); err != nil {
		return State{}, "", time.Time{}, fmt.Errorf("invalid lease state at %s: %w", ref.Object.SHA, err)
	}
	return state, ref.Object.SHA, date.UTC(), nil
}

func (b *GitHubBackend) EnsureStateBranch(ctx context.Context) error {
	refPath := "/git/ref/heads/" + url.PathEscape(b.Branch)
	resp, err := b.request(ctx, http.MethodGet, b.endpoint(refPath, nil), nil)
	if err != nil {
		return err
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		resp.Body.Close()
		return nil
	}
	if resp.StatusCode != http.StatusNotFound {
		return decodeResponse(resp, nil)
	}
	resp.Body.Close()
	resp, err = b.request(ctx, http.MethodGet, b.endpoint("", nil), nil)
	if err != nil {
		return err
	}
	var repository struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err = decodeResponse(resp, &repository); err != nil {
		return err
	}
	if repository.DefaultBranch == "" {
		return errors.New("GitHub repository has no default branch")
	}
	resp, err = b.request(ctx, http.MethodGet, b.endpoint("/git/ref/heads/"+url.PathEscape(repository.DefaultBranch), nil), nil)
	if err != nil {
		return err
	}
	var baseRef refResponse
	if err = decodeResponse(resp, &baseRef); err != nil {
		return err
	}
	resp, err = b.request(ctx, http.MethodGet, b.endpoint("/git/commits/"+baseRef.Object.SHA, nil), nil)
	if err != nil {
		return err
	}
	var baseCommit commitResponse
	if err = decodeResponse(resp, &baseCommit); err != nil {
		return err
	}
	raw, err := json.Marshal(emptyState())
	if err != nil {
		return err
	}
	resp, err = b.request(ctx, http.MethodPost, b.endpoint("/git/blobs", nil), map[string]string{"content": string(raw), "encoding": "utf-8"})
	if err != nil {
		return err
	}
	var blob struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &blob); err != nil {
		return err
	}
	resp, err = b.request(ctx, http.MethodPost, b.endpoint("/git/trees", nil), map[string]any{"base_tree": baseCommit.Tree.SHA, "tree": []map[string]any{{"path": StatePath, "mode": "100644", "type": "blob", "sha": blob.SHA}}})
	if err != nil {
		return err
	}
	var tree struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &tree); err != nil {
		return err
	}
	resp, err = b.request(ctx, http.MethodPost, b.endpoint("/git/commits", nil), map[string]any{"message": "altruforge: initialize lease state", "tree": tree.SHA, "parents": []string{baseRef.Object.SHA}})
	if err != nil {
		return err
	}
	var commit struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &commit); err != nil {
		return err
	}
	resp, err = b.request(ctx, http.MethodPost, b.endpoint("/git/refs", nil), map[string]string{"ref": "refs/heads/" + b.Branch, "sha": commit.SHA})
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnprocessableEntity || resp.StatusCode == http.StatusConflict {
		resp.Body.Close()
		return nil
	}
	return decodeResponse(resp, nil)
}

func (b *GitHubBackend) HasStateBranch(ctx context.Context) (bool, error) {
	if err := b.defaults(); err != nil {
		return false, err
	}
	resp, err := b.request(ctx, http.MethodGet, b.endpoint("/git/ref/heads/"+url.PathEscape(b.Branch), nil), nil)
	if err != nil {
		return false, err
	}
	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return false, nil
	}
	if err = decodeResponse(resp, nil); err != nil {
		return false, err
	}
	return true, nil
}

func (b *GitHubBackend) CompareAndSwap(ctx context.Context, expected string, state State) (string, error) {
	if err := b.defaults(); err != nil {
		return "", err
	}
	if !shaPattern.MatchString(expected) {
		return "", errors.New("expected lease state revision must be a commit ID")
	}
	if err := state.validate(); err != nil {
		return "", fmt.Errorf("refuse invalid coordinator state: %w", err)
	}
	commitURL := b.endpoint("/git/commits/"+url.PathEscape(expected), nil)
	resp, err := b.request(ctx, http.MethodGet, commitURL, nil)
	if err != nil {
		return "", err
	}
	var parent commitResponse
	if err = decodeResponse(resp, &parent); err != nil {
		return "", err
	}
	content, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	blobURL := b.endpoint("/git/blobs", nil)
	resp, err = b.request(ctx, http.MethodPost, blobURL, map[string]string{"content": string(content), "encoding": "utf-8"})
	if err != nil {
		return "", err
	}
	var blob struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &blob); err != nil {
		return "", err
	}
	if !shaPattern.MatchString(blob.SHA) {
		return "", errors.New("GitHub created an invalid lease-state blob ID")
	}
	treeURL := b.endpoint("/git/trees", nil)
	resp, err = b.request(ctx, http.MethodPost, treeURL, map[string]any{"base_tree": parent.Tree.SHA, "tree": []map[string]any{{"path": StatePath, "mode": "100644", "type": "blob", "sha": blob.SHA}}})
	if err != nil {
		return "", err
	}
	var tree struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &tree); err != nil {
		return "", err
	}
	commitCreateURL := b.endpoint("/git/commits", nil)
	message := "altruforge: update authoritative task leases"
	resp, err = b.request(ctx, http.MethodPost, commitCreateURL, map[string]any{"message": message, "tree": tree.SHA, "parents": []string{expected}})
	if err != nil {
		return "", err
	}
	var created struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &created); err != nil {
		return "", err
	}
	if !shaPattern.MatchString(created.SHA) {
		return "", errors.New("GitHub created an invalid lease-state commit ID")
	}
	refURL := b.endpoint("/git/refs/heads/"+url.PathEscape(b.Branch), nil)
	resp, err = b.request(ctx, http.MethodPatch, refURL, map[string]any{"sha": created.SHA, "force": false})
	if err != nil {
		return "", err
	}
	if resp.StatusCode == http.StatusConflict || resp.StatusCode == http.StatusUnprocessableEntity {
		resp.Body.Close()
		return "", ErrConflict
	}
	if err = decodeResponse(resp, nil); err != nil {
		return "", err
	}
	return created.SHA, nil
}

type issueInfo struct {
	State         string
	IsPullRequest bool
	Labels        map[string]bool
	Title         string
	Body          string
}

func (b *GitHubBackend) issueState(ctx context.Context, number int) (issueInfo, error) {
	if err := b.defaults(); err != nil {
		return issueInfo{}, err
	}
	if number < 1 {
		return issueInfo{}, errors.New("invalid issue number")
	}
	target := b.endpoint("/issues/"+fmt.Sprint(number), nil)
	resp, err := b.request(ctx, http.MethodGet, target, nil)
	if err != nil {
		return issueInfo{}, err
	}
	var response struct {
		State       string          `json:"state"`
		PullRequest json.RawMessage `json:"pull_request"`
		Title       string          `json:"title"`
		Body        string          `json:"body"`
		Labels      []struct {
			Name string `json:"name"`
		} `json:"labels"`
	}
	if err = decodeResponse(resp, &response); err != nil {
		return issueInfo{}, err
	}
	result := issueInfo{State: response.State, IsPullRequest: len(response.PullRequest) > 0 && string(response.PullRequest) != "null", Labels: map[string]bool{}, Title: response.Title, Body: response.Body}
	if len(result.Title) > 1024 || len(result.Body) > 1<<20 {
		return issueInfo{}, errors.New("GitHub issue title or body exceeds the coordinator safety limit")
	}
	for _, label := range response.Labels {
		result.Labels[strings.ToLower(label.Name)] = true
	}
	if result.State != "open" && result.State != "closed" {
		return issueInfo{}, errors.New("GitHub returned an unknown issue state")
	}
	return result, nil
}

func (b *GitHubBackend) comment(ctx context.Context, number int, body string) error {
	if err := b.defaults(); err != nil {
		return err
	}
	target := b.endpoint("/issues/"+fmt.Sprint(number)+"/comments", nil)
	resp, err := b.request(ctx, http.MethodPost, target, map[string]string{"body": body})
	if err != nil {
		return err
	}
	return decodeResponse(resp, nil)
}

func (b *GitHubBackend) replyOnce(ctx context.Context, issue int, requestID, body string) error {
	if err := b.defaults(); err != nil {
		return err
	}
	marker := "<!-- altruforge-request:" + requestID + " -->"
	for page := 1; page <= 10; page++ {
		commentsURL := b.endpoint("/issues/"+fmt.Sprint(issue)+"/comments", url.Values{"per_page": {"100"}, "page": {fmt.Sprint(page)}})
		resp, err := b.request(ctx, http.MethodGet, commentsURL, nil)
		if err != nil {
			return err
		}
		var comments []struct {
			Body string `json:"body"`
			User struct {
				Type string `json:"type"`
			} `json:"user"`
		}
		if err = decodeResponse(resp, &comments); err != nil {
			return err
		}
		for _, comment := range comments {
			// A commenter can predict their own comment ID and forge a marker in
			// their request. Only recognize a coordinator-style bot reply whose
			// marker is the complete first line.
			if comment.User.Type == "Bot" && strings.HasPrefix(comment.Body, marker+"\n") {
				return nil
			}
		}
		if len(comments) < 100 {
			return b.comment(ctx, issue, marker+"\n"+body)
		}
	}
	return errors.New("cannot safely reconcile coordinator reply after 1000 issue comments")
}

func (b *GitHubBackend) maintainer(ctx context.Context, login string) (bool, error) {
	if err := b.defaults(); err != nil {
		return false, err
	}
	target := b.endpoint("/collaborators/"+url.PathEscape(login)+"/permission", nil)
	resp, err := b.request(ctx, http.MethodGet, target, nil)
	if err != nil {
		return false, err
	}
	var access struct {
		Permission string `json:"permission"`
	}
	if err = decodeResponse(resp, &access); err != nil {
		return false, err
	}
	switch access.Permission {
	case "admin", "maintain", "write":
		return true, nil
	default:
		return false, nil
	}
}

func (b *GitHubBackend) openPullRequestForRun(ctx context.Context, runID, taskID, baseSHA, baseBranch string) (int, string, error) {
	if err := b.defaults(); err != nil {
		return 0, "", err
	}
	var foundNumber int
	var foundCommit string
	for page := 1; page <= 10; page++ {
		query := url.Values{"state": {"open"}, "per_page": {"100"}, "page": {fmt.Sprint(page)}}
		resp, err := b.request(ctx, http.MethodGet, b.endpoint("/pulls", query), nil)
		if err != nil {
			return 0, "", err
		}
		var pulls []struct {
			Number int    `json:"number"`
			Body   string `json:"body"`
			Draft  bool   `json:"draft"`
			Head   struct {
				SHA string `json:"sha"`
			} `json:"head"`
			Base struct {
				Ref  string `json:"ref"`
				Repo struct {
					FullName string `json:"full_name"`
				} `json:"repo"`
			} `json:"base"`
		}
		if err = decodeResponse(resp, &pulls); err != nil {
			return 0, "", err
		}
		for _, pull := range pulls {
			if strings.Contains(pull.Body, "<!-- altruforge-run:"+runID+" -->") && strings.Contains(pull.Body, "<!-- altruforge-task:"+taskID+" -->") {
				if foundNumber != 0 {
					return 0, "", errors.New("multiple open pull requests match this lease; refusing to reconcile capacity")
				}
				if err := b.verifyPullRequest(ctx, pull.Number, runID, taskID, pull.Head.SHA, baseSHA, baseBranch); err != nil {
					return 0, "", err
				}
				foundNumber, foundCommit = pull.Number, pull.Head.SHA
			}
		}
		if len(pulls) < 100 {
			return foundNumber, foundCommit, nil
		}
	}
	return 0, "", errors.New("open pull-request reconciliation exceeded 1000 records; refusing to free capacity")
}

func PRMarkers(runID, taskID string) (string, error) {
	if !runIDPattern.MatchString(runID) || !taskIDPattern.MatchString(taskID) {
		return "", errors.New("invalid run or task identity for PR markers")
	}
	return "<!-- altruforge-run:" + runID + " -->\n<!-- altruforge-task:" + taskID + " -->", nil
}

func (b *GitHubBackend) verifyPullRequest(ctx context.Context, number int, runID, taskID, resultCommit, baseSHA, baseBranch string) error {
	if err := b.defaults(); err != nil {
		return err
	}
	if number < 1 || !runIDPattern.MatchString(runID) || !taskIDPattern.MatchString(taskID) || !shaPattern.MatchString(resultCommit) || !shaPattern.MatchString(baseSHA) || !validBaseRef(baseBranch) {
		return errors.New("invalid publication verification identity")
	}
	target := b.endpoint("/pulls/"+fmt.Sprint(number), nil)
	resp, err := b.request(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	var pull struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Draft  bool   `json:"draft"`
		Body   string `json:"body"`
		Head   struct {
			SHA  string `json:"sha"`
			Ref  string `json:"ref"`
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
		Base struct {
			Ref  string `json:"ref"`
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"base"`
	}
	if err = decodeResponse(resp, &pull); err != nil {
		return err
	}
	bodyRunID, bodyTaskID := parsePRMarkers(pull.Body)
	if pull.Number != number || pull.State != "open" || !pull.Draft || bodyRunID != runID || bodyTaskID != taskID || !strings.EqualFold(pull.Base.Repo.FullName, b.Owner+"/"+b.Repository) || pull.Base.Ref != baseBranch || pull.Head.SHA != resultCommit || pull.Head.Ref == "" || pull.Head.Repo.FullName == "" {
		return errors.New("pull request is not an open Draft PR for this lease, base branch, and immutable result commit")
	}
	// Compare immutable commit IDs, not the mutable topic ref. The PR head may
	// move between fetching the PR and fetching the comparison; ancestry must
	// be proven for the exact resultCommit authorized by this request.
	comparePath := "/compare/" + url.PathEscape(baseSHA+"..."+resultCommit)
	resp, err = b.request(ctx, http.MethodGet, b.endpoint(comparePath, nil), nil)
	if err != nil {
		return err
	}
	var comparison struct {
		Status    string `json:"status"`
		MergeBase struct {
			SHA string `json:"sha"`
		} `json:"merge_base_commit"`
	}
	if err = decodeResponse(resp, &comparison); err != nil {
		return err
	}
	if (comparison.Status != "ahead" && comparison.Status != "identical") || comparison.MergeBase.SHA != baseSHA {
		return errors.New("pull request result does not descend from the lease's pinned base commit")
	}
	return nil
}
