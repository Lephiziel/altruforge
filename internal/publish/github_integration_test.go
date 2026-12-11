package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/verify"
)

// TestGitHubPublicationIntegration performs real writes only when explicitly
// enabled. It requires an opted-in disposable repository, a current lease, and
// a pre-pushed immutable test commit on the deterministic contributor branch.
func TestGitHubPublicationIntegration(t *testing.T) {
	if os.Getenv("ALTRUFORGE_PUBLISH_LIVE") != "1" {
		t.Skip("set ALTRUFORGE_PUBLISH_LIVE=1 to run the dedicated GitHub publication integration")
	}
	repository := os.Getenv("ALTRUFORGE_PUBLISH_TEST_REPOSITORY")
	runID := os.Getenv("ALTRUFORGE_PUBLISH_TEST_RUN_ID")
	taskID := os.Getenv("ALTRUFORGE_PUBLISH_TEST_TASK_ID")
	if repository == "" || runID == "" || taskID == "" {
		t.Fatal("live publication test requires repository, run ID, and task ID environment variables")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()

	authority := GitHubAuthority{WaitTimeout: 4 * time.Minute, PollInterval: 2 * time.Second}
	token, err := authority.token(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state, _, err := authority.readState(ctx, token, repository)
	if err != nil {
		t.Fatal(err)
	}
	lease, ok := state.Leases[taskID]
	if !ok {
		t.Fatalf("no current lease for %s", taskID)
	}
	for _, published := range state.Published {
		if published.RunID == runID && published.TaskID == taskID {
			t.Fatal("this run is already published; use a fresh task/lease for the lost-response scenario")
		}
	}

	fork := lease.Holder.GitHubLogin + "/" + repository[strings.LastIndex(repository, "/")+1:]
	branch := "altruforge/" + runID
	temp := t.TempDir()
	workspacePath := filepath.Join(temp, "workspace")
	git := forgegithub.ExecRunner{}
	forkURL := "https://github.com/" + fork + ".git"
	if _, err = git.Run(ctx, "git", "clone", "--branch", branch, "--single-branch", "--", forkURL, workspacePath); err != nil {
		t.Fatalf("clone contributor fixture branch: %v", err)
	}
	if _, err = git.Run(ctx, "git", "-C", workspacePath, "remote", "add", "contributor", forkURL); err != nil {
		t.Fatalf("configure contributor fork remote: %v", err)
	}
	head, err := git.Run(ctx, "git", "-C", workspacePath, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	resultSHA := strings.TrimSpace(string(head))
	snapshot, err := (verify.GitWorkspace{Dir: workspacePath, Base: lease.BaseSHA}).Snapshot(ctx)
	if err != nil {
		t.Fatalf("derive immutable result identity: %v", err)
	}
	if snapshot.CandidateSHA != resultSHA || len(snapshot.Paths) != 1 || snapshot.Paths[0] != "README.md" {
		t.Fatalf("fixture commit is not the expected immutable README-only patch: head=%s snapshot=%+v", resultSHA, snapshot)
	}
	checkOutput, checkErr := exec.CommandContext(ctx, "go", "version").CombinedOutput()
	if checkErr != nil {
		t.Fatalf("run fixture check: %v (%s)", checkErr, strings.TrimSpace(string(checkOutput)))
	}
	exitCode := 0
	checks := []Check{{ID: "fixture-check", Required: true, ExitCode: &exitCode, Passed: true}}
	evidence := Evidence{
		RunID: runID, TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation,
		ActorID: lease.Holder.GitHubUserID, ActorLogin: lease.Holder.GitHubLogin,
		Repository: repository, Fork: fork, Workspace: workspacePath,
		BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, PolicyDigest: lease.PolicyDigest,
		ResultSHA: snapshot.CandidateSHA, ResultTreeDigest: snapshot.TreeDigest,
		Title:   "MVP-12 publication protocol integration fixture",
		Scope:   "Add the exact publication fixture marker to README.md.",
		Summary: "Live coordinator and fork publication protocol test; this is not a source-quality claim.",
		Checks:  checks,
		Limitations: []string{
			"Disposable integration fixture only; check and review evidence do not certify source correctness.",
			"Upstream CI and human review have not yet been observed.",
		},
	}
	if err = authority.verifyActor(ctx, token, evidence); err != nil {
		t.Fatal(err)
	}

	runStore, err := store.Open(filepath.Join(temp, "run.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer runStore.Close()
	if _, err = runStore.CreateWithLimits(ctx, runID, 30*time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	for i, state := range []store.State{store.Preflighting, store.Selecting, store.Claiming, store.Preparing, store.Implementing, store.Verifying} {
		if _, err = runStore.Transition(ctx, runID, state, fmt.Sprintf("live-state-%d", i), "run.state_changed", mustJSON(map[string]string{"state": string(state)})); err != nil {
			t.Fatal(err)
		}
	}
	checkpoint := map[string]any{
		"task_id":   taskID,
		"selection": map[string]any{"lease": lease},
		"base":      lease.BaseSHA, "policy": lease.PolicyDigest,
		"verification_result": map[string]any{
			"passed": true,
			"data": map[string]any{
				"passed": true, "base_sha": lease.BaseSHA, "policy_sha": lease.PolicyDigest,
				"candidate_sha": snapshot.CandidateSHA, "candidate_tree_digest": snapshot.TreeDigest,
				"checks": checks,
				"review": map[string]any{"blocked": false, "summary": "Protocol fixture only; no correctness certification."},
			},
		},
	}
	if err = runStore.SaveCheckpoint(ctx, runID, mustJSON(checkpoint), "live-verified-checkpoint"); err != nil {
		t.Fatal(err)
	}
	if _, err = runStore.Transition(ctx, runID, store.Paused, "live-publication-pending", "run.state_changed", mustJSON(map[string]string{"state": "paused", "reason": "verification_complete_publication_pending"})); err != nil {
		t.Fatal(err)
	}
	forge := GitHubForge{Git: git}
	existingPR, exists, err := forge.Find(ctx, evidence)
	if err != nil {
		t.Fatalf("pre-publication reconciliation lookup: %v", err)
	}
	lostOnce := &lostResponseForge{Forge: forge}
	publisher := Publisher{Journal: runStore, Authority: authority, Forge: forge}
	if !exists {
		publisher.Forge = lostOnce
		first, firstErr := publisher.Publish(ctx, evidence)
		if firstErr == nil || !strings.Contains(firstErr.Error(), "ambiguous") {
			t.Fatalf("first publication did not simulate a lost PR-create response: result=%+v err=%v", first, firstErr)
		}
		if first.Run.State != store.Publishing {
			t.Fatalf("ambiguous create did not preserve publishing state: %s", first.Run.State)
		}
		publisher.Forge = forge
	} else {
		t.Logf("resuming reconciliation of the pre-existing live PR %s after the prior lost-response attempt", existingPR.URL)
	}
	result, err := publisher.Publish(ctx, evidence)
	if err != nil {
		t.Fatalf("reconcile lost response: %v", err)
	}
	if result.Run.State != store.AwaitingReview || result.PR.Number < 1 || !result.PR.Draft || result.PR.HeadSHA != evidence.ResultSHA {
		t.Fatalf("live publication returned invalid handoff: %+v", result)
	}
	if lostOnce.creates > 1 || exists && lostOnce.creates != 0 || !exists && lostOnce.creates != 1 {
		t.Fatalf("Draft PR create calls=%d, pre-existing=%t", lostOnce.creates, exists)
	}
	if _, err = verify.GenerateReport(result.Run, verify.ReportMetadata{
		Repository: repository, TaskID: &taskID, BaseSHA: evidence.BaseSHA,
		ResultSHA: &evidence.ResultSHA, ResultTreeDigest: &evidence.ResultTreeDigest,
		PolicyDigest: evidence.PolicyDigest, LeaseGeneration: intPointer(int(evidence.Generation)),
		PullRequest: &verify.PullRequestReport{
			URL: result.PR.URL, Number: result.PR.Number, Draft: result.PR.Draft,
			HeadSHA: result.PR.HeadSHA, UpstreamChecks: "unknown",
		},
		Summary: evidence.Summary, Limitations: evidence.Limitations,
	}); err != nil {
		t.Fatalf("awaiting_review result did not produce a valid report: %v", err)
	}
	t.Logf("PASS: run=%s, task=%s, PR=%s, result=%s, tree=%s; reconciliation completed without creating a duplicate PR", runID, taskID, result.PR.URL, result.PR.HeadSHA, evidence.ResultTreeDigest)
}

type lostResponseForge struct {
	Forge
	creates int
}

func (f *lostResponseForge) CreateDraft(ctx context.Context, e Evidence, branch, body string) (PullRequest, error) {
	pr, err := f.Forge.CreateDraft(ctx, e, branch, body)
	if err != nil {
		return pr, err
	}
	f.creates++
	if f.creates == 1 {
		return PullRequest{}, errors.New("simulated lost response after GitHub accepted Draft PR creation")
	}
	return pr, nil
}

func mustJSON(value any) json.RawMessage {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return raw
}

func intPointer(value int) *int { return &value }
