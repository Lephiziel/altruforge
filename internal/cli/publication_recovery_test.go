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
	authorizeErr map[string]error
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

func (a *recoveryAuthorityFixture) Authorize(_ context.Context, e publish.Evidence) error {
	a.authorize++
	if err := a.authorizeErr[e.LeaseID]; err != nil {
		return err
	}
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

func TestRecoverPublicationProgressesAfterAdoptedGrantExpires(t *testing.T) {
	ctx := context.Background()
	db, run, oldLease, project, issue, forge := recoveryFixture(t)
	defer db.Close()
	evidence, err := evidenceFromRun(run)
	if err != nil {
		t.Fatal(err)
	}
	taskFingerprint := coordinator.TaskFingerprint(issue.Title, issue.Body)
	generation4 := fixtureRecoveryLease(evidence, oldLease, "lease_"+strings.Repeat("b", 32), taskFingerprint, time.Date(2027, 1, 2, 13, 0, 0, 0, time.UTC))
	checkpoint, err := checkpointWithRecoveredLease(run.Checkpoint, generation4)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.SaveCheckpoint(ctx, run.ID, checkpoint, "seed-adopted-expired-generation"); err != nil {
		t.Fatal(err)
	}
	intent3 := fixtureRecoveryIntent(run, oldLease, evidence, taskFingerprint)
	intentPayload, _ := json.Marshal(intent3)
	if err = db.BeginSideEffect(ctx, run.ID, intent3.EffectID, "publication_authority_recovery", intentPayload); err != nil {
		t.Fatal(err)
	}
	if err = db.SetSideEffectStatus(ctx, run.ID, intent3.EffectID, "observed"); err != nil {
		t.Fatal(err)
	}
	generation4Evidence := evidenceForLease(evidence, generation4)
	generation5 := fixtureRecoveryLease(generation4Evidence, generation4, "lease_"+strings.Repeat("c", 32), taskFingerprint, generation4.ExpiresAt.Add(time.Second))
	token4 := recoveryRequestToken(generation4Evidence, taskFingerprint)
	authority := &recoveryAuthorityFixture{
		lease: generation5, grantByToken: map[string]coordinator.Lease{token4: generation5},
		authorizeErr: map[string]error{generation4.LeaseID: errors.New("coordinator clock confirms adopted recovery grant has expired")},
	}
	deps := recoveryFixtureDependencies(project, issue, authority, forge)
	if err = recoverPublicationWith(ctx, recoveryCommand(), db, run.ID, true, deps); err != nil {
		t.Fatalf("recovery did not advance beyond the adopted expired generation: %v", err)
	}
	updated, err := db.Get(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := evidenceFromRun(updated)
	if err != nil {
		t.Fatal(err)
	}
	if adopted.Generation != generation5.Generation || adopted.LeaseID != generation5.LeaseID ||
		authority.calls != 1 {
		t.Fatalf("next generation was not adopted: evidence=%+v calls=%d", adopted, authority.calls)
	}
	effects, err := db.SideEffects(ctx, run.ID)
	if err != nil || len(effects) != 2 || effects[0].Status != "complete" || effects[1].Status != "complete" {
		t.Fatalf("expired historical recovery did not reconcile before advancing: effects=%+v err=%v", effects, err)
	}
}

func TestRecoverPublicationReconcilesExpiredGrantBeforeLocalAdoption(t *testing.T) {
	ctx := context.Background()
	db, run, oldLease, project, issue, forge := recoveryFixture(t)
	defer db.Close()
	evidence, err := evidenceFromRun(run)
	if err != nil {
		t.Fatal(err)
	}
	taskFingerprint := coordinator.TaskFingerprint(issue.Title, issue.Body)
	intent3 := fixtureRecoveryIntent(run, oldLease, evidence, taskFingerprint)
	intentPayload, _ := json.Marshal(intent3)
	if err = db.BeginSideEffect(ctx, run.ID, intent3.EffectID, "publication_authority_recovery", intentPayload); err != nil {
		t.Fatal(err)
	}
	if err = db.SetSideEffectStatus(ctx, run.ID, intent3.EffectID, "observed"); err != nil {
		t.Fatal(err)
	}
	generation4 := fixtureRecoveryLease(evidence, oldLease, "lease_"+strings.Repeat("d", 32), taskFingerprint, time.Date(2027, 1, 2, 13, 0, 0, 0, time.UTC))
	generation4Evidence := evidenceForLease(evidence, generation4)
	generation5 := fixtureRecoveryLease(generation4Evidence, generation4, "lease_"+strings.Repeat("e", 32), taskFingerprint, generation4.ExpiresAt.Add(time.Second))
	token3 := strings.TrimPrefix(intent3.RequestID, "recovery-")
	token4 := recoveryRequestToken(generation4Evidence, taskFingerprint)
	authority := &recoveryAuthorityFixture{
		lease: generation5, grantByToken: map[string]coordinator.Lease{token3: generation4, token4: generation5},
		authorizeErr: map[string]error{generation4.LeaseID: errors.New("coordinator clock confirms grant expired before adoption")},
	}
	deps := recoveryFixtureDependencies(project, issue, authority, forge)
	if err = recoverPublicationWith(ctx, recoveryCommand(), db, run.ID, true, deps); err != nil {
		t.Fatalf("expired replay was stranded instead of advancing: %v", err)
	}
	updated, err := db.Get(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := evidenceFromRun(updated)
	if err != nil {
		t.Fatal(err)
	}
	if adopted.Generation != generation5.Generation || adopted.LeaseID != generation5.LeaseID ||
		authority.calls != 2 {
		t.Fatalf("expired grant replay did not advance to a fresh generation: evidence=%+v calls=%d", adopted, authority.calls)
	}
	effects, err := db.SideEffects(ctx, run.ID)
	if err != nil || len(effects) != 2 || effects[0].Status != "complete" || effects[1].Status != "complete" {
		t.Fatalf("expired grant was not durably adopted and reconciled: effects=%+v err=%v", effects, err)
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

func TestChangedBaseIsAllowedOnlyForRecoveredCandidate(t *testing.T) {
	db, run, lease, project, issue, _ := recoveryFixture(t)
	defer db.Close()
	evidence, err := evidenceFromRun(run)
	if err != nil {
		t.Fatal(err)
	}
	data, scope, err := recoveryCheckpointData(run)
	if err != nil {
		t.Fatal(err)
	}
	project.Policy.BaseCommit = strings.Repeat("7", 40)
	issues := []task.Candidate{issue}
	authority := &recoveryAuthorityFixture{}
	if err = validateCurrentPublicationContext(context.Background(), evidence, project, data, scope, issues, authority); err == nil ||
		!strings.Contains(err.Error(), "only recovered authority") {
		t.Fatalf("ordinary publication accepted a changed base: %v", err)
	}
	evidence.Recovery = &coordinator.RecoveryBinding{
		PreviousLeaseID: lease.LeaseID, PreviousGeneration: lease.Generation - 1,
		ResultCommit: evidence.ResultSHA, ResultTreeDigest: evidence.ResultTreeDigest,
		TaskFingerprint: coordinator.TaskFingerprint(issue.Title, issue.Body),
	}
	evidence.Generation = lease.Generation
	if err = validateCurrentPublicationContext(context.Background(), evidence, project, data, scope, issues, authority); err != nil {
		t.Fatalf("recovered candidate rejected policy-equivalent ancestral base: %v", err)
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

func fixtureRecoveryLease(evidence publish.Evidence, previous coordinator.Lease, leaseID, taskFingerprint string, issuedAt time.Time) coordinator.Lease {
	return coordinator.Lease{
		SchemaVersion: coordinator.SchemaVersion, LeaseID: leaseID, TaskID: evidence.TaskID,
		RunID: evidence.RunID, Holder: coordinator.Holder{GitHubLogin: evidence.ActorLogin, GitHubUserID: evidence.ActorID},
		Generation: previous.Generation + 1, IssuedAt: issuedAt.UTC(),
		ExpiresAt: issuedAt.UTC().Add(time.Duration(coordinator.PublicationRecoveryLeaseSeconds) * time.Second),
		BaseSHA:   evidence.BaseSHA, BaseRef: evidence.BaseRef, PolicyDigest: evidence.PolicyDigest,
		StateCommit: strings.Repeat("c", 40),
		Recovery: &coordinator.RecoveryBinding{
			PreviousLeaseID: previous.LeaseID, PreviousGeneration: previous.Generation,
			ResultCommit: evidence.ResultSHA, ResultTreeDigest: evidence.ResultTreeDigest,
			TaskFingerprint: taskFingerprint,
		},
	}
}

func fixtureRecoveryIntent(run store.Run, previous coordinator.Lease, evidence publish.Evidence, taskFingerprint string) publicationRecoveryIntent {
	token := recoveryRequestToken(evidence, taskFingerprint)
	return publicationRecoveryIntent{
		EffectID:  "publication-authority-" + previous.LeaseID + "-" + fmt.Sprint(previous.Generation),
		RequestID: "recovery-" + token, PreviousLease: previous, TaskFingerprint: taskFingerprint,
		ResultSHA: evidence.ResultSHA, ResultTreeDigest: evidence.ResultTreeDigest,
	}
}

func recoveryCommand() *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd
}
