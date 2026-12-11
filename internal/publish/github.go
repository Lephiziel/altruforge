package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
	"github.com/Lephiziel/altruforge/internal/workspace"
)

// GitHubForge publishes only through the user's configured contributor remote
// and GitHub CLI authentication. The coordinator's privileged credential is
// deliberately not part of this adapter.
type GitHubForge struct {
	Runner forgegithub.Runner
	Git    workspace.GitRunner
}

func (g GitHubForge) runner() forgegithub.Runner {
	if g.Runner != nil {
		return g.Runner
	}
	return forgegithub.ExecRunner{}
}

func (g GitHubForge) git() workspace.GitRunner {
	if g.Git != nil {
		return g.Git
	}
	return forgegithub.ExecRunner{}
}

func branchFor(e Evidence) string { return "altruforge/" + e.RunID }

// Find enumerates matching open PRs and fails closed on duplicates or any
// conflicting marker/commit/base metadata.
func (g GitHubForge) Find(ctx context.Context, e Evidence) (PullRequest, bool, error) {
	query := ".[] | {number,url:.html_url,draft,body,head:{sha:.head.sha,ref:.head.ref,repo:.head.repo.full_name},base:{ref:.base.ref,repo:.base.repo.full_name}}"
	forkOwner := strings.SplitN(e.Fork, "/", 2)[0]
	out, err := g.runner().Run(ctx, "gh", "api", "--paginate", "--jq", query,
		"repos/"+e.Repository+"/pulls?state=open&per_page=100&head="+forkOwner+":"+branchFor(e))
	if err != nil {
		return PullRequest{}, false, fmt.Errorf("list open Draft PR candidates: %w", err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	var found *PullRequest
	for {
		var item struct {
			Number int    `json:"number"`
			URL    string `json:"url"`
			Draft  bool   `json:"draft"`
			Body   string `json:"body"`
			Head   struct {
				SHA  string `json:"sha"`
				Ref  string `json:"ref"`
				Repo string `json:"repo"`
			} `json:"head"`
			Base struct {
				Ref  string `json:"ref"`
				Repo string `json:"repo"`
			} `json:"base"`
		}
		if err = decoder.Decode(&item); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return PullRequest{}, false, fmt.Errorf("parse GitHub pull-request candidates: %w", err)
		}
		if item.Number < 1 {
			return PullRequest{}, false, errors.New("GitHub returned invalid pull-request identity")
		}
		runMarker := "<!-- altruforge-run:" + e.RunID + " -->"
		taskMarker := "<!-- altruforge-task:" + e.TaskID + " -->"
		if !strings.Contains(item.Body, runMarker) || !strings.Contains(item.Body, taskMarker) {
			continue
		}
		if found != nil {
			return PullRequest{}, false, errors.New("multiple open pull requests match stable run/task markers")
		}
		if !item.Draft || item.Head.SHA != e.ResultSHA || item.Head.Ref != branchFor(e) ||
			!strings.EqualFold(item.Head.Repo, e.Fork) || !strings.EqualFold(item.Base.Repo, e.Repository) || item.Base.Ref != e.BaseRef {
			return PullRequest{}, false, errors.New("matching PR has conflicting fork, base, draft, or immutable head metadata")
		}
		found = &PullRequest{Number: item.Number, URL: item.URL, Draft: item.Draft, HeadSHA: item.Head.SHA, Checks: "unknown"}
	}
	if found == nil {
		return PullRequest{}, false, nil
	}
	return *found, true, nil
}

func (g GitHubForge) PushResult(ctx context.Context, e Evidence, branch string) error {
	if branch != branchFor(e) {
		return errors.New("publication branch does not match stable run identity")
	}
	// Never execute a workspace-controlled pre-push hook on the contributor's
	// host. The private empty directory is scoped to this one Git invocation.
	hooksDir, err := os.MkdirTemp("", "altruforge-publish-hooks-")
	if err != nil {
		return errors.New("cannot establish a hook-free Git push")
	}
	defer os.Remove(hooksDir)
	if _, err := g.git().Run(ctx, "git", "-c", "core.hooksPath="+hooksDir, "-C", e.Workspace, "push", "--porcelain", "contributor",
		e.ResultSHA+":refs/heads/"+branch); err != nil {
		return fmt.Errorf("push immutable result commit: %w", err)
	}
	return nil
}

func (g GitHubForge) CreateDraft(ctx context.Context, e Evidence, branch, body string) (PullRequest, error) {
	if branch != branchFor(e) {
		return PullRequest{}, errors.New("publication branch does not match stable run identity")
	}
	var title string
	title = strings.TrimSpace(e.Title)
	if title == "" {
		title = "Altruforge: " + e.TaskID
	}
	forkOwner := strings.SplitN(e.Fork, "/", 2)[0]
	out, err := g.runner().Run(ctx, "gh", "pr", "create", "--repo", e.Repository,
		"--head", forkOwner+":"+branch, "--base", e.BaseRef, "--draft", "--title", title, "--body", body)
	if err != nil {
		return PullRequest{}, err
	}
	link := strings.TrimSpace(string(out))
	pr := PullRequest{URL: link, Draft: true, HeadSHA: e.ResultSHA, Checks: "unknown"}
	// gh pr create prints the canonical URL. Number is derived only after
	// validating its expected repository/path shape.
	prefix := "https://github.com/" + e.Repository + "/pull/"
	if !strings.HasPrefix(link, prefix) {
		return PullRequest{}, errors.New("GitHub CLI returned a PR URL outside the configured repository")
	}
	var number int
	if _, err := fmt.Sscanf(strings.TrimPrefix(link, prefix), "%d", &number); err != nil || number < 1 {
		return PullRequest{}, errors.New("GitHub CLI returned an invalid Draft PR URL")
	}
	pr.Number = number
	return pr, nil
}
