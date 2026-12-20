package main

import (
	"context"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
)

const previousLeaseID = "lease_4bd2ffda262f3b8972378ff36231cdf1"
const previousTaskID = "github:SkinyFlash/test#4"
const previousReconcile = "/altruforge reconcile " + previousLeaseID + " 2"

func knownPreviousClaimState(s coordinator.State) bool {
	l, ok := s.Leases[previousTaskID]
	reservation, reserved := s.Reservations[previousTaskID]
	if !ok || !reserved || len(s.Leases) != 1 || len(s.Reservations) != 1 || l != reservation ||
		l.LeaseID != previousLeaseID || l.RunID != previousRunID || l.TaskID != previousTaskID || l.Generation != 2 ||
		l.Holder.GitHubLogin != "Lephiziel" || l.Holder.GitHubUserID != 177397428 ||
		l.BaseSHA != fixtureBase || l.BaseRef != "main" || l.PolicyDigest != fixturePolicy ||
		l.StateCommit != "3575358393408db4a9ca4ebcc38ea809a45ece29" {
		return false
	}
	copy := s
	copy.Leases, copy.Reservations = map[string]coordinator.Lease{}, map[string]coordinator.Lease{}
	return knownFixtureState(copy, false)
}

// Reconcile only the known terminal, zero-implementation-attempt run after
// authoritative expiry. The existing trusted handler performs complete PR
// reconciliation and owns every state write; this helper never edits state.
func reconcilePreviousClaim(r *report) bool {
	fail := func(reason string) bool { r.Blockers = append(r.Blockers, reason); return false }
	if r.Previous == nil || r.Previous.RunID != previousRunID || r.Previous.State != "failed" || r.Previous.Attempts != 0 {
		return fail("previous claim recovery requires the inspected terminal zero-attempt run")
	}
	client := forgegithub.APIClient(claimProbeRunner{report: r, name: "read authoritative previous claim recovery state"})
	client.Timeout = 20 * time.Second
	backend := &coordinator.GitHubBackend{Owner: "SkinyFlash", Repository: "test", Client: client}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	s, _, serverNow, err := backend.Read(ctx)
	cancel()
	if err != nil || !knownPreviousClaimState(s) {
		return fail("previous claim identity changed or authoritative state is unavailable")
	}
	if s.Leases[previousTaskID].ExpiresAt.After(serverNow) {
		return fail("previous claim has not authoritatively expired; recovery refused")
	}
	var pulls []fixturePull
	if !readFixtureJSON(r, "verify no PR exists for the failed claim", "repos/SkinyFlash/test/pulls?state=open&per_page=100", &pulls) ||
		len(pulls) != 1 || !knownFixturePull(pulls[0], 6) {
		return fail("unexpected PR before previous claim recovery")
	}
	var comments []struct {
		Body string
		User fixtureUser
	}
	if !readFixtureJSON(r, "find prior owned recovery command", "repos/SkinyFlash/test/issues/4/comments?per_page=100", &comments) || len(comments) >= 100 {
		return fail("previous recovery command history is unavailable or unbounded")
	}
	found := false
	for _, comment := range comments {
		if comment.User.Login == "Lephiziel" && comment.User.ID == 177397428 && comment.Body == previousReconcile {
			found = true
		}
	}
	if !found {
		// An ambiguous POST is followed only by authoritative reads, never a
		// second command with another identity or a direct state-branch write.
		execute(r, "request trusted recovery of the expired previous claim", 30*time.Second, false,
			"gh", "api", "--method", "POST", "repos/SkinyFlash/test/issues/4/comments", "-f", "body="+previousReconcile)
	}
	deadline := time.Now().Add(3 * time.Minute)
	for {
		ctx, cancel = context.WithTimeout(context.Background(), 20*time.Second)
		s, _, _, err = backend.Read(ctx)
		cancel()
		if err == nil {
			if knownFixtureState(s, false) {
				r.Capabilities["previous_expired_claim_reconciled"] = true
				return true
			}
			if !knownPreviousClaimState(s) {
				return fail("coordinator recovery produced unexpected state; no new run may start")
			}
		}
		if time.Now().After(deadline) {
			return fail("trusted coordinator did not reconcile the previous expired claim")
		}
		time.Sleep(5 * time.Second)
	}
}
