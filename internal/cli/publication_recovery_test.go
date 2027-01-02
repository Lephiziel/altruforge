package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/publish"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/task"
	"github.com/Lephiziel/altruforge/internal/verify"
	"github.com/spf13/cobra"
)

type recoveryAuthorityFixture struct {
	lease        coordinator.Lease
	calls        int
	authorize    int
	baseErr      error
	recoverErr   error
	grantByToken map[string]coordinator.Lease
}

func (a *recoveryAuthorityFixture) RecoverPublication(_ context.Context, e publish.Evidence, taskFingerprint, token string) (coordinator.Lease, error) {
	a.calls++
	if a.recoverErr != nil {
		return coordinator.Lease{}, a.recoverErr
	}
	if prior, ok := a.grantByToken[token]; ok {
		return prior, nil
	}
	if a.lease.Recovery == nil || a.lease.Recovery.ResultCommit != e.ResultSHA ||
		a.lease.Recovery.ResultTreeDigest != e.ResultTreeDigest ||
		a.lease.Recovery.TaskFingerprint != taskFingerprint {
		return coordinator.Lease{}, errors.New("fixture grant does not match candidate")
	}
	a.grantByToken[token] = a.lease
	return a.lease, nil
}

func (a *recoveryAuthorityFixture) Authorize(context.Context, publish.Evidence) error {
	a.authorize++
	return nil
}

func (a *recoveryAuthorityFixture) BaseIsAncestor(context.Context, string, string, string) error {
	return a.baseErr
}

type recoveryForgeFixture struct {
	pr     publish.PullRequest
	found  bool
	branch bool
	head   string
	err    error
}

func (f recoveryForgeFixture) Find(context.Context, publish.Evidence) (publish.PullRequest, bool, error) {
	return f.pr, f.found, f.err
}

func (f recoveryForgeFixture) PublicationBranchState(context.Context, publish.Evidence) (bool, string, error) {
	return f.branch, f.head, f.err
}

func TestRecoverPublicationAdoptsIdempotentGrantAfterInterruption(t *testing.T) {
	ctx := context.Background()
	db, run, baseLease, project, issue, forge := recoveryFixture(t)
	defer db.Close()
	evidence, err := evidenceFromRun(run)
	if err != nil {
		t.Fatal(err)
	}
	oldConsent, err := publish.ConsentFor(evidence)
	if err != nil {
		t.Fatal(err)
	}
	fresh := baseLease
	fresh.LeaseID = "lease_" + strings.Repeat("b", 32)
	fresh.Generation++
	fresh.IssuedAt = time.Date(2027, 1, 2, 13, 0, 0, 0, time.UTC)
	fresh.ExpiresAt = fresh.IssuedAt.Add(time.Duration(coordinator.PublicationRecoveryLeaseSeconds) * time.Second)
	fresh.Recovery = &coordinator.RecoveryBinding{
		PreviousLeaseID: baseLease.LeaseID, PreviousGeneration: baseLease.Generation,
		ResultCommit: evidence.ResultSHA, ResultTreeDigest: evidence.ResultTreeDigest,
		TaskFingerprint: coordinator.TaskFingerprint(issue.Title, issue.Body),
	}
	authority := &recoveryAuthorityFixture{lease: fresh, grantByToken: map[string]coordinator.Lease{}}
	deps := recoveryFixtureDependencies(project, issue, authority, forge)
	interrupted := true
	deps.afterGrant = func() error {
		if interrupted {
			interrupted = false
			return errors.New("simulated process interruption after durable grant observation")
		}
		return nil
	}
	if err = recoverPublicationWith(ctx, recoveryCommand(), db, run.ID, true, deps); err == nil ||
		!strings.Contains(err.Error(), "remains recoverable") {
		t.Fatalf("interrupted adoption result: %v", err)
	}
	effects, err := db.SideEffects(ctx, run.ID)
	if err != nil || len(effects) != 1 || effects[0].Status != "observed" {
		t.Fatalf("grant observation was not durable: effects=%+v err=%v", effects, err)
	}
	firstIntent, err := decodeRecoveryIntent(effects[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = recoverPublicationWith(ctx, recoveryCommand(), db, run.ID, true, deps); err != nil {
		t.Fatal(err)
	}
	if authority.calls != 2 || authority.grantByToken[strings.TrimPrefix(firstIntent.RequestID, "recovery-")].LeaseID != fresh.LeaseID {
		t.Fatalf("recovery retry was not idempotent: calls=%d", authority.calls)
	}
	updated, err := db.Get(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.State != store.AwaitingConsent || updated.Attempts != run.Attempts || updated.Elapsed != run.Elapsed {
		t.Fatalf("adoption changed execution state or budget: before=%+v after=%+v", run, updated)
	}
	adoptedEvidence, err := evidenceFromRun(updated)
	if err != nil {
		t.Fatal(err)
	}
	freshConsent, err := publish.ConsentFor(adoptedEvidence)
	if err != nil {
		t.Fatal(err)
	}
	if freshConsent.Digest == oldConsent.Digest || adoptedEvidence.Generation != baseLease.Generation+1 {
		t.Fatalf("old consent was not invalidated by new generation: old=%s new=%s", oldConsent.Digest, freshConsent.Digest)
	}
	effects, err = db.SideEffects(ctx, run.ID)
	if err != nil || len(effects) != 1 || effects[0].Status != "complete" {
		t.Fatalf("authority adoption journal did not complete: effects=%+v err=%v", effects, err)
	}
}

func TestRecoverPublicationRejectsIdentityAndAmbiguousEffectsBeforeGrant(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*selectionInput, *task.Candidate, *store.Store, string)
	}{
		{name: "actor drift", mutate: func(project *selectionInput, _ *task.Candidate, _ *store.Store, _ string) {
			project.Holder.GitHubUserID++
		}},
		{name: "task drift", mutate: func(_ *selectionInput, issue *task.Candidate, _ *store.Store, _ string) { issue.Body += " changed" }},
		{name: "policy drift", mutate: func(project *selectionInput, _ *task.Candidate, _ *store.Store, _ string) {
			project.Policy.Manifest.Project.DefaultBranch = "trunk"
		}},
		{name: "ambiguous draft effect", mutate: func(_ *selectionInput, _ *task.Candidate, db *store.Store, runID string) {
			if err := db.BeginSideEffect(context.Background(), runID, "draft-pr-"+runID, "draft_pr", json.RawMessage(`{"run_id":"`+runID+`"}`)); err != nil {
				panic(err)
			}
		}},
		{name: "matching PR", mutate: func(_ *selectionInput, _ *task.Candidate, _ *store.Store, _ string) {}},
		{name: "publication branch", mutate: func(_ *selectionInput, _ *task.Candidate, _ *store.Store, _ string) {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, run, _, project, issue, forge := recoveryFixture(t)
			defer db.Close()
			tc.mutate(&project, &issue, db, run.ID)
			authority := &recoveryAuthorityFixture{grantByToken: map[string]coordinator.Lease{}}
			if tc.name == "matching PR" {
				forge.found = true
				forge.pr.Number = 17
				forge.pr.URL = "https://github.com/owner/repo/pull/17"
			}
			if tc.name == "publication branch" {
				forge.branch, forge.head = true, strings.Repeat("2", 40)
			}
			deps := recoveryFixtureDependencies(project, issue, authority, forge)
			err := recoverPublicationWith(context.Background(), recoveryCommand(), db, run.ID, true, deps)
			if err == nil || authority.calls != 0 {
				t.Fatalf("unsafe recovery proceeded: err=%v coordinator calls=%d", err, authority.calls)
			}
		})
	}
}

func recoveryFixture(t *testing.T) (*store.Store, store.Run, coordinator.Lease, selectionInput, task.Candidate, recoveryForgeFixture) {
	t.Helper()
	dir := t.TempDir()
	runGit := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	runGit("init", "-q")
	runGit("config", "user.email", "fixture@example.invalid")
	runGit("config", "user.name", "fixture")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-qm", "base")
	base := runGit("rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("candidate\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-qm", "candidate")
	result := runGit("rev-parse", "HEAD")
	snapshot, err := (verify.GitWorkspace{Dir: dir, Base: base}).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	const runID = "run_0123456789abcdef0123456789abcdef"
	const taskID = "github:owner/repo#42"
	lease := coordinator.Lease{
		SchemaVersion: "0.1", LeaseID: "lease_" + strings.Repeat("a", 32),
		TaskID: taskID, RunID: runID, Holder: coordinator.Holder{GitHubLogin: "contributor", GitHubUserID: 123},
		Generation: 3, IssuedAt: time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC),
		ExpiresAt: time.Date(2027, 1, 2, 12, 15, 0, 0, time.UTC),
		BaseSHA:   base, BaseRef: "main", PolicyDigest: "sha256:" + strings.Repeat("a", 64),
		StateCommit: strings.Repeat("c", 40),
	}
	scope := selectedScope{TaskID: taskID, IssueNumber: 42, State: "open", Title: "Fix issue", Body: "Do the exact task.\n",
		Criteria: []string{"Keep the change in README.md."}, CandidateSHA256: strings.Repeat("d", 64)}
	manifestPolicy := manifest.Manifest{
		SchemaVersion: "0.1", Project: manifest.Project{Repository: "owner/repo", DefaultBranch: "main"},
		Publication: manifest.Publication{BranchPrefix: "altruforge/"},
	}
	policy := manifest.Effective{Manifest: manifestPolicy, Instructions: map[string]string{"AGENTS.md": "instructions"}, BaseCommit: base, PolicyDigest: strings.Repeat("a", 64)}
	data := preparedRuntimeData{RunID: runID, Repository: "owner/repo", Fork: "contributor/repo", Target: "fork",
		Holder: lease.Holder, Policy: policy, Branch: "altruforge/", Scope: scope}
	scopeRaw, _ := json.Marshal(scope)
	leaseRaw, _ := json.Marshal(lease)
	selected := orchestrator.Selection{TaskID: taskID, Title: scope.Title, Lease: leaseRaw, Scope: scopeRaw}
	checkpoint, _ := json.Marshal(map[string]any{
		"task_id": taskID, "selection": selected, "base": base, "policy": lease.PolicyDigest,
		"workspace": dir, "executor_identity": "fixture",
		"prepared_data": data,
		"verification_result": map[string]any{"passed": true, "data": map[string]any{
			"passed": true, "base_sha": base, "policy_sha": lease.PolicyDigest,
			"candidate_sha": result, "candidate_tree_digest": snapshot.TreeDigest,
			"checks": []publish.Check{{ID: "tests", Required: true, ExitCode: intPointer(0), Passed: true}},
			"review": map[string]any{"blocked": false, "summary": "Independent review passed."},
		}},
	})
	db, err := store.Open(filepath.Join(t.TempDir(), "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CreateWithLimits(context.Background(), runID, 15*time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	for i, state := range []store.State{store.Preflighting, store.Selecting, store.Claiming, store.Preparing, store.Implementing, store.Verifying, store.AwaitingConsent} {
		if _, err = db.Transition(context.Background(), runID, state, fmt.Sprintf("recover-seed-%d", i), "run.state_changed", json.RawMessage(`{"state":"`+string(state)+`"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.SaveCheckpoint(context.Background(), runID, checkpoint, "recover-seed-checkpoint"); err != nil {
		t.Fatal(err)
	}
	run, err := db.Get(context.Background(), runID)
	if err != nil {
		t.Fatal(err)
	}
	project := selectionInput{Repository: "owner/repo", Holder: lease.Holder, Policy: policy}
	issue := task.Candidate{Number: 42, State: "open", Title: scope.Title, Body: scope.Body}
	return db, run, lease, project, issue, recoveryForgeFixture{}
}

func recoveryFixtureDependencies(project selectionInput, issue task.Candidate, authority *recoveryAuthorityFixture, forge recoveryForgeFixture) publicationRecoveryDependencies {
	return publicationRecoveryDependencies{
		inspect:   func(context.Context, string) (selectionInput, error) { return project, nil },
		issues:    func(context.Context, string) ([]task.Candidate, error) { return []task.Candidate{issue}, nil },
		authority: authority, forge: forge,
	}
}

func recoveryCommand() *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd
}
