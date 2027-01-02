package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
)

// GitHubForge publishes to the explicitly selected, verified fork or narrow
// owner target and uses GitHub CLI authentication. Worker-controlled Git
// remotes/config and the coordinator's privileged credential are excluded.
type GitHubForge struct {
	Runner forgegithub.Runner
	Pusher GitPusher
}

func (g GitHubForge) runner() forgegithub.Runner {
	if g.Runner != nil {
		return g.Runner
	}
	return forgegithub.ExecRunner{}
}

// Find enumerates matching PRs in all lifecycle states and fails closed on
// duplicates or conflicting marker/commit/base metadata.
func (g GitHubForge) Find(ctx context.Context, e Evidence) (PullRequest, bool, error) {
	query := ".[] | {number,url:.html_url,state,merged:.merged,draft,body,head:{sha:.head.sha,ref:.head.ref,repo:.head.repo.full_name},base:{ref:.base.ref,repo:.base.repo.full_name}}"
	forkOwner := strings.SplitN(publicationRepository(e), "/", 2)[0]
	out, err := g.runner().Run(ctx, "gh", "api", "--paginate", "--jq", query,
		"repos/"+e.Repository+"/pulls?state=all&per_page=100&head="+forkOwner+":"+branchFor(e))
	if err != nil {
		return PullRequest{}, false, fmt.Errorf("list matching Draft PR candidates: %w", err)
	}
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	var found *PullRequest
	for {
		var item struct {
			Number int    `json:"number"`
			URL    string `json:"url"`
			State  string `json:"state"`
			Merged bool   `json:"merged"`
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
		if item.State != "open" && item.State != "closed" {
			return PullRequest{}, false, errors.New("matching PR has an unknown lifecycle state")
		}
		if item.Head.SHA != e.ResultSHA || item.Head.Ref != branchFor(e) ||
			!strings.EqualFold(item.Head.Repo, publicationRepository(e)) || !strings.EqualFold(item.Base.Repo, e.Repository) || item.Base.Ref != e.BaseRef {
			return PullRequest{}, false, errors.New("matching PR has conflicting fork, base, draft, or immutable head metadata")
		}
		if item.State == "open" && !item.Draft {
			return PullRequest{}, false, errors.New("matching open PR is not a Draft")
		}
		state := item.State
		if item.Merged {
			state = "merged"
		}
		found = &PullRequest{Number: item.Number, URL: item.URL, Draft: item.Draft, State: state, HeadSHA: item.Head.SHA, Checks: "unknown"}
	}
	if found == nil {
		return PullRequest{}, false, nil
	}
	return *found, true, nil
}

// PublicationBranchState reads the stable target branch without creating or
// updating it. Any existing branch is an effect that must be reconciled before
// authority can be recovered.
func (g GitHubForge) PublicationBranchState(ctx context.Context, e Evidence) (bool, string, error) {
	target := publicationRepository(e)
	if !repoPattern.MatchString(target) || !validBranchPrefix(e.BranchPrefix) {
		return false, "", errors.New("publication branch identity is invalid")
	}
	client := forgegithub.Client{Runner: g.runner()}
	ref := strings.TrimPrefix(branchFor(e), "refs/heads/")
	var exists bool
	var head string
	var err error
	if e.Target == "owner" {
		exists, head, err = client.OwnerBranchState(ctx, target, ref)
	} else {
		exists, head, err = client.BranchRef(ctx, target, ref)
	}
	if err != nil {
		return false, "", fmt.Errorf("cannot safely inspect publication branch: %w", err)
	}
	return exists, head, nil
}

func (g GitHubForge) PushResult(ctx context.Context, e Evidence, branch string) error {
	if branch != branchFor(e) {
		return errors.New("publication branch does not match stable run identity")
	}
	target := publicationRepository(e)
	if !repoPattern.MatchString(target) || !shaPattern.MatchString(e.ResultSHA) {
		return errors.New("publication fork or immutable result identity is invalid")
	}
	client := forgegithub.Client{Runner: g.runner()}
	if e.Target == "owner" {
		if err := g.verifyOwnerIdentity(ctx, e); err != nil {
			return err
		}
	}
	ref := strings.TrimPrefix(branch, "refs/heads/")
	var exists bool
	var currentHead string
	var err error
	if e.Target == "owner" {
		exists, currentHead, err = client.OwnerBranchState(ctx, target, ref)
	} else {
		exists, currentHead, err = client.BranchRef(ctx, target, ref)
	}
	if err != nil {
		return fmt.Errorf("cannot safely reconcile publication branch state: %w", err)
	}
	if exists {
		if currentHead == e.ResultSHA {
			// A prior attempt may have completed the create-only push and crashed
			// before Draft PR creation. Exact result identity makes retry safe.
			return nil
		}
		return errors.New("publication branch collision has a different immutable head")
	}
	if e.Target == "owner" && strings.EqualFold(ref, e.BaseRef) {
		return errors.New("owner publication cannot target the default branch")
	}
	pusher := g.Pusher
	if pusher == nil {
		pusher = ExecGitPusher{}
	}
	return pusher.Push(ctx, e.Workspace, "https://github.com/"+target+".git", e.ResultSHA, branch)
}

func (g GitHubForge) CreateDraft(ctx context.Context, e Evidence, branch, body string) (PullRequest, error) {
	if branch != branchFor(e) {
		return PullRequest{}, errors.New("publication branch does not match stable run identity")
	}
	if e.Target == "owner" {
		if err := g.verifyOwnerIdentity(ctx, e); err != nil {
			return PullRequest{}, err
		}
	}
	var title string
	title = strings.TrimSpace(e.Title)
	if title == "" {
		title = "Altruforge: " + e.TaskID
	}
	forkOwner := strings.SplitN(publicationRepository(e), "/", 2)[0]
	out, err := g.runner().Run(ctx, "gh", "pr", "create", "--repo", e.Repository,
		"--head", forkOwner+":"+branch, "--base", e.BaseRef, "--draft", "--title", title, "--body", body)
	if err != nil {
		return PullRequest{}, err
	}
	link := strings.TrimSpace(string(out))
	pr := PullRequest{URL: link, Draft: true, State: "open", HeadSHA: e.ResultSHA, Checks: "unknown"}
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

func (g GitHubForge) verifyOwnerIdentity(ctx context.Context, e Evidence) error {
	repo, login, id, err := (forgegithub.Client{Runner: g.runner()}).OwnerTarget(ctx, e.Repository, e.BranchPrefix)
	if err != nil {
		return fmt.Errorf("owner publication authorization failed: %w", err)
	}
	if id != e.ActorID || id != e.TargetOwnerID || !strings.EqualFold(login, e.ActorLogin) ||
		!strings.EqualFold(repo.FullName, e.Repository) {
		return errors.New("owner publication identity changed after consent")
	}
	return nil
}
