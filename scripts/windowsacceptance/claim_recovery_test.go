package main

import (
	"testing"

	"github.com/Lephiziel/altruforge/internal/coordinator"
)

func previousClaimState() coordinator.State {
	s := testFixtureState()
	l := coordinator.Lease{LeaseID: previousLeaseID, TaskID: previousTaskID, RunID: previousRunID, Generation: 2,
		Holder:  coordinator.Holder{GitHubLogin: "Lephiziel", GitHubUserID: 177397428},
		BaseSHA: fixtureBase, BaseRef: "main", PolicyDigest: fixturePolicy, StateCommit: "3575358393408db4a9ca4ebcc38ea809a45ece29"}
	s.Leases[previousTaskID], s.Reservations[previousTaskID] = l, l
	return s
}

func TestPreviousClaimRecoveryCannotTargetAnotherLeaseOrActor(t *testing.T) {
	if !knownPreviousClaimState(previousClaimState()) {
		t.Fatal("known failed claim rejected")
	}
	for _, mutate := range []func(*coordinator.Lease){
		func(l *coordinator.Lease) { l.RunID = "other" },
		func(l *coordinator.Lease) { l.Generation++ },
		func(l *coordinator.Lease) { l.Holder.GitHubUserID++ },
		func(l *coordinator.Lease) { l.PolicyDigest = "changed" },
		func(l *coordinator.Lease) { l.BaseSHA = "changed" },
	} {
		s := previousClaimState()
		l := s.Leases[previousTaskID]
		mutate(&l)
		s.Leases[previousTaskID], s.Reservations[previousTaskID] = l, l
		if knownPreviousClaimState(s) {
			t.Fatal("changed lease allowed recovery")
		}
	}
	s := previousClaimState()
	s.Leases["github:other/repo#1"] = coordinator.Lease{}
	if knownPreviousClaimState(s) {
		t.Fatal("another active lease allowed recovery")
	}
}
