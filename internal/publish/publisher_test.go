package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
)

const (
	testRun    = "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testTask   = "github:owner/repo#42"
	testLease  = "lease_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testBase   = "1111111111111111111111111111111111111111"
	testResult = "2222222222222222222222222222222222222222"
	testPolicy = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testTree   = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type testJournal struct {
	mu          sync.Mutex
	run         store.Run
	effects     map[string]string
	transitions int
}

func (j *testJournal) Get(context.Context, string) (store.Run, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.run, nil
}
func (j *testJournal) Transition(_ context.Context, _ string, to store.State, _, _ string, _ json.RawMessage) (store.Run, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.run.State = to
	j.run.UpdatedAt = time.Now()
	j.transitions++
	return j.run, nil
}
func (j *testJournal) SaveCheckpoint(_ context.Context, _ string, cp json.RawMessage, _ string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.run.Checkpoint = append(json.RawMessage(nil), cp...)
	return nil
}
func (j *testJournal) BeginSideEffect(_ context.Context, _, id, _ string, _ json.RawMessage) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.effects[id] == "" {
		j.effects[id] = "intent"
	}
	return nil
}
func (j *testJournal) SetSideEffectStatus(_ context.Context, _, id, status string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.effects[id] = status
	return nil
}

type testAuthority struct {
	authorize, record int
	err               error
}

func (a *testAuthority) Authorize(context.Context, Evidence) error { a.authorize++; return a.err }
func (a *testAuthority) RecordPublished(context.Context, Evidence, PullRequest) error {
	a.record++
	return a.err
}

type testForge struct {
	mu                     sync.Mutex
	pr                     *PullRequest
	pushes, creates, finds int
	loseResponse           bool
}

func (f *testForge) Find(context.Context, Evidence) (PullRequest, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finds++
	if f.pr == nil {
		return PullRequest{}, false, nil
	}
	return *f.pr, true, nil
}
func (f *testForge) PushResult(_ context.Context, _ Evidence, branch string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if branch != "altruforge/"+testRun {
		return fmt.Errorf("unexpected branch %q", branch)
	}
	f.pushes++
	return nil
}
func (f *testForge) CreateDraft(context.Context, Evidence, string, string) (PullRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates++
	pr := PullRequest{Number: 8, URL: "https://github.com/owner/repo/pull/8", Draft: true, HeadSHA: testResult, Checks: "pending"}
	f.pr = &pr
	if f.loseResponse {
		return PullRequest{}, errors.New("connection reset after server accepted request")
	}
	return pr, nil
}

func fixture(t *testing.T, state store.State) (Publisher, *testJournal, *testAuthority, *testForge, Evidence) {
	t.Helper()
	exit := 0
	lease, _ := json.Marshal(map[string]any{
		"lease_id": testLease, "task_id": testTask, "run_id": testRun, "generation": 4,
		"holder":   map[string]any{"github_user_id": 123, "github_login": "contributor"},
		"base_sha": testBase, "base_ref": "main", "policy_digest": testPolicy,
	})
	verification := map[string]any{
		"passed": true,
		"data": map[string]any{
			"passed": true, "base_sha": testBase, "policy_sha": testPolicy,
			"candidate_sha": testResult, "candidate_tree_digest": testTree,
			"checks": []Check{{ID: "tests", Required: true, ExitCode: &exit, Passed: true}},
			"review": map[string]any{"blocked": false, "summary": "No blockers."},
		},
	}
	cp, _ := json.Marshal(map[string]any{
		"task_id": testTask, "selection": map[string]any{"lease": json.RawMessage(lease)},
		"base": testBase, "policy": testPolicy,
		"verification_result": verification,
	})
	j := &testJournal{run: store.Run{ID: testRun, State: state, Checkpoint: cp}, effects: map[string]string{}}
	a, f := &testAuthority{}, &testForge{}
	e := Evidence{
		RunID: testRun, TaskID: testTask, LeaseID: testLease, Generation: 4, ActorID: 123,
		ActorLogin: "contributor", Repository: "owner/repo", Fork: "contributor/repo",
		Workspace: "/tmp/workspace", BaseSHA: testBase, BaseRef: "main", PolicyDigest: testPolicy,
		ResultSHA: testResult, ResultTreeDigest: testTree, Checks: []Check{{ID: "tests", Required: true, ExitCode: &exit, Passed: true}},
		Title: "Fix issue", Scope: "Changes parser", Summary: "Implemented parser fix",
	}
	return Publisher{Journal: j, Authority: a, Forge: f}, j, a, f, e
}

func TestPublishLostResponseReconcilesWithoutCreatingDuplicate(t *testing.T) {
	p, j, a, f, e := fixture(t, store.Paused)
	f.loseResponse = true
	if _, err := p.Publish(context.Background(), e); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("first publish error = %v", err)
	}
	if j.run.State != store.Publishing || j.effects["draft-pr-"+testRun] != "intent" {
		t.Fatalf("intent/state not durable: state=%s effects=%v", j.run.State, j.effects)
	}
	result, err := p.Publish(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if result.Run.State != store.AwaitingReview || result.PR.Number != 8 || result.PR.Checks != "pending" {
		t.Fatalf("publication result = %+v", result)
	}
	if f.creates != 1 || f.pushes != 1 || a.record != 1 {
		t.Fatalf("duplicate side effect: creates=%d pushes=%d registrations=%d", f.creates, f.pushes, a.record)
	}
	if !strings.Contains(string(j.run.Checkpoint), `"verification_result"`) ||
		!strings.Contains(string(j.run.Checkpoint), `"publication"`) {
		t.Fatalf("checkpoint did not preserve verified evidence: %s", j.run.Checkpoint)
	}
	if got, err := p.Publish(context.Background(), e); err != nil || got.PR.Number != 8 {
		t.Fatalf("idempotent completed replay = %+v, %v", got, err)
	}
	if f.creates != 1 {
		t.Fatalf("replay created another PR: %d", f.creates)
	}
}

func TestPublishLostResponseRecoveryCanCompleteAfterStartupPause(t *testing.T) {
	ctx := context.Background()
	_, seed, _, forge, e := fixture(t, store.Paused)
	durable, err := store.Open(filepath.Join(t.TempDir(), "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	if _, err = durable.CreateWithLimits(ctx, e.RunID, time.Hour, 2); err != nil {
		t.Fatal(err)
	}
	states := []store.State{
		store.Preflighting, store.Selecting, store.Claiming, store.Preparing,
		store.Implementing, store.Verifying, store.Paused,
	}
	for i, state := range states {
		if _, err = durable.Transition(ctx, e.RunID, state, fmt.Sprintf("seed-%d", i),
			"run.state_changed", mustJSON(map[string]string{"state": string(state)})); err != nil {
			t.Fatal(err)
		}
		if state == store.Verifying {
			if err = durable.SaveCheckpoint(ctx, e.RunID, seed.run.Checkpoint, "verified-checkpoint"); err != nil {
				t.Fatal(err)
			}
		}
	}
	authority := &testAuthority{}
	forge.loseResponse = true
	publisher := Publisher{Journal: durable, Authority: authority, Forge: forge}
	if _, err = publisher.Publish(ctx, e); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("first publication result: %v", err)
	}
	if count, recoverErr := durable.RecoverInterrupted(ctx, "startup-recovery"); recoverErr != nil || count != 1 {
		t.Fatalf("startup recovery count=%d err=%v", count, recoverErr)
	}
	forge.loseResponse = false
	result, err := publisher.Publish(ctx, e)
	if err != nil {
		t.Fatalf("publication retry after recovery: %v", err)
	}
	if result.Run.State != store.AwaitingReview || result.PR.Number != 8 || forge.creates != 1 {
		t.Fatalf("recovered publication state=%s PR=%+v create calls=%d", result.Run.State, result.PR, forge.creates)
	}
}

func TestPublishLostResponseDoesNotRecreatePRClosedBeforeRetry(t *testing.T) {
	publisher, journal, _, forge, e := fixture(t, store.Paused)
	forge.loseResponse = true
	if _, err := publisher.Publish(context.Background(), e); err == nil {
		t.Fatal("first create should have an ambiguous response")
	}
	forge.pr.State = "closed"
	result, err := publisher.Publish(context.Background(), e)
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("closed original PR was not treated as terminal: %v", err)
	}
	if result.Run.State != store.Blocked || journal.run.State != store.Blocked {
		t.Fatalf("closed publication did not end in a durable blocked outcome: result=%s journal=%s", result.Run.State, journal.run.State)
	}
	if journal.effects["draft-pr-"+testRun] != "observed" {
		t.Fatalf("closed PR observation was not recorded: effects=%v", journal.effects)
	}
	if forge.creates != 1 {
		t.Fatalf("retry recreated a maintainer-closed PR: creates=%d", forge.creates)
	}
}

func TestPublishRejectsStaleAuthorityBeforeAnyGitHubWrite(t *testing.T) {
	p, _, a, f, e := fixture(t, store.Paused)
	a.err = errors.New("lease generation 3 is stale")
	if _, err := p.Publish(context.Background(), e); err == nil {
		t.Fatal("stale lease was accepted")
	}
	if f.finds != 0 || f.pushes != 0 || f.creates != 0 {
		t.Fatalf("GitHub touched before lease validation: %+v", f)
	}
}

func TestPublishRejectsChangedVerificationMetadata(t *testing.T) {
	p, _, _, f, e := fixture(t, store.Paused)
	e.ResultSHA = strings.Repeat("3", 40)
	if _, err := p.Publish(context.Background(), e); err == nil {
		t.Fatal("changed result SHA was accepted")
	}
	if f.finds != 0 {
		t.Fatal("forge was contacted before verification")
	}
}

func TestDraftDescriptionRendersObservedExitCodeValue(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	body, err := description(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "exit_code=0") || strings.Contains(body, "exit_code=0x") ||
		!strings.Contains(body, "AI assistance") || !strings.Contains(body, e.ResultSHA) ||
		!strings.Contains(body, e.ResultTreeDigest) || !strings.Contains(body, e.PolicyDigest) {
		t.Fatalf("Draft description omitted or misrendered publication evidence:\n%s", body)
	}
}

func TestCompletedPublicationRejectsDifferentTask(t *testing.T) {
	_, j, _, _, e := fixture(t, store.Paused)
	checkpoint := map[string]any{
		"task_id": testTask,
		"publication": map[string]any{
			"run_id": testRun, "task_id": testTask,
			"result_sha": testResult, "result_tree_digest": testTree,
			"pull_request": PullRequest{
				Number: 8, URL: "https://github.com/owner/repo/pull/8",
				Draft: true, HeadSHA: testResult,
			},
		},
	}
	j.run.Checkpoint, _ = json.Marshal(checkpoint)
	e.TaskID = "github:owner/repo#43"
	if _, err := completedPR(j.run, e); err == nil {
		t.Fatal("completed publication for another task was returned as this task's result")
	}
}

func TestValidateAcceptsRenamedForkOwnedByActor(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	e.Fork = "contributor/renamed-repo"
	if err := validate(e); err != nil {
		t.Fatalf("valid contributor-owned renamed fork rejected: %v", err)
	}
}

func TestConcurrentPublishSerializesSameRun(t *testing.T) {
	p, j, _, f, e := fixture(t, store.Paused)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := p.Publish(context.Background(), e); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if f.creates != 1 || j.run.State != store.AwaitingReview {
		t.Fatalf("concurrent publication duplicated side effect: creates=%d state=%s", f.creates, j.run.State)
	}
}
