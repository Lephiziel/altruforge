package task

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/store"
)

type fixtureSource struct {
	issues []Candidate
	pulls  map[string]bool
	calls  int
}

func TestFilterCandidatesPreviewSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	policy := manifest.Manifest{
		Tasks: manifest.Tasks{RequiredLabels: []string{"ready"}, ExcludedLabels: []string{"blocked"}},
	}
	issue := func(number int, state, labels, body string, created time.Time) Candidate {
		var parsed []string
		if labels != "" {
			parsed = strings.Split(labels, ",")
		}
		return Candidate{Number: number, State: state, Labels: parsed, Body: body, Created: created}
	}
	valid := "## Acceptance Criteria\n- Fix the behavior"
	issues := []Candidate{
		issue(9, "open", "ready", valid, now.Add(time.Hour)),
		issue(2, "open", "ready", valid, now),
		issue(3, "open", "ready", valid, now),
		issue(4, "open", "ready", "no criteria", now),
		issue(5, "closed", "ready", valid, now),
		issue(6, "open", "blocked,ready", valid, now),
		issue(7, "open", "", valid, now),
	}
	state := coordinator.EmptyState()
	state.Reservations["github:owner/repo#9"] = coordinator.Lease{TaskID: "github:owner/repo#9"}
	state.Published[8] = coordinator.PullRequest{TaskID: "github:owner/repo#3"}
	state.Leases["github:owner/repo#2"] = coordinator.Lease{TaskID: "github:owner/repo#2", ExpiresAt: now.Add(time.Second)}
	summary, err := FilterCandidates("owner/repo", issues, map[string]bool{"github:owner/repo#2": true}, state, now, policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Candidates) != 0 {
		t.Fatalf("occupied and excluded issues unexpectedly eligible: %+v", summary.Candidates)
	}
	want := map[string]int{"reserved": 1, "open_pull_request": 1, "published": 1, "missing_acceptance_criteria": 1, "not_open": 1, "labels": 2}
	if !reflect.DeepEqual(summary.Excluded, want) {
		t.Fatalf("exclusions = %#v, want %#v", summary.Excluded, want)
	}
	state.Reservations = map[string]coordinator.Lease{}
	state.Published = map[int]coordinator.PullRequest{}
	state.Leases = map[string]coordinator.Lease{
		"github:owner/repo#2": {TaskID: "github:owner/repo#2", ExpiresAt: now.Add(-time.Second)},
	}
	summary, err = FilterCandidates("owner/repo", issues[:3], nil, state, now, policy)
	if err != nil {
		t.Fatal(err)
	}
	if len(summary.Candidates) != 3 || summary.Candidates[0].Number != 2 || summary.Candidates[1].Number != 3 {
		t.Fatalf("stable order = %+v", summary.Candidates)
	}
}

func (s *fixtureSource) ListIssues(context.Context) ([]Candidate, error) {
	s.calls++
	return append([]Candidate(nil), s.issues...), nil
}
func (s *fixtureSource) OpenHarnessPRTasks(context.Context) (map[string]bool, error) {
	copy := map[string]bool{}
	for key, value := range s.pulls {
		copy[key] = value
	}
	return copy, nil
}

type fixtureRanker struct {
	selected string
	seen     []Candidate
}

type leaseClaimerFunc func(context.Context, coordinator.Request) (*coordinator.Lease, error)

func (f leaseClaimerFunc) Claim(ctx context.Context, request coordinator.Request) (*coordinator.Lease, error) {
	return f(ctx, request)
}

func (r *fixtureRanker) Rank(_ context.Context, candidates []Candidate) (string, error) {
	r.seen = append([]Candidate(nil), candidates...)
	return r.selected, nil
}

type testJournal struct {
	store       *store.Store
	beforeClaim func()
}

type taskMemoryBackend struct {
	state    coordinator.State
	revision string
	now      time.Time
}

func newTaskMemoryBackend(now time.Time) *taskMemoryBackend {
	return &taskMemoryBackend{
		state: coordinator.State{
			SchemaVersion: coordinator.SchemaVersion,
			Generation:    map[string]uint64{}, Leases: map[string]coordinator.Lease{}, Requests: map[string]coordinator.RequestRecord{},
			Revoked: map[int64]bool{}, Reservations: map[string]coordinator.Lease{}, Published: map[int]coordinator.PullRequest{}, ClosedPullRequests: map[int]coordinator.ClosedPullRequest{},
		},
		revision: strings.Repeat("d", 40), now: now,
	}
}

func (b *taskMemoryBackend) Read(context.Context) (coordinator.State, string, time.Time, error) {
	data, _ := json.Marshal(b.state)
	var copy coordinator.State
	_ = json.Unmarshal(data, &copy)
	return copy, b.revision, b.now, nil
}

func (b *taskMemoryBackend) CompareAndSwap(_ context.Context, expected string, state coordinator.State) (string, error) {
	if expected != b.revision {
		return "", coordinator.ErrConflict
	}
	data, _ := json.Marshal(state)
	_ = json.Unmarshal(data, &b.state)
	b.revision = strings.Repeat("e", 40)
	return b.revision, nil
}

func (j *testJournal) Transition(ctx context.Context, runID string, to store.State, eventID, eventType string, data json.RawMessage) (store.Run, error) {
	return j.store.Transition(ctx, runID, to, eventID, eventType, data)
}
func (j *testJournal) Get(ctx context.Context, runID string) (store.Run, error) {
	return j.store.Get(ctx, runID)
}
func (j *testJournal) SaveCheckpoint(ctx context.Context, runID string, data json.RawMessage, eventID string) error {
	return j.store.SaveCheckpoint(ctx, runID, data, eventID)
}
func (j *testJournal) BeginSideEffect(ctx context.Context, runID, effectID, kind string, payload json.RawMessage) error {
	if err := j.store.BeginSideEffect(ctx, runID, effectID, kind, payload); err != nil {
		return err
	}
	if j.beforeClaim != nil {
		j.beforeClaim()
	}
	return nil
}
func (j *testJournal) SetSideEffectStatus(ctx context.Context, runID, effectID, status string) error {
	return j.store.SetSideEffectStatus(ctx, runID, effectID, status)
}
func (j *testJournal) SideEffects(ctx context.Context, runID string) ([]store.SideEffect, error) {
	return j.store.SideEffects(ctx, runID)
}

func testPolicy(selection string) manifest.Manifest {
	return manifest.Manifest{
		Enabled: true,
		Project: manifest.Project{Repository: "owner/repo", DefaultBranch: "main"},
		Tasks:   manifest.Tasks{Source: "github_issues", RequiredLabels: []string{"agent-ready"}, ExcludedLabels: []string{"blocked"}, Selection: selection, MaxActiveLeases: 2, MaxOpenPullRequests: 5},
		Limits:  manifest.Limits{MaxDurationSeconds: 900, MaxAttempts: 2},
	}
}

func testCandidate(number int, state, title string, created time.Time, labels ...string) Candidate {
	return Candidate{Number: number, State: state, Title: title, Body: "## Acceptance Criteria\n- [ ] " + title + " behaves as documented\n", Created: created, Labels: labels}
}

func setupSelectingRun(t *testing.T) (*store.Store, *testJournal, string) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	runID := "run_0123456789abcdef0123456789abcdef"
	if _, err = db.CreateWithLimits(ctx, runID, time.Hour, 2); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, runID, store.Preflighting, "preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, runID, store.Selecting, "select", "run.state_changed", json.RawMessage(`{"state":"selecting"}`)); err != nil {
		t.Fatal(err)
	}
	return db, &testJournal{store: db}, runID
}

func testRequest(runID string, policy manifest.Manifest) Request {
	return Request{RunID: runID, Repository: "owner/repo", Holder: coordinator.Holder{GitHubLogin: "alice", GitHubUserID: 123}, BaseSHA: strings.Repeat("a", 40), BaseRef: "main", PolicyDigest: "sha256:" + strings.Repeat("b", 64), Policy: policy}
}

func TestActionableCriteriaRequiresHeadingAndSubstantiveListItem(t *testing.T) {
	for _, body := range []string{
		"This issue says: acceptance criteria should be added.",
		"## Acceptance Criteria\n- TBD\n- [ ] N/A\n",
		"## Details\n- [ ] It works\n",
	} {
		if got := ActionableCriteria(body); len(got) != 0 {
			t.Errorf("non-actionable body yielded criteria %#v", got)
		}
	}
	got := ActionableCriteria("## Acceptance Criteria\r\n- [ ] Reject excluded labels.\r\n- Return no_work when the queue is empty.\r\n## Notes\r\n- Ignore this line.\r\n")
	if len(got) != 2 || got[0] != "Reject excluded labels." || got[1] != "Return no_work when the queue is empty." {
		t.Fatalf("criteria extraction mismatch: %#v", got)
	}
}

func TestEligibilityAndOldestFirstSelectionPersistEventAndLeaseIntent(t *testing.T) {
	db, journal, runID := setupSelectingRun(t)
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	backend := newTaskMemoryBackend(now)
	// This active lease, closed issue, excluded label, missing include label,
	// existing harness PR, and missing-criteria issue must all be rejected.
	active, err := (&coordinator.Engine{Backend: backend, Limits: coordinator.Limits{MaxActiveLeases: 2, MaxOpenPullRequests: 2}}).Do(context.Background(), coordinator.Request{
		RequestID: "active-existing", Action: "claim", TaskID: "github:owner/repo#1", RunID: "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Holder: coordinator.Holder{GitHubLogin: "bob", GitHubUserID: 456}, BaseSHA: strings.Repeat("a", 40), BaseRef: "main", Policy: "sha256:" + strings.Repeat("c", 64), DurationSeconds: 600,
	})
	if err != nil || active.Lease == nil {
		t.Fatalf("set up active lease: %v", err)
	}
	backend.state.Published[99] = coordinator.PullRequest{Number: 99, TaskID: "github:owner/repo#9", RunID: "run_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", LeaseID: "lease-existing-9", Generation: 1, HolderUserID: 789, BaseSHA: strings.Repeat("a", 40), BaseRef: "main", PolicyDigest: "sha256:" + strings.Repeat("c", 64), ResultCommit: strings.Repeat("e", 40)}
	backend.state.Published[98] = coordinator.PullRequest{Number: 98, TaskID: "github:owner/repo#12", RunID: "run_cccccccccccccccccccccccccccccccc", LeaseID: "lease-existing-12", Generation: 1, HolderUserID: 789, BaseSHA: strings.Repeat("a", 40), BaseRef: "main", PolicyDigest: "sha256:" + strings.Repeat("c", 64), ResultCommit: strings.Repeat("d", 40)}
	source := &fixtureSource{pulls: map[string]bool{"github:owner/repo#6": true}, issues: []Candidate{
		testCandidate(7, "open", "newest", now.Add(3*time.Hour), "agent-ready"),
		testCandidate(1, "open", "leased", now, "agent-ready"),
		testCandidate(9, "open", "tracked published PR", now.Add(30*time.Second), "agent-ready"),
		testCandidate(12, "open", "published PR uses another number", now.Add(45*time.Second), "agent-ready"),
		testCandidate(2, "open", "oldest eligible", now.Add(time.Minute), "agent-ready"),
		testCandidate(10, "open", "same creation time, later number", now.Add(time.Minute), "agent-ready"),
		testCandidate(3, "closed", "closed issue", now.Add(2*time.Minute), "agent-ready"),
		testCandidate(4, "open", "excluded", now.Add(3*time.Minute), "agent-ready", "blocked"),
		testCandidate(5, "open", "missing required", now.Add(4*time.Minute), "other"),
		testCandidate(6, "open", "harness PR exists", now.Add(5*time.Minute), "agent-ready"),
		{Number: 8, State: "open", Title: "no criteria", Body: "Please fix this.", Created: now.Add(6 * time.Minute), Labels: []string{"agent-ready"}},
	}}
	// The oldest open issue is filtered from authoritative active-lease state.
	selector := Selector{Source: source, Backend: backend, Journal: journal}
	result, err := selector.Select(context.Background(), testRequest(runID, testPolicy("oldest_first")))
	if err != nil {
		t.Fatal(err)
	}
	if result.NoWork || result.Candidate.Number != 2 || result.Lease == nil || result.Lease.TaskID != "github:owner/repo#2" {
		t.Fatalf("unexpected selection result: %#v", result)
	}
	run, err := db.Get(context.Background(), runID)
	if err != nil || run.State != store.Claiming {
		t.Fatalf("selected run was not left in claiming state: %#v, %v", run, err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	var snapshot CandidateSnapshot
	if err = json.Unmarshal(checkpoint["selected_candidate"], &snapshot); err != nil ||
		snapshot.TaskID != "github:owner/repo#2" || snapshot.Body == "" || snapshot.CandidateSHA256 == "" {
		t.Fatalf("immutable selected candidate was not checkpointed before claim: %s (%v)", run.Checkpoint, err)
	}
	events, err := db.Events(context.Background(), runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var selected bool
	for _, event := range events {
		if event.Type == "task.selected" {
			selected = true
			var data map[string]any
			if err = json.Unmarshal(event.Data, &data); err != nil || data["issue_number"] != float64(2) || data["task_id"] != "github:owner/repo#2" {
				t.Fatalf("task.selected did not explain selected scope: %s (%v)", event.Data, err)
			}
		}
	}
	if !selected {
		t.Fatal("selection event was not persisted")
	}
	effects, err := db.SideEffects(context.Background(), runID)
	if err != nil || len(effects) != 1 || effects[0].Kind != "github_task_lease" || effects[0].Status != "complete" {
		t.Fatalf("lease claim intent/result was not durably recorded: %#v, %v", effects, err)
	}
}

func TestSelectorRecoversGrantedLeaseBeforeRediscoveringQueue(t *testing.T) {
	db, journal, runID := setupSelectingRun(t)
	ctx := context.Background()
	now := time.Now().UTC()
	backend := newTaskMemoryBackend(now)
	req := testRequest(runID, testPolicy("oldest_first"))
	candidate := testCandidate(17, "open", "already claimed task", now.Add(-time.Hour), "agent-ready")
	candidate.Criteria = ActionableCriteria(candidate.Body)
	snapshot := SnapshotCandidate(req.Repository, candidate)
	claim := coordinator.Request{
		RequestID: "task-claim-" + runID + "-17-1",
		Action:    "claim", TaskID: snapshot.TaskID, RunID: runID,
		Holder: req.Holder, BaseSHA: strings.ToLower(req.BaseSHA), BaseRef: req.BaseRef,
		Policy: req.PolicyDigest, DurationSeconds: int64(req.Policy.Limits.MaxDurationSeconds),
	}
	grant, err := (&coordinator.Engine{Backend: backend, Limits: coordinator.Limits{
		MaxActiveLeases: req.Policy.Tasks.MaxActiveLeases, MaxOpenPullRequests: req.Policy.Tasks.MaxOpenPullRequests,
	}}).Do(ctx, claim)
	if err != nil || grant.Lease == nil {
		t.Fatalf("seed authoritative task grant: grant=%+v err=%v", grant, err)
	}
	checkpoint, _ := json.Marshal(map[string]any{"selected_candidate": snapshot})
	if err = db.SaveCheckpoint(ctx, runID, checkpoint, "crash-window-candidate"); err != nil {
		t.Fatal(err)
	}
	claimJSON, _ := json.Marshal(claim)
	effectID := "lease-" + runID + "-17-1"
	if err = journal.BeginSideEffect(ctx, runID, effectID, "github_task_lease", claimJSON); err != nil {
		t.Fatal(err)
	}
	source := &fixtureSource{} // Current eligibility excludes the run's active lease.
	selector := Selector{Source: source, Backend: backend, Claimer: leaseClaimerFunc(func(context.Context, coordinator.Request) (*coordinator.Lease, error) {
		t.Fatal("recovery must reconcile the authoritative grant, not issue a second claim")
		return nil, nil
	}), Journal: journal}
	result, err := selector.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.NoWork || result.Candidate.TaskID(req.Repository) != snapshot.TaskID ||
		result.Lease == nil || result.Lease.LeaseID != grant.Lease.LeaseID ||
		result.Reason != "recovered_existing_claim" || source.calls != 0 {
		t.Fatalf("selection did not recover its own grant: result=%+v sourceCalls=%d", result, source.calls)
	}
	run, err := db.Get(ctx, runID)
	if err != nil || run.State != store.Claiming {
		t.Fatalf("recovered grant did not restore claim lifecycle state: run=%+v err=%v", run, err)
	}
}

func TestSelectorRestoresClaimingPhaseWhenPendingGrantArrivesOnRetry(t *testing.T) {
	db, journal, runID := setupSelectingRun(t)
	ctx := context.Background()
	now := time.Now().UTC()
	backend := newTaskMemoryBackend(now)
	req := testRequest(runID, testPolicy("oldest_first"))
	candidate := testCandidate(18, "open", "pending claim task", now.Add(-time.Hour), "agent-ready")
	candidate.Criteria = ActionableCriteria(candidate.Body)
	selector := &Selector{Journal: journal}
	snapshot := SnapshotCandidate(req.Repository, candidate)
	if err := selector.saveCandidateSnapshot(ctx, runID, snapshot, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.Transition(ctx, runID, store.Claiming,
		"task-claiming-"+runID+"-1", "run.state_changed",
		json.RawMessage(`{"state":"claiming"}`)); err != nil {
		t.Fatal(err)
	}
	claim := coordinator.Request{
		RequestID: "task-claim-" + runID + "-18-1",
		Action:    "claim", TaskID: snapshot.TaskID, RunID: runID,
		Holder: req.Holder, BaseSHA: strings.ToLower(req.BaseSHA), BaseRef: req.BaseRef,
		Policy: req.PolicyDigest, DurationSeconds: int64(req.Policy.Limits.MaxDurationSeconds),
	}
	selectionData, _ := json.Marshal(struct {
		TaskID             string   `json:"task_id"`
		IssueNumber        int      `json:"issue_number"`
		Title              string   `json:"title"`
		AcceptanceCriteria []string `json:"acceptance_criteria"`
		SelectionReason    string   `json:"selection_reason"`
		CandidateAttempt   int      `json:"candidate_attempt"`
	}{snapshot.TaskID, candidate.Number, candidate.Title, candidate.Criteria,
		"oldest eligible issue by creation time, then issue number", 1})
	if _, err := journal.Transition(ctx, runID, store.Claiming,
		"task-selected-"+runID+"-1", "task.selected", selectionData); err != nil {
		t.Fatal(err)
	}
	claimJSON, _ := json.Marshal(claim)
	effectID := "lease-" + runID + "-18-1"
	if err := journal.BeginSideEffect(ctx, runID, effectID, "github_task_lease", claimJSON); err != nil {
		t.Fatal(err)
	}
	if _, err := db.RecoverInterrupted(ctx, "pending-claim-crash-recovery"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, runID, store.Preflighting,
		"pending-claim-resume-preflight", "run.state_changed", json.RawMessage(`{"state":"preflighting"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, runID, store.Selecting,
		"pending-claim-resume-selecting", "run.state_changed", json.RawMessage(`{"state":"selecting"}`)); err != nil {
		t.Fatal(err)
	}
	source := &fixtureSource{issues: []Candidate{candidate}, pulls: map[string]bool{}}
	selector = &Selector{
		Source: source, Backend: backend, Journal: journal,
		Claimer: leaseClaimerFunc(func(ctx context.Context, got coordinator.Request) (*coordinator.Lease, error) {
			if got.RequestID != claim.RequestID {
				t.Fatalf("retry changed stable claim request ID: got %q want %q", got.RequestID, claim.RequestID)
			}
			grant, grantErr := (&coordinator.Engine{Backend: backend, Limits: coordinator.Limits{
				MaxActiveLeases: req.Policy.Tasks.MaxActiveLeases, MaxOpenPullRequests: req.Policy.Tasks.MaxOpenPullRequests,
			}}).Do(ctx, got)
			return grant.Lease, grantErr
		}),
	}
	result, err := selector.Select(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	run, err := db.Get(ctx, runID)
	if err != nil || run.State != store.Claiming || result.Lease == nil || result.Candidate.Number != candidate.Number {
		t.Fatalf("pending grant retry did not restore claim phase: result=%+v run=%+v err=%v", result, run, err)
	}
}

func TestSelectorUsesContributorLeaseProtocolInsteadOfUpstreamCAS(t *testing.T) {
	_, journal, runID := setupSelectingRun(t)
	now := time.Now().UTC()
	backend := newTaskMemoryBackend(now)
	source := &fixtureSource{
		issues: []Candidate{testCandidate(14, "open", "eligible", now, "agent-ready")},
		pulls:  map[string]bool{},
	}
	called := 0
	selector := Selector{
		Source: source, Backend: backend, Journal: journal,
		Claimer: leaseClaimerFunc(func(_ context.Context, request coordinator.Request) (*coordinator.Lease, error) {
			called++
			if request.TaskID != "github:owner/repo#14" || request.BaseSHA != strings.Repeat("a", 40) {
				t.Fatalf("unexpected contributor claim: %+v", request)
			}
			return &coordinator.Lease{
				SchemaVersion: coordinator.SchemaVersion,
				LeaseID:       "lease_0123456789abcdef0123456789abcdef",
				TaskID:        request.TaskID, RunID: request.RunID, Holder: request.Holder,
				Generation: 1, IssuedAt: now, ExpiresAt: now.Add(time.Minute),
				BaseSHA: request.BaseSHA, BaseRef: request.BaseRef,
				PolicyDigest: request.Policy, StateCommit: strings.Repeat("d", 40),
			}, nil
		}),
	}
	result, err := selector.Select(context.Background(), testRequest(runID, testPolicy("oldest_first")))
	if err != nil {
		t.Fatal(err)
	}
	if called != 1 || result.Lease == nil || result.Candidate.Number != 14 {
		t.Fatalf("unexpected delegated selection result: called=%d result=%+v", called, result)
	}
	if backend.revision != strings.Repeat("d", 40) {
		t.Fatal("selector mutated the privileged coordinator state branch")
	}
}

func TestClaimConflictReturnsToDiscoveryWithinSharedAttemptBudget(t *testing.T) {
	db, journal, runID := setupSelectingRun(t)
	backend := newTaskMemoryBackend(time.Now().UTC())
	source := &fixtureSource{pulls: map[string]bool{}, issues: []Candidate{
		testCandidate(10, "open", "first", time.Now(), "agent-ready"),
		testCandidate(11, "open", "second", time.Now().Add(time.Minute), "agent-ready"),
	}}
	journal.beforeClaim = func() {
		journal.beforeClaim = nil
		_, err := (&coordinator.Engine{Backend: backend, Limits: coordinator.Limits{MaxActiveLeases: 2, MaxOpenPullRequests: 2}}).Do(context.Background(), coordinator.Request{
			RequestID: "racing-contributor", Action: "claim", TaskID: "github:owner/repo#10", RunID: "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Holder: coordinator.Holder{GitHubLogin: "bob", GitHubUserID: 456}, BaseSHA: strings.Repeat("a", 40), BaseRef: "main", Policy: "sha256:" + strings.Repeat("c", 64), DurationSeconds: 600,
		})
		if err != nil {
			t.Errorf("racing contributor claim failed: %v", err)
		}
	}
	selector := Selector{Source: source, Backend: backend, Journal: journal, MaxClaimAttempts: 2}
	result, err := selector.Select(context.Background(), testRequest(runID, testPolicy("oldest_first")))
	if err != nil {
		t.Fatal(err)
	}
	if result.Candidate.Number != 11 || result.Lease == nil || source.calls != 2 {
		t.Fatalf("selection did not rediscover after lease conflict: result=%#v source-calls=%d", result, source.calls)
	}
	events, err := db.Events(context.Background(), runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	selectedCount := 0
	for _, event := range events {
		if event.Type == "task.selected" {
			selectedCount++
		}
	}
	if selectedCount != 2 {
		t.Fatalf("want one selection event per attempted candidate; got %d", selectedCount)
	}
}

func TestNoWorkIsRecordedWithoutInventingTask(t *testing.T) {
	db, journal, runID := setupSelectingRun(t)
	selector := Selector{Source: &fixtureSource{pulls: map[string]bool{}, issues: []Candidate{{Number: 1, State: "open", Title: "not opted in", Body: "## Acceptance Criteria\n- Do not select me.\n", Created: time.Now(), Labels: []string{"wrong-label"}}}}, Backend: newTaskMemoryBackend(time.Now()), Journal: journal}
	result, err := selector.Select(context.Background(), testRequest(runID, testPolicy("oldest_first")))
	if err != nil || !result.NoWork || result.Lease != nil || result.Candidate.Number != 0 {
		t.Fatalf("no_work result was not explicit: %#v %v", result, err)
	}
	run, err := db.Get(context.Background(), runID)
	if err != nil || run.State != store.NoWork {
		t.Fatalf("no_work state was not persisted: %#v %v", run, err)
	}
}

func TestNoWorkOnlyFailsClosedBeforeRankingOrClaim(t *testing.T) {
	db, journal, runID := setupSelectingRun(t)
	ranker := &fixtureRanker{selected: "github:owner/repo#1"}
	backend := newTaskMemoryBackend(time.Now())
	selector := Selector{
		Source:  &fixtureSource{pulls: map[string]bool{}, issues: []Candidate{testCandidate(1, "open", "eligible", time.Now(), "agent-ready")}},
		Backend: backend, Journal: journal, Ranker: ranker, NoWorkOnly: true,
	}
	result, err := selector.Select(context.Background(), testRequest(runID, testPolicy("agent_ranked")))
	if !errors.Is(err, ErrUnexpectedEligibleTask) || result.NoWork || len(ranker.seen) != 0 {
		t.Fatalf("no-work guard did not fail before ranking: result=%+v err=%v ranked=%d", result, err, len(ranker.seen))
	}
	effects, err := db.SideEffects(context.Background(), runID)
	if err != nil || len(effects) != 0 {
		t.Fatalf("no-work guard recorded claim/ranking side effects: effects=%+v err=%v", effects, err)
	}
	state, _, _, err := backend.Read(context.Background())
	if err != nil || len(state.Leases) != 0 || len(state.Reservations) != 0 {
		t.Fatalf("no-work guard changed lease state: state=%+v err=%v", state, err)
	}
}

func TestAgentRankingIsBoundedToEligibleCandidates(t *testing.T) {
	ctx := context.Background()
	base := time.Now()
	var candidates []Candidate
	for i := 1; i <= 30; i++ {
		candidates = append(candidates, testCandidate(i, "open", fmt.Sprintf("issue %d", i), base.Add(time.Duration(i)*time.Minute), "agent-ready"))
	}
	source := &fixtureSource{pulls: map[string]bool{}, issues: candidates}
	ranker := &fixtureRanker{selected: "github:owner/repo#20"}
	selected, _, err := (&Selector{Source: source, Ranker: ranker, MaxRankCandidates: 100}).selectCandidate(ctx, candidates, "agent_ranked", "owner/repo")
	if err != nil || selected.Number != 20 {
		t.Fatalf("eligible ranking selection failed: %#v %v", selected, err)
	}
	if len(ranker.seen) != MaxRankCandidates {
		t.Fatalf("ranker received %d candidates, maximum is %d", len(ranker.seen), MaxRankCandidates)
	}
	ranker.selected = "github:owner/repo#30"
	if _, _, err = (&Selector{Source: source, Ranker: ranker}).selectCandidate(ctx, candidates, "agent_ranked", "owner/repo"); !errors.Is(err, ErrRankingInvalid) {
		t.Fatalf("ranker selected outside its bounded subset: %v", err)
	}
	if _, _, err = (&Selector{}).selectCandidate(ctx, candidates, "agent_ranked", "owner/repo"); !errors.Is(err, ErrRankingUnavailable) {
		t.Fatalf("missing ranker silently degraded: %v", err)
	}
}

func TestSelectionRejectsDisabledProjectAndInvalidRankingOutput(t *testing.T) {
	db, journal, runID := setupSelectingRun(t)
	selector := Selector{Source: &fixtureSource{pulls: map[string]bool{}}, Backend: newTaskMemoryBackend(time.Now()), Journal: journal}
	policy := testPolicy("oldest_first")
	policy.Enabled = false
	if _, err := selector.Select(context.Background(), testRequest(runID, policy)); err == nil {
		t.Fatal("disabled project started task selection")
	}
	policy = testPolicy("agent_ranked")
	selector.Source = &fixtureSource{pulls: map[string]bool{}, issues: []Candidate{testCandidate(1, "open", "eligible", time.Now(), "agent-ready")}}
	selector.Ranker = &fixtureRanker{selected: "github:owner/repo#999"}
	if _, err := selector.Select(context.Background(), testRequest(runID, policy)); !errors.Is(err, ErrRankingInvalid) {
		t.Fatalf("invalid agent-selected task accepted: %v", err)
	}
	// Keep the test run and database exercised even when the first validation
	// failure occurs before any transition.
	if _, err := db.Get(context.Background(), runID); err != nil {
		t.Fatal(err)
	}
}
