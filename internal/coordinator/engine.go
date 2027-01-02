package coordinator

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrConflict = errors.New("coordinator state changed concurrently")

var (
	ErrTaskUnavailable = errors.New("task is no longer claimable")
	ErrContended       = errors.New("coordinator state remained contended")
)

// Backend is an authoritative compare-and-swap store. Now must come from the
// authority (for GitHub, the HTTP Date header), never from a contributor clock.
type Backend interface {
	Read(context.Context) (state State, revision string, now time.Time, err error)
	CompareAndSwap(context.Context, string, State) (newRevision string, err error)
}

type Engine struct {
	Backend    Backend
	Limits     Limits
	MaxRetries int
}

func (e *Engine) Do(ctx context.Context, r Request) (Result, error) {
	if e == nil || e.Backend == nil {
		return Result{}, errors.New("coordinator backend is required")
	}
	if err := validateRequest(r); err != nil {
		return Result{}, err
	}
	if e.Limits.MaxActiveLeases < 1 || e.Limits.MaxOpenPullRequests < 1 {
		return Result{}, errors.New("positive project lease and open-PR limits are required")
	}
	retries := e.MaxRetries
	if retries < 1 {
		retries = 8
	}
	for attempt := 0; attempt < retries; attempt++ {
		state, revision, now, err := e.Backend.Read(ctx)
		if err != nil {
			return Result{}, err
		}
		if err = state.validate(); err != nil {
			return Result{}, fmt.Errorf("invalid coordinator state: %w", err)
		}
		if state.Revoked[r.Holder.GitHubUserID] {
			return Result{}, errors.New("GitHub actor access has been revoked")
		}
		fp := fingerprint(r)
		if prior, ok := state.Requests[r.RequestID]; ok {
			if prior.Fingerprint != fp {
				return Result{}, errors.New("request_id was already used with different content")
			}
			return prior.Result, nil
		}
		result, err := e.apply(&state, r, now.UTC(), revision)
		if err != nil {
			return Result{}, err
		}
		recordedRequest := r
		state.Requests[r.RequestID] = RequestRecord{Fingerprint: fp, Result: result, Request: &recordedRequest}
		_, err = e.Backend.CompareAndSwap(ctx, revision, state)
		if err == nil {
			return result, nil
		}
		if !errors.Is(err, ErrConflict) {
			return Result{}, fmt.Errorf("commit coordinator state (retry with the same request_id to reconcile): %w", err)
		}
	}
	return Result{}, fmt.Errorf("%w; retry with the same request_id", ErrContended)
}

func (e *Engine) apply(s *State, r Request, now time.Time, revision string) (Result, error) {
	if s.Revoked[r.Holder.GitHubUserID] {
		return Result{}, errors.New("GitHub actor access has been revoked")
	}
	switch r.Action {
	case "claim":
		if current, ok := s.Leases[r.TaskID]; ok && current.ExpiresAt.After(now) {
			return Result{}, fmt.Errorf("%w: task already has an active lease", ErrTaskUnavailable)
		}
		for _, pullRequest := range s.Published {
			if pullRequest.TaskID == r.TaskID {
				return Result{}, fmt.Errorf("%w: task already has an open harness pull request", ErrTaskUnavailable)
			}
		}
		if _, ok := s.Reservations[r.TaskID]; ok {
			return Result{}, fmt.Errorf("%w: task has an unresolved publication reservation", ErrTaskUnavailable)
		}
		active := 0
		for task, lease := range s.Leases {
			if task != r.TaskID && lease.ExpiresAt.After(now) {
				active++
			}
		}
		if active >= e.Limits.MaxActiveLeases {
			return Result{}, errors.New("project active-lease capacity is full")
		}
		if len(s.Published)+len(s.Reservations) >= e.Limits.MaxOpenPullRequests {
			return Result{}, errors.New("project open-PR capacity is full")
		}
		gen := s.Generation[r.TaskID] + 1
		if gen == 0 {
			return Result{}, errors.New("lease generation exhausted")
		}
		lease := Lease{SchemaVersion: SchemaVersion, LeaseID: leaseID(r.RequestID), TaskID: r.TaskID, RunID: r.RunID, Holder: r.Holder, Generation: gen, IssuedAt: now, ExpiresAt: now.Add(time.Duration(r.DurationSeconds) * time.Second), BaseSHA: r.BaseSHA, BaseRef: r.BaseRef, PolicyDigest: r.Policy, StateCommit: revision}
		s.Generation[r.TaskID], s.Leases[r.TaskID] = gen, lease
		s.Reservations[r.TaskID] = lease
		return Result{Lease: &lease}, nil
	case "renew", "release":
		lease, ok := s.Leases[r.TaskID]
		if !ok || lease.LeaseID != r.LeaseID || lease.Generation != r.Generation {
			return Result{}, errors.New("stale or unknown lease generation")
		}
		if lease.Holder.GitHubUserID != r.Holder.GitHubUserID {
			return Result{}, errors.New("lease is bound to a different GitHub actor")
		}
		if !lease.ExpiresAt.After(now) {
			delete(s.Leases, r.TaskID)
			return Result{}, errors.New("lease has expired")
		}
		if r.Action == "release" {
			delete(s.Leases, r.TaskID)
			delete(s.Reservations, r.TaskID)
			removeClosedPullRequestTombstones(s, lease.LeaseID)
			return Result{Released: true}, nil
		}
		lease.ExpiresAt = now.Add(time.Duration(r.DurationSeconds) * time.Second)
		lease.IssuedAt = now.UTC()
		lease.StateCommit = revision
		s.Leases[r.TaskID] = lease
		s.Reservations[r.TaskID] = lease
		return Result{Lease: &lease}, nil
	case "recover":
		previous, ok := s.Reservations[r.TaskID]
		if !ok || previous.LeaseID != r.LeaseID || previous.Generation != r.Generation ||
			s.Generation[r.TaskID] != r.Generation {
			return Result{}, errors.New("publication recovery does not match the current expired reservation generation")
		}
		active, ok := s.Leases[r.TaskID]
		if !ok || !sameLease(active, previous) {
			return Result{}, errors.New("publication recovery found inconsistent active lease and reservation state")
		}
		if previous.ExpiresAt.After(now) {
			return Result{}, errors.New("live lease authority cannot be recovered or replaced")
		}
		if previous.RunID != r.RunID || previous.Holder.GitHubUserID != r.Holder.GitHubUserID ||
			!strings.EqualFold(previous.Holder.GitHubLogin, r.Holder.GitHubLogin) {
			return Result{}, errors.New("publication recovery actor or run differs from the expired lease")
		}
		if previous.BaseSHA != r.BaseSHA || previous.BaseRef != r.BaseRef || previous.PolicyDigest != r.Policy {
			return Result{}, errors.New("publication recovery base or policy differs from the expired lease")
		}
		if previous.Recovery != nil &&
			(previous.Recovery.ResultCommit != r.ResultCommit ||
				previous.Recovery.ResultTreeDigest != r.ResultTreeDigest ||
				previous.Recovery.TaskFingerprint != r.TaskFingerprint) {
			return Result{}, errors.New("publication recovery candidate differs from the already-bound immutable result")
		}
		for _, pr := range s.Published {
			if pr.TaskID == r.TaskID || pr.RunID == r.RunID {
				return Result{}, errors.New("publication recovery is blocked by an existing publication record")
			}
		}
		if r.Generation == ^uint64(0) {
			return Result{}, errors.New("lease generation exhausted")
		}
		generation := r.Generation + 1
		binding := &RecoveryBinding{
			PreviousLeaseID: previous.LeaseID, PreviousGeneration: previous.Generation,
			ResultCommit: r.ResultCommit, ResultTreeDigest: r.ResultTreeDigest,
			TaskFingerprint: r.TaskFingerprint,
		}
		lease := Lease{
			SchemaVersion: SchemaVersion, LeaseID: leaseID(r.RequestID), TaskID: r.TaskID,
			RunID: r.RunID, Holder: r.Holder, Generation: generation,
			IssuedAt: now, ExpiresAt: now.Add(time.Duration(r.DurationSeconds) * time.Second),
			BaseSHA: r.BaseSHA, BaseRef: r.BaseRef, PolicyDigest: r.Policy,
			StateCommit: revision, Recovery: binding,
		}
		if lease.LeaseID == previous.LeaseID {
			return Result{}, errors.New("publication recovery did not produce a fresh lease identity")
		}
		s.Generation[r.TaskID], s.Leases[r.TaskID], s.Reservations[r.TaskID] = generation, lease, lease
		return Result{Lease: &lease}, nil
	case "publish":
		lease, ok := s.Leases[r.TaskID]
		if _, closed := s.ClosedPullRequests[r.PullRequestNumber]; closed {
			return Result{}, errors.New("pull request is already closed")
		}
		if published, exists := s.Published[r.PullRequestNumber]; exists {
			if published.TaskID == r.TaskID && published.LeaseID == r.LeaseID && published.ResultCommit == r.ResultCommit && published.Generation == r.Generation && published.HolderUserID == r.Holder.GitHubUserID && published.BaseSHA == r.BaseSHA && published.BaseRef == r.BaseRef && published.PolicyDigest == r.Policy {
				return Result{Released: true, PullRequestNumber: r.PullRequestNumber}, nil
			}
			return Result{}, errors.New("pull request is already registered to another result")
		}
		if !ok || lease.LeaseID != r.LeaseID || lease.Generation != r.Generation {
			return Result{}, errors.New("stale or unknown lease generation")
		}
		if lease.Holder.GitHubUserID != r.Holder.GitHubUserID {
			return Result{}, errors.New("lease is bound to a different GitHub actor")
		}
		if !lease.ExpiresAt.After(now) {
			return Result{}, errors.New("lease has expired")
		}
		if lease.BaseSHA != r.BaseSHA || lease.BaseRef != r.BaseRef || lease.PolicyDigest != r.Policy {
			return Result{}, errors.New("publication metadata does not match the granted base and policy")
		}
		if lease.Recovery != nil && lease.Recovery.ResultCommit != r.ResultCommit {
			return Result{}, errors.New("publication result does not match the recovered immutable candidate")
		}
		reservation, ok := s.Reservations[r.TaskID]
		if !ok || reservation.LeaseID != lease.LeaseID {
			return Result{}, errors.New("publication capacity was not reserved by this lease")
		}
		if _, exists := s.Published[r.PullRequestNumber]; exists {
			return Result{}, errors.New("pull request is already registered")
		}
		if len(s.Published) >= e.Limits.MaxOpenPullRequests {
			return Result{}, errors.New("project open-PR capacity is full")
		}
		s.Published[r.PullRequestNumber] = PullRequest{Number: r.PullRequestNumber, TaskID: lease.TaskID, RunID: lease.RunID, LeaseID: lease.LeaseID, Generation: lease.Generation, HolderUserID: lease.Holder.GitHubUserID, BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, PolicyDigest: lease.PolicyDigest, ResultCommit: r.ResultCommit}
		removeClosedPullRequestTombstones(s, lease.LeaseID)
		delete(s.Leases, r.TaskID)
		delete(s.Reservations, r.TaskID)
		return Result{Released: true, PullRequestNumber: r.PullRequestNumber}, nil
	}
	return Result{}, errors.New("unreachable coordinator action")
}

// ClosePullRequest frees one recorded project-wide publication slot. The trusted
// workflow calls this only after receiving GitHub's pull_request:closed event.
func (e *Engine) ClosePullRequest(ctx context.Context, requestID string, number int, taskID, runID string) error {
	if e == nil || e.Backend == nil {
		return errors.New("coordinator backend is required")
	}
	if requestID == "" || number < 1 {
		return errors.New("request identity and pull request number are required")
	}
	for attempt := 0; attempt < 8; attempt++ {
		s, revision, _, err := e.Backend.Read(ctx)
		if err != nil {
			return err
		}
		if err = s.validate(); err != nil {
			return fmt.Errorf("invalid coordinator state: %w", err)
		}
		fp := fingerprintValue(fmt.Sprintf("close-pr:%d:%s:%s", number, taskID, runID))
		if prior, ok := s.Requests[requestID]; ok {
			if prior.Fingerprint != fp {
				return errors.New("request_id was already used with different content")
			}
			return nil
		}
		delete(s.Published, number)
		if reservation, ok := s.Reservations[taskID]; ok && reservation.RunID == runID && taskID != "" && runID != "" {
			s.ClosedPullRequests[number] = ClosedPullRequest{TaskID: taskID, RunID: runID, LeaseID: reservation.LeaseID}
		}
		s.Requests[requestID] = RequestRecord{Fingerprint: fp, Result: Result{Released: true}}
		if _, err = e.Backend.CompareAndSwap(ctx, revision, s); err == nil {
			return nil
		}
		if !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return errors.New("coordinator state remained contended")
}

// ReconcileExpired clears an expired reservation after the trusted integration
// has queried GitHub's open PRs for the immutable run marker. Existing PRs are
// recorded; absent PRs release the slot. API lookup errors must never call this.
func (e *Engine) ReconcileExpired(ctx context.Context, requestID, taskID, leaseID string, generation uint64, openPRNumber int, resultCommit string, maintainer bool) error {
	if e == nil || e.Backend == nil {
		return errors.New("coordinator backend is required")
	}
	if !maintainer {
		return errors.New("only a project maintainer can reconcile an expired lease")
	}
	if requestID == "" || !taskIDPattern.MatchString(taskID) || leaseID == "" || generation == 0 || openPRNumber < 0 || openPRNumber > 0 && !shaPattern.MatchString(resultCommit) {
		return errors.New("invalid lease reconciliation identity")
	}
	for attempt := 0; attempt < 8; attempt++ {
		s, revision, now, err := e.Backend.Read(ctx)
		if err != nil {
			return err
		}
		if err = s.validate(); err != nil {
			return fmt.Errorf("invalid coordinator state: %w", err)
		}
		fp := fingerprintValue(fmt.Sprintf("reconcile:%s:%d:%d:%s", taskID, generation, openPRNumber, resultCommit))
		if prior, ok := s.Requests[requestID]; ok {
			if prior.Fingerprint != fp {
				return errors.New("request_id was already used with different content")
			}
			return nil
		}
		lease, ok := s.Reservations[taskID]
		if !ok || lease.LeaseID != leaseID || lease.Generation != generation {
			return errors.New("unknown or superseded lease reservation")
		}
		if lease.ExpiresAt.After(now) {
			return errors.New("live lease reservations cannot be administratively reconciled")
		}
		if _, closed := s.ClosedPullRequests[openPRNumber]; openPRNumber > 0 && closed {
			return errors.New("matching pull request is already recorded as closed")
		}
		if current, ok := s.Leases[taskID]; ok && current.Generation == generation {
			delete(s.Leases, taskID)
		}
		delete(s.Reservations, taskID)
		removeClosedPullRequestTombstones(&s, leaseID)
		if openPRNumber > 0 {
			if prior, exists := s.Published[openPRNumber]; exists && prior.LeaseID != leaseID {
				return errors.New("pull request is already bound to another lease")
			}
			s.Published[openPRNumber] = PullRequest{Number: openPRNumber, TaskID: taskID, RunID: lease.RunID, LeaseID: leaseID, Generation: lease.Generation, HolderUserID: lease.Holder.GitHubUserID, BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef, PolicyDigest: lease.PolicyDigest, ResultCommit: resultCommit}
		}
		s.Requests[requestID] = RequestRecord{Fingerprint: fp, Result: Result{Released: true, PullRequestNumber: openPRNumber}}
		if _, err = e.Backend.CompareAndSwap(ctx, revision, s); err == nil {
			return nil
		}
		if !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return errors.New("coordinator state remained contended")
}

func removeClosedPullRequestTombstones(s *State, leaseID string) {
	for number, closed := range s.ClosedPullRequests {
		if closed.LeaseID == leaseID {
			delete(s.ClosedPullRequests, number)
		}
	}
}

// Revoke is intentionally a maintainer-only administrative operation. It is
// exposed to trusted integrations, not parsed from ordinary contributor text.
func (e *Engine) Revoke(ctx context.Context, requestID string, actor Holder, userID int64, maintainer bool) error {
	if e == nil || e.Backend == nil {
		return errors.New("coordinator backend is required")
	}
	if !maintainer {
		return errors.New("only a project maintainer can revoke access")
	}
	if requestID == "" || actor.GitHubUserID < 1 || userID < 1 {
		return errors.New("request and GitHub account identities are required")
	}
	for attempt := 0; attempt < 8; attempt++ {
		s, revision, _, err := e.Backend.Read(ctx)
		if err != nil {
			return err
		}
		if err = s.validate(); err != nil {
			return fmt.Errorf("invalid coordinator state: %w", err)
		}
		fp := fingerprintValue(fmt.Sprintf("revoke:%d", userID))
		if prior, ok := s.Requests[requestID]; ok {
			if prior.Fingerprint != fp {
				return errors.New("request_id was already used with different content")
			}
			return nil
		}
		s.Revoked[userID] = true
		s.Requests[requestID] = RequestRecord{Fingerprint: fp, Result: Result{Released: true}}
		if _, err = e.Backend.CompareAndSwap(ctx, revision, s); err == nil {
			return nil
		}
		if !errors.Is(err, ErrConflict) {
			return err
		}
	}
	return errors.New("coordinator state remained contended")
}
