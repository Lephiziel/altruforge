package task

import (
	"bytes"
	"context"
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

// GitHubCommentClaimer uses the contributor's issue-comment permission to ask
// the trusted workflow coordinator for a lease. It never writes coordinator
// state directly. The state branch is only read to verify the resulting grant.
type GitHubCommentClaimer struct {
	Repository string
	Client     *http.Client
	Backend    *coordinator.GitHubBackend
	PollEvery  time.Duration
	WaitLimit  time.Duration
}

type issueComment struct {
	Body string `json:"body"`
	User struct {
		ID int64 `json:"id"`
	} `json:"user"`
}

func (c GitHubCommentClaimer) Claim(ctx context.Context, request coordinator.Request) (*coordinator.Lease, error) {
	owner, repo, number, err := parseClaimTask(request.TaskID)
	if err != nil || c.Repository != owner+"/"+repo || request.Action != "claim" ||
		request.Holder.GitHubUserID < 1 || request.RunID == "" || request.DurationSeconds < 60 {
		return nil, errors.New("invalid contributor coordinator claim")
	}
	client := c.Client
	if client == nil {
		client = forgegithub.APIClient(nil)
		client.Timeout = 20 * time.Second
	}
	backend := c.Backend
	if backend == nil {
		backend = &coordinator.GitHubBackend{Owner: owner, Repository: repo, Client: client}
	}
	body := fmt.Sprintf("/altruforge claim %s %d", request.RunID, request.DurationSeconds)
	found, err := c.findOwnCommand(ctx, client, owner, repo, number, body, request.Holder.GitHubUserID)
	if err != nil {
		return nil, err
	}
	if !found {
		if err = c.createCommand(ctx, client, owner, repo, number, body); err != nil {
			return nil, err
		}
	}

	interval := c.PollEvery
	if interval <= 0 {
		interval = time.Second
	}
	waitLimit := c.WaitLimit
	if waitLimit <= 0 {
		waitLimit = 3 * time.Minute
	}
	waitCtx, cancel := context.WithTimeout(ctx, waitLimit)
	defer cancel()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		state, _, serverNow, readErr := backend.Read(waitCtx)
		if readErr == nil {
			if lease, ok := state.Leases[request.TaskID]; ok && lease.ExpiresAt.After(serverNow) {
				if lease.RunID != request.RunID || lease.Holder.GitHubUserID != request.Holder.GitHubUserID {
					return nil, coordinator.ErrTaskUnavailable
				}
				if lease.BaseSHA != request.BaseSHA || lease.BaseRef != request.BaseRef ||
					lease.PolicyDigest != request.Policy || lease.TaskID != request.TaskID {
					return nil, errors.New("trusted coordinator grant does not match the pinned task request")
				}
				copy := lease
				return &copy, nil
			}
		} else if waitCtx.Err() == nil {
			return nil, fmt.Errorf("read trusted coordinator grant: %w", readErr)
		}
		select {
		case <-waitCtx.Done():
			return nil, fmt.Errorf("await trusted coordinator claim result: %w", waitCtx.Err())
		case <-ticker.C:
		}
	}
}

func parseClaimTask(taskID string) (owner, repo string, number int, err error) {
	if !strings.HasPrefix(taskID, "github:") {
		return "", "", 0, errors.New("unsupported task source")
	}
	parts := strings.SplitN(strings.TrimPrefix(taskID, "github:"), "#", 2)
	if len(parts) != 2 || !repositoryPattern.MatchString(parts[0]) {
		return "", "", 0, errors.New("invalid GitHub task identity")
	}
	n, parseErr := strconv.Atoi(parts[1])
	if parseErr != nil || n < 1 {
		return "", "", 0, errors.New("invalid GitHub issue number")
	}
	repoParts := strings.SplitN(parts[0], "/", 2)
	return repoParts[0], repoParts[1], n, nil
}

func issueCommentsURL(owner, repo string, number, page int) string {
	return fmt.Sprintf("https://api.github.com/repos/%s/%s/issues/%d/comments?per_page=100&page=%d",
		url.PathEscape(owner), url.PathEscape(repo), number, page)
}

func (c GitHubCommentClaimer) findOwnCommand(ctx context.Context, client *http.Client, owner, repo string, number int, body string, actorID int64) (bool, error) {
	for page := 1; page <= 100; page++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, issueCommentsURL(owner, repo, number, page), nil)
		if err != nil {
			return false, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return false, errors.New("cannot inspect prior coordinator claim comments")
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			resp.Body.Close()
			return false, fmt.Errorf("GitHub issue-comment lookup returned HTTP %d", resp.StatusCode)
		}
		var comments []issueComment
		decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&comments)
		resp.Body.Close()
		if decodeErr != nil {
			return false, errors.New("GitHub returned malformed issue comments")
		}
		for _, comment := range comments {
			if comment.User.ID == actorID && comment.Body == body {
				return true, nil
			}
		}
		if len(comments) < 100 {
			return false, nil
		}
	}
	return false, errors.New("issue-comment history exceeded the bounded idempotency search")
}

func (GitHubCommentClaimer) createCommand(ctx context.Context, client *http.Client, owner, repo string, number int, body string) error {
	raw, err := json.Marshal(map[string]string{"body": body})
	if err != nil {
		return err
	}
	target := fmt.Sprintf("https://api.github.com/repos/%s/%s/issues/%d/comments",
		url.PathEscape(owner), url.PathEscape(repo), number)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("cannot submit contributor-authorized coordinator claim")
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("GitHub rejected the coordinator claim comment with HTTP %d", resp.StatusCode)
	}
	return nil
}
