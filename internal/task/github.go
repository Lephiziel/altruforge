package task

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
)

const maxDiscoveryOutput = 16 << 20

type CommandRunner interface {
	Run(context.Context, string, ...string) ([]byte, error)
}

// GitHubSource reads public issue and PR metadata through the user's supported
// GitHub CLI authentication. Issue bodies are returned as data, never executed.
type GitHubSource struct {
	Repository string
	Runner     CommandRunner
}

func (s GitHubSource) runner() CommandRunner {
	if s.Runner != nil {
		return s.Runner
	}
	return forgegithub.ExecRunner{}
}

func (s GitHubSource) endpoint(resource string) (string, error) {
	if !repositoryPattern.MatchString(s.Repository) {
		return "", errors.New("repository must be owner/name")
	}
	return "repos/" + s.Repository + "/" + resource, nil
}

func (s GitHubSource) ListIssues(ctx context.Context) ([]Candidate, error) {
	endpoint, err := s.endpoint("issues?state=all&per_page=100&sort=created&direction=asc")
	if err != nil {
		return nil, err
	}
	query := `.[] | select(has("pull_request") | not) | {number, state, title, body, labels: [.labels[].name], created_at}`
	output, err := s.runner().Run(ctx, "gh", "api", "--paginate", "--jq", query, endpoint)
	if err != nil {
		return nil, fmt.Errorf("GitHub issue discovery failed: %w", err)
	}
	if len(output) > maxDiscoveryOutput {
		return nil, errors.New("GitHub issue discovery exceeded the 16 MiB response limit")
	}
	var candidates []Candidate
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var item struct {
			Number    int      `json:"number"`
			State     string   `json:"state"`
			Title     string   `json:"title"`
			Body      string   `json:"body"`
			Labels    []string `json:"labels"`
			CreatedAt string   `json:"created_at"`
		}
		if err = decoder.Decode(&item); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("parse GitHub issue result: %w", err)
		}
		if item.Number < 1 || item.State != "open" && item.State != "closed" || len(item.Title) > 1024 || len(item.Body) > 1<<20 || len(item.Labels) > 100 {
			return nil, fmt.Errorf("GitHub returned invalid or oversized issue #%d", item.Number)
		}
		created, parseErr := time.Parse(time.RFC3339, item.CreatedAt)
		if parseErr != nil {
			return nil, fmt.Errorf("GitHub issue #%d has invalid created_at: %w", item.Number, parseErr)
		}
		candidates = append(candidates, Candidate{Number: item.Number, State: item.State, Title: item.Title, Body: item.Body, Labels: item.Labels, Created: created.UTC()})
		if len(candidates) > 10000 {
			return nil, errors.New("GitHub issue discovery exceeded the 10000 issue safety limit")
		}
	}
	return candidates, nil
}

func (s GitHubSource) OpenHarnessPRTasks(ctx context.Context) (map[string]bool, error) {
	endpoint, err := s.endpoint("pulls?state=open&per_page=100")
	if err != nil {
		return nil, err
	}
	query := `.[] | {body}`
	output, err := s.runner().Run(ctx, "gh", "api", "--paginate", "--jq", query, endpoint)
	if err != nil {
		return nil, fmt.Errorf("GitHub pull-request discovery failed: %w", err)
	}
	if len(output) > maxDiscoveryOutput {
		return nil, errors.New("GitHub pull-request discovery exceeded the 16 MiB response limit")
	}
	tasks := map[string]bool{}
	decoder := json.NewDecoder(bytes.NewReader(output))
	for {
		var pull struct {
			Body string `json:"body"`
		}
		if err = decoder.Decode(&pull); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("parse GitHub pull-request result: %w", err)
		}
		if len(pull.Body) > 1<<20 {
			return nil, errors.New("GitHub returned an oversized pull-request body")
		}
		runID, runOK := uniqueMarker(harnessRunMarker.FindAllStringSubmatch(pull.Body, -1))
		taskID, taskOK := uniqueMarker(harnessTaskMarker.FindAllStringSubmatch(pull.Body, -1))
		if runOK && runID != "" && taskOK && taskID != "" {
			tasks[taskID] = true
		}
	}
	return tasks, nil
}

func uniqueMarker(matches [][]string) (string, bool) {
	if len(matches) == 0 {
		return "", false
	}
	value := matches[0][1]
	for _, match := range matches[1:] {
		if match[1] != value {
			return "", false
		}
	}
	return value, true
}
