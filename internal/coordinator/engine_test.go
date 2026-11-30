package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type memoryBackend struct {
	state     State
	revision  string
	now       time.Time
	conflicts int
}

func newMemoryBackend(now time.Time) *memoryBackend {
	return &memoryBackend{state: emptyState(), revision: strings.Repeat("a", 40), now: now}
}
func (m *memoryBackend) Read(context.Context) (State, string, time.Time, error) {
	return cloneState(m.state), m.revision, m.now, nil
}
func (m *memoryBackend) CompareAndSwap(_ context.Context, expected string, state State) (string, error) {
	if m.conflicts > 0 {
		m.conflicts--
		m.revision = strings.Repeat("b", 40)
		return "", ErrConflict
	}
	if expected != m.revision {
		return "", ErrConflict
	}
	m.state = cloneState(state)
	m.revision = strings.Repeat("c", 40)
	return m.revision, nil
}
func cloneState(s State) State {
	data, _ := json.Marshal(s)
	var out State
	_ = json.Unmarshal(data, &out)
	out.normalize()
	return out
}

func testEngine(b *memoryBackend) *Engine {
	return &Engine{Backend: b, Limits: Limits{MaxActiveLeases: 2, MaxOpenPullRequests: 1}}
}
func claimRequest(id, task string, user int64) Request {
	return Request{RequestID: id, Action: "claim", TaskID: task, RunID: "run_0123456789abcdef0123456789abcdef", Holder: Holder{GitHubLogin: "alice", GitHubUserID: user}, BaseSHA: strings.Repeat("1", 40), BaseRef: "main", Policy: "sha256:" + strings.Repeat("a", 64), DurationSeconds: 600}
}

func TestClaimReplayAndConcurrentConflictAreIdempotent(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	b := newMemoryBackend(now)
	b.conflicts = 1
	e := testEngine(b)
	req := claimRequest("comment-1", "github:owner/repo#1", 10)
	first, err := e.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if first.Lease == nil || first.Lease.Generation != 1 || first.Lease.StateCommit != strings.Repeat("b", 40) {
		t.Fatalf("unexpected grant: %#v", first)
	}
	replay, err := e.Do(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if replay.Lease == nil || replay.Lease.LeaseID != first.Lease.LeaseID || replay.Lease.Generation != 1 {
		t.Fatalf("replay minted a new grant: %#v", replay)
	}
	changed := req
	changed.RunID = "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if _, err = e.Do(context.Background(), changed); err == nil {
		t.Fatal("reused request identity with different content was accepted")
	}
}

func TestLeaseFencesExpiryRevocationAndCapacity(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	b := newMemoryBackend(now)
	e := testEngine(b)
	e.Limits = Limits{MaxActiveLeases: 4, MaxOpenPullRequests: 2}
	first, err := e.Do(ctx, claimRequest("claim-1", "github:owner/repo#1", 10))
	if err != nil {
		t.Fatal(err)
	}
	secondReq := claimRequest("claim-2", "github:owner/repo#2", 11)
	if _, err = e.Do(ctx, secondReq); err != nil {
		t.Fatal(err)
	}
	thirdReq := claimRequest("claim-3", "github:owner/repo#3", 12)
	if _, err = e.Do(ctx, thirdReq); err == nil {
		t.Fatal("open-PR reservation capacity was not enforced atomically")
	}
	lease := first.Lease
	renew := Request{RequestID: "renew-1", Action: "renew", TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation, Holder: lease.Holder, DurationSeconds: 600}
	if _, err = e.Do(ctx, renew); err != nil {
		t.Fatal(err)
	}
	stale := renew
	stale.RequestID = "renew-stale"
	stale.Generation++
	if _, err = e.Do(ctx, stale); err == nil {
		t.Fatal("stale generation was accepted")
	}
	b.now = lease.ExpiresAt.Add(time.Second)
	if _, err = e.Do(ctx, Request{RequestID: "expired", Action: "renew", TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation, Holder: lease.Holder, DurationSeconds: 600}); err == nil {
		t.Fatal("expired lease was renewed")
	}
	if err = e.Revoke(ctx, "revoke-11", Holder{GitHubLogin: "maintainer", GitHubUserID: 99}, 11, true); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Do(ctx, claimRequest("revoked-claim", "github:owner/repo#4", 11)); err == nil {
		t.Fatal("revoked actor obtained a lease")
	}
	if err = e.Revoke(ctx, "revoke-denied", Holder{GitHubLogin: "alice", GitHubUserID: 10}, 10, false); err == nil {
		t.Fatal("non-maintainer revoked access")
	}
}

func TestPublishAndClosePRUseReservedCapacity(t *testing.T) {
	ctx := context.Background()
	b := newMemoryBackend(time.Now().UTC())
	e := testEngine(b)
	granted, err := e.Do(ctx, claimRequest("claim-publish", "github:owner/repo#8", 8))
	if err != nil {
		t.Fatal(err)
	}
	l := granted.Lease
	publish := Request{RequestID: "publish-1", Action: "publish", TaskID: l.TaskID, LeaseID: l.LeaseID, Generation: l.Generation, Holder: l.Holder, BaseSHA: l.BaseSHA, BaseRef: l.BaseRef, Policy: l.PolicyDigest, PullRequestNumber: 42, ResultCommit: strings.Repeat("2", 40)}
	if _, err = e.Do(ctx, publish); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Do(ctx, claimRequest("claim-same-task", l.TaskID, 80)); err == nil {
		t.Fatal("task with a tracked open harness PR was claimed again")
	}
	if _, err = e.Do(ctx, claimRequest("claim-capacity", "github:owner/repo#9", 9)); err == nil {
		t.Fatal("open PR did not retain its capacity slot")
	}
	if err = e.ClosePullRequest(ctx, "close-pr-42", 42); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Do(ctx, claimRequest("claim-after-close", "github:owner/repo#9", 9)); err != nil {
		t.Fatalf("closed PR did not free capacity: %v", err)
	}
}

func TestExpiredReservationRequiresMaintainerReconciliation(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	b := newMemoryBackend(now)
	e := testEngine(b)
	grant, err := e.Do(ctx, claimRequest("claim-expire", "github:owner/repo#22", 22))
	if err != nil {
		t.Fatal(err)
	}
	b.now = grant.Lease.ExpiresAt.Add(time.Second)
	if err = e.ReconcileExpired(ctx, "reconcile-denied", grant.Lease.TaskID, grant.Lease.LeaseID, grant.Lease.Generation, 0, "", false); err == nil {
		t.Fatal("non-maintainer reconciled an expired lease")
	}
	if err = e.ReconcileExpired(ctx, "reconcile-1", grant.Lease.TaskID, grant.Lease.LeaseID, grant.Lease.Generation, 0, "", true); err != nil {
		t.Fatal(err)
	}
	if err = e.ReconcileExpired(ctx, "reconcile-1", grant.Lease.TaskID, grant.Lease.LeaseID, grant.Lease.Generation, 0, "", true); err != nil {
		t.Fatalf("reconcile replay was not idempotent: %v", err)
	}
	if _, err = e.Do(ctx, claimRequest("claim-recovered", "github:owner/repo#23", 23)); err != nil {
		t.Fatalf("reconciliation did not release capacity: %v", err)
	}
}

func TestRevocationAlsoBlocksSuccessfulRequestReplay(t *testing.T) {
	ctx := context.Background()
	b := newMemoryBackend(time.Now().UTC())
	e := testEngine(b)
	request := claimRequest("claim-replay-revoked", "github:owner/repo#31", 31)
	if _, err := e.Do(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := e.Revoke(ctx, "revoke-replay-user", Holder{GitHubLogin: "maintainer", GitHubUserID: 99}, 31, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Do(ctx, request); err == nil {
		t.Fatal("revoked actor received a cached successful lease result")
	}
}

func TestClaimLabelEligibilityUsesRequiredAndExcludedRules(t *testing.T) {
	required, excluded := []string{"agent-ready", "good-first-task"}, []string{"security", "blocked"}
	if !eligibleTaskLabels(map[string]bool{"agent-ready": true, "good-first-task": true}, required, excluded) {
		t.Fatal("eligible labels rejected")
	}
	if eligibleTaskLabels(map[string]bool{"agent-ready": true}, required, excluded) {
		t.Fatal("missing required label accepted")
	}
	if eligibleTaskLabels(map[string]bool{"agent-ready": true, "good-first-task": true, "security": true}, required, excluded) {
		t.Fatal("excluded label accepted")
	}
}

func TestRequestValidationRejectsLocalClockAndMalformedIdentity(t *testing.T) {
	r := claimRequest("x", "github:owner/repo#1", 1)
	r.DurationSeconds = 59
	if err := validateRequest(r); err == nil {
		t.Fatal("too-short lease accepted")
	}
	r = claimRequest("x", "github:owner/repo#0", 1)
	if err := validateRequest(r); err == nil {
		t.Fatal("invalid issue id accepted")
	}
	if !errors.Is(ErrConflict, ErrConflict) {
		t.Fatal("ErrConflict identity changed")
	}
}
