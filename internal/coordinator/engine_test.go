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

func TestLegacyCoordinatorRequestFingerprintSurvivesUpgrade(t *testing.T) {
	b := newMemoryBackend(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	e := testEngine(b)
	request := claimRequest("comment-legacy-42", "github:owner/repo#42", 42)
	result, err := e.Do(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	legacyValue := request.RequestID + "\x00" + request.Action + "\x00" + request.TaskID + "\x00" +
		request.RunID + "\x00" + request.Holder.GitHubLogin + "\x00" + "42" + "\x00" +
		request.BaseSHA + "\x00" + request.BaseRef + "\x00" + request.Policy + "\x00" +
		request.LeaseID + "\x00" + "0" + "\x00" + "600" + "\x00" + "0" + "\x00" + request.ResultCommit
	if got, want := b.state.Requests[request.RequestID].Fingerprint, fingerprintValue(legacyValue); got != want {
		t.Fatalf("new encoding changed an existing request fingerprint: got %s want %s", got, want)
	}
	raw, err := json.Marshal(b.state)
	if err != nil {
		t.Fatal(err)
	}
	var persisted State
	if err = json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if err = persisted.Validate(); err != nil {
		t.Fatalf("legacy authority state did not validate after upgrade: %v", err)
	}
	b.state = persisted
	replayed, err := e.Do(context.Background(), request)
	if err != nil || replayed.Lease == nil || result.Lease == nil || replayed.Lease.LeaseID != result.Lease.LeaseID {
		t.Fatalf("legacy request replay failed: result=%+v err=%v", replayed, err)
	}
	mismatched := request
	mismatched.DurationSeconds++
	if _, err = e.Do(context.Background(), mismatched); err == nil ||
		!strings.Contains(err.Error(), "different content") {
		t.Fatalf("legacy request journal accepted a mismatched replay: %v", err)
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
	b.now = b.now.Add(time.Minute)
	if _, err = e.Do(ctx, renew); err != nil {
		t.Fatal(err)
	}
	longRenew := renew
	longRenew.RequestID = "renew-max-after-time-advanced"
	longRenew.DurationSeconds = 86400
	if _, err = e.Do(ctx, longRenew); err != nil {
		t.Fatalf("maximum-duration renewal after time advanced failed: %v", err)
	}
	if err = b.state.validate(); err != nil {
		t.Fatalf("renewal produced invalid persisted lease state: %v", err)
	}
	stale := renew
	stale.RequestID = "renew-stale"
	stale.Generation++
	if _, err = e.Do(ctx, stale); err == nil {
		t.Fatal("stale generation was accepted")
	}
	b.now = b.state.Leases[lease.TaskID].ExpiresAt.Add(time.Second)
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

func expiredRecoveryRequest(t *testing.T, b *memoryBackend, e *Engine) (Lease, Request) {
	t.Helper()
	grant, err := e.Do(context.Background(), claimRequest("claim-recovery", "github:owner/repo#19", 19))
	if err != nil {
		t.Fatal(err)
	}
	old := *grant.Lease
	b.now = old.ExpiresAt.Add(time.Second)
	request := Request{
		RequestID: "recovery-" + strings.Repeat("d", 64), Action: "recover",
		TaskID: old.TaskID, RunID: old.RunID, Holder: old.Holder,
		BaseSHA: old.BaseSHA, BaseRef: old.BaseRef, Policy: old.PolicyDigest,
		LeaseID: old.LeaseID, Generation: old.Generation,
		DurationSeconds: PublicationRecoveryLeaseSeconds,
		ResultCommit:    strings.Repeat("2", 40), ResultTreeDigest: "sha256:" + strings.Repeat("e", 64),
		TaskFingerprint: strings.Repeat("f", 64),
	}
	return old, request
}

func TestRecoverExpiredPublicationAuthorityFencesAndBindsExactResult(t *testing.T) {
	ctx := context.Background()
	b := newMemoryBackend(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	e := testEngine(b)
	old, request := expiredRecoveryRequest(t, b, e)
	grant, err := e.Do(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if grant.Lease == nil || grant.Lease.Generation != old.Generation+1 ||
		grant.Lease.LeaseID == old.LeaseID || grant.Lease.ExpiresAt.Sub(grant.Lease.IssuedAt) != 10*time.Minute {
		t.Fatalf("recovery did not grant a bounded fresh generation: %#v", grant)
	}
	want := RecoveryBinding{PreviousLeaseID: old.LeaseID, PreviousGeneration: old.Generation,
		ResultCommit: request.ResultCommit, ResultTreeDigest: request.ResultTreeDigest,
		TaskFingerprint: request.TaskFingerprint}
	if grant.Lease.Recovery == nil || *grant.Lease.Recovery != want {
		t.Fatalf("fresh authority is not bound to the exact prior lease and result: %#v", grant.Lease.Recovery)
	}
	if b.state.Generation[old.TaskID] != old.Generation+1 ||
		b.state.Leases[old.TaskID].LeaseID != grant.Lease.LeaseID ||
		b.state.Reservations[old.TaskID].LeaseID != grant.Lease.LeaseID {
		t.Fatal("fresh authority did not atomically fence the old reservation")
	}
	if err = b.state.Validate(); err != nil {
		t.Fatalf("recovered coordinator state is invalid: %v", err)
	}
	wrongResult := Request{RequestID: "recover-publish-wrong", Action: "publish", TaskID: old.TaskID,
		LeaseID: grant.Lease.LeaseID, Generation: grant.Lease.Generation, Holder: old.Holder,
		BaseSHA: old.BaseSHA, BaseRef: old.BaseRef, Policy: old.PolicyDigest,
		PullRequestNumber: 23, ResultCommit: strings.Repeat("3", 40)}
	if _, err = e.Do(ctx, wrongResult); err == nil {
		t.Fatal("recovered authority accepted a different result commit")
	}
	correctResult := wrongResult
	correctResult.RequestID = "recover-publish-correct"
	correctResult.ResultCommit = request.ResultCommit
	if _, err = e.Do(ctx, correctResult); err != nil {
		t.Fatalf("recovered authority rejected its exact result: %v", err)
	}
	replayed, err := e.Do(ctx, request)
	if err != nil || replayed.Lease == nil || replayed.Lease.LeaseID != grant.Lease.LeaseID {
		t.Fatalf("same recovery request did not replay idempotently: %#v, %v", replayed, err)
	}
}

func TestRepeatedRecoveryCannotChangeBoundCandidate(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Request)
	}{
		{name: "result commit", mutate: func(r *Request) { r.ResultCommit = strings.Repeat("3", 40) }},
		{name: "tree digest", mutate: func(r *Request) { r.ResultTreeDigest = "sha256:" + strings.Repeat("4", 64) }},
		{name: "task fingerprint", mutate: func(r *Request) { r.TaskFingerprint = strings.Repeat("5", 64) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newMemoryBackend(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
			e := testEngine(b)
			old, firstRequest := expiredRecoveryRequest(t, b, e)
			first, err := e.Do(context.Background(), firstRequest)
			if err != nil {
				t.Fatal(err)
			}
			b.now = first.Lease.ExpiresAt.Add(time.Second)
			secondRequest := firstRequest
			secondRequest.RequestID = "recovery-" + strings.Repeat("8", 64)
			secondRequest.LeaseID = first.Lease.LeaseID
			secondRequest.Generation = first.Lease.Generation
			tc.mutate(&secondRequest)
			if _, err = e.Do(context.Background(), secondRequest); err == nil ||
				!strings.Contains(err.Error(), "already-bound immutable result") {
				t.Fatalf("recovery rebound candidate %s: %v", tc.name, err)
			}
			if b.state.Generation[old.TaskID] != first.Lease.Generation ||
				b.state.Leases[old.TaskID].LeaseID != first.Lease.LeaseID {
				t.Fatal("rejected candidate drift changed the authoritative generation")
			}
		})
	}
	t.Run("unchanged candidate may advance after expiry", func(t *testing.T) {
		b := newMemoryBackend(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
		e := testEngine(b)
		_, firstRequest := expiredRecoveryRequest(t, b, e)
		first, err := e.Do(context.Background(), firstRequest)
		if err != nil {
			t.Fatal(err)
		}
		b.now = first.Lease.ExpiresAt.Add(time.Second)
		secondRequest := firstRequest
		secondRequest.RequestID = "recovery-" + strings.Repeat("9", 64)
		secondRequest.LeaseID = first.Lease.LeaseID
		secondRequest.Generation = first.Lease.Generation
		second, err := e.Do(context.Background(), secondRequest)
		if err != nil || second.Lease == nil || second.Lease.Generation != first.Lease.Generation+1 ||
			second.Lease.Recovery == nil || second.Lease.Recovery.ResultCommit != first.Lease.Recovery.ResultCommit ||
			second.Lease.Recovery.ResultTreeDigest != first.Lease.Recovery.ResultTreeDigest ||
			second.Lease.Recovery.TaskFingerprint != first.Lease.Recovery.TaskFingerprint ||
			second.Lease.Recovery.PreviousLeaseID != first.Lease.LeaseID ||
			second.Lease.Recovery.PreviousGeneration != first.Lease.Generation {
			t.Fatalf("unchanged candidate did not retain its binding across recovery: result=%+v err=%v", second, err)
		}
	})
}

func TestRecoverAuthorityFailsClosedOnExpiryIdentityDriftAndPublication(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*memoryBackend, *Request)
	}{
		{name: "not expired", mutate: func(b *memoryBackend, _ *Request) {
			b.now = b.state.Leases["github:owner/repo#19"].ExpiresAt.Add(-time.Second)
		}},
		{name: "actor drift", mutate: func(_ *memoryBackend, r *Request) { r.Holder.GitHubUserID++ }},
		{name: "run drift", mutate: func(_ *memoryBackend, r *Request) { r.RunID = "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" }},
		{name: "base drift", mutate: func(_ *memoryBackend, r *Request) { r.BaseSHA = strings.Repeat("3", 40) }},
		{name: "policy drift", mutate: func(_ *memoryBackend, r *Request) { r.Policy = "sha256:" + strings.Repeat("4", 64) }},
		{name: "generation drift", mutate: func(_ *memoryBackend, r *Request) { r.Generation++ }},
		{name: "duplicate publication", mutate: func(b *memoryBackend, _ *Request) {
			lease := b.state.Reservations["github:owner/repo#19"]
			b.state.Published[99] = PullRequest{Number: 99, TaskID: lease.TaskID, RunID: lease.RunID,
				LeaseID: lease.LeaseID, Generation: lease.Generation, HolderUserID: lease.Holder.GitHubUserID,
				BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, PolicyDigest: lease.PolicyDigest,
				ResultCommit: strings.Repeat("2", 40)}
		}},
		{name: "revoked actor", mutate: func(b *memoryBackend, _ *Request) { b.state.Revoked[19] = true }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := newMemoryBackend(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
			e := testEngine(b)
			_, req := expiredRecoveryRequest(t, b, e)
			tc.mutate(b, &req)
			if _, err := e.Do(context.Background(), req); err == nil {
				t.Fatal("unsafe publication authority recovery succeeded")
			}
		})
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
	if err = e.ClosePullRequest(ctx, "close-pr-42", 42, l.TaskID, l.RunID); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Do(ctx, claimRequest("claim-after-close", "github:owner/repo#9", 9)); err != nil {
		t.Fatalf("closed PR did not free capacity: %v", err)
	}
	if _, exists := b.state.ClosedPullRequests[42]; exists {
		t.Fatal("already-published PR unnecessarily retained an in-flight tombstone")
	}
}

func TestCloseEventRacingPublicationPreventsClosedPRRegistration(t *testing.T) {
	ctx := context.Background()
	b := newMemoryBackend(time.Now().UTC())
	e := testEngine(b)
	grant, err := e.Do(ctx, claimRequest("race-claim", "github:owner/repo#77", 77))
	if err != nil {
		t.Fatal(err)
	}
	lease := grant.Lease
	// The close event commits before the delayed publish event reaches its CAS.
	if err = e.ClosePullRequest(ctx, "race-close", 88, lease.TaskID, lease.RunID); err != nil {
		t.Fatal(err)
	}
	if closed, ok := b.state.ClosedPullRequests[88]; !ok || closed.LeaseID != lease.LeaseID {
		t.Fatal("close event racing publication did not persist a matching tombstone")
	}
	publish := Request{RequestID: "race-publish", Action: "publish", TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation, Holder: lease.Holder, BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, Policy: lease.PolicyDigest, PullRequestNumber: 88, ResultCommit: strings.Repeat("2", 40)}
	if _, err = e.Do(ctx, publish); err == nil || !strings.Contains(err.Error(), "already closed") {
		t.Fatalf("late publication did not observe close tombstone: %v", err)
	}
	if _, tracked := b.state.Published[88]; tracked {
		t.Fatal("closed PR was registered as open")
	}
}

func TestPublishingDifferentPRRemovesLeaseBoundCloseTombstones(t *testing.T) {
	ctx := context.Background()
	b := newMemoryBackend(time.Now().UTC())
	e := testEngine(b)
	grant, err := e.Do(ctx, claimRequest("tombstone-claim", "github:owner/repo#88", 88))
	if err != nil {
		t.Fatal(err)
	}
	lease := grant.Lease
	if err = e.ClosePullRequest(ctx, "unrelated-close", 88, lease.TaskID, lease.RunID); err != nil {
		t.Fatal(err)
	}
	publish := Request{RequestID: "publish-other-pr", Action: "publish", TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation, Holder: lease.Holder, BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, Policy: lease.PolicyDigest, PullRequestNumber: 99, ResultCommit: strings.Repeat("2", 40)}
	if _, err = e.Do(ctx, publish); err != nil {
		t.Fatalf("publishing the real PR left an orphaned tombstone: %v", err)
	}
	if err = b.state.validate(); err != nil {
		t.Fatalf("published state is invalid: %v", err)
	}
	if _, exists := b.state.ClosedPullRequests[88]; exists {
		t.Fatal("consumed reservation retained a lease-bound tombstone")
	}
	if _, err = e.Do(ctx, Request{RequestID: "publish-closed-pr", Action: "publish", TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation, Holder: lease.Holder, BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, Policy: lease.PolicyDigest, PullRequestNumber: 88, ResultCommit: strings.Repeat("3", 40)}); err == nil {
		t.Fatal("closed PR was accepted after reservation consumption")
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

func TestStateValidationRejectsMissingSchemaMapsAndOrphanReservations(t *testing.T) {
	if err := (State{}).validate(); err == nil {
		t.Fatal("empty persisted state was normalized into a valid empty coordinator state")
	}
	missingSchema := emptyState()
	missingSchema.SchemaVersion = ""
	if err := missingSchema.validate(); err == nil {
		t.Fatal("missing schema version was accepted")
	}
	missingMap := emptyState()
	missingMap.Reservations = nil
	if err := missingMap.validate(); err == nil {
		t.Fatal("state with a missing reservation map was accepted")
	}
	state := emptyState()
	lease := claimRequest("state-check", "github:owner/repo#55", 55)
	state.Generation[lease.TaskID] = 1
	state.Reservations[lease.TaskID] = Lease{SchemaVersion: SchemaVersion, LeaseID: "lease_test", TaskID: lease.TaskID, RunID: lease.RunID, Holder: lease.Holder, Generation: 1, IssuedAt: time.Now().UTC(), ExpiresAt: time.Now().UTC().Add(10 * time.Minute), BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, PolicyDigest: lease.Policy, StateCommit: strings.Repeat("b", 40)}
	if err := state.validate(); err == nil {
		t.Fatal("orphan capacity reservation was accepted")
	}
}

func TestCoordinatorOperationsRejectMissingBackend(t *testing.T) {
	var engine *Engine
	ctx := context.Background()
	if _, err := engine.Do(ctx, claimRequest("nil-engine", "github:owner/repo#1", 1)); err == nil {
		t.Fatal("Do panicked or accepted a nil engine")
	}
	empty := &Engine{}
	if err := empty.ClosePullRequest(ctx, "close", 1, "", ""); err == nil {
		t.Fatal("close accepted a missing backend")
	}
	if err := empty.ReconcileExpired(ctx, "reconcile", "github:owner/repo#1", "lease", 1, 0, "", true); err == nil {
		t.Fatal("reconcile accepted a missing backend")
	}
	if err := empty.Revoke(ctx, "revoke", Holder{GitHubLogin: "admin", GitHubUserID: 1}, 2, true); err == nil {
		t.Fatal("revoke accepted a missing backend")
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
