package cli

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/agent/codex"
	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/task"
)

func TestCandidateDigestBindsImmutableIssueContent(t *testing.T) {
	candidate := task.Candidate{
		Number: 17, State: "open", Title: "Original", Body: "acceptance criteria",
		Labels: []string{"agent-ready"}, Criteria: []string{"must pass"},
	}
	digest := task.SnapshotCandidate("owner/repo", candidate).CandidateSHA256
	changed := candidate
	changed.Body = "changed after selection"
	if digest == task.SnapshotCandidate("owner/repo", changed).CandidateSHA256 {
		t.Fatal("candidate digest did not bind issue body")
	}
	changed = candidate
	changed.Criteria = []string{"different criteria"}
	if digest == task.SnapshotCandidate("owner/repo", changed).CandidateSHA256 {
		t.Fatal("candidate digest did not bind extracted acceptance criteria")
	}
}

func TestReviewTaskIncludesIssueBodyAndAcceptanceCriteria(t *testing.T) {
	scope := selectedScope{
		TaskID:      "github:owner/repo#17",
		IssueNumber: 17,
		Title:       "Original",
		Body:        "Only README.md may change.\n\n## Acceptance Criteria\n- Add the exact marker.",
		Criteria:    []string{"README.md contains the exact line: `acceptance-marker`"},
	}
	got := scope.reviewTask()
	for _, want := range []string{
		scope.TaskID, scope.Title, scope.Body, scope.Criteria[0],
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("independent review task omitted %q: %q", want, got)
		}
	}
}

func TestNormalizeCodexErrorsForNonImplementationPhases(t *testing.T) {
	tests := []struct {
		provider error
		runtime  error
	}{
		{codex.ErrQuota, orchestrator.ErrQuota},
		{codex.ErrAuthentication, orchestrator.ErrAuthentication},
		{codex.ErrUnsupported, orchestrator.ErrCapability},
	}
	for _, test := range tests {
		if got := normalizeCodexError(test.provider); !errors.Is(got, test.runtime) {
			t.Errorf("normalizeCodexError(%v) = %v; want %v", test.provider, got, test.runtime)
		}
	}
}

func TestAuthoritativeLeaseValidationAllowsRecordedPublicationRetry(t *testing.T) {
	saved := coordinator.Lease{
		LeaseID: "lease_0123456789abcdef0123456789abcdef",
		TaskID:  "github:owner/repo#17", RunID: "run_0123456789abcdef0123456789abcdef",
		Holder:     coordinator.Holder{GitHubLogin: "alice", GitHubUserID: 123},
		Generation: 2, BaseSHA: strings.Repeat("a", 40), BaseRef: "main",
		PolicyDigest: "sha256:" + strings.Repeat("b", 64),
	}
	resultSHA := strings.Repeat("c", 40)
	state := coordinator.EmptyState()
	state.Published[41] = coordinator.PullRequest{
		Number: 41, TaskID: saved.TaskID, RunID: saved.RunID, LeaseID: saved.LeaseID,
		Generation: saved.Generation, HolderUserID: saved.Holder.GitHubUserID,
		BaseSHA: saved.BaseSHA, BaseRef: saved.BaseRef,
		PolicyDigest: saved.PolicyDigest, ResultCommit: resultSHA,
	}
	checkpoint, err := json.Marshal(map[string]any{
		"verification_result": map[string]any{
			"passed": true, "data": map[string]string{"candidate_sha": resultSHA},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !authoritativeLeaseMatches(state, time.Now(), saved, checkpoint) {
		t.Fatal("recorded publication after lease consumption must be resumable")
	}
	state.Published[41] = coordinator.PullRequest{
		Number: 41, TaskID: saved.TaskID, RunID: saved.RunID, LeaseID: saved.LeaseID,
		Generation: saved.Generation, HolderUserID: saved.Holder.GitHubUserID,
		BaseSHA: saved.BaseSHA, BaseRef: saved.BaseRef,
		PolicyDigest: saved.PolicyDigest, ResultCommit: strings.Repeat("d", 40),
	}
	if authoritativeLeaseMatches(state, time.Now(), saved, checkpoint) {
		t.Fatal("publication with a different immutable result must not validate")
	}
}

func TestRuntimePreparerRejectsMutatedCandidateBeforeSideEffects(t *testing.T) {
	taskID := "github:owner/repo#17"
	selection := orchestrator.Selection{
		TaskID: taskID,
		Lease:  json.RawMessage(`{"run_id":"run_0123456789abcdef0123456789abcdef","task_id":"github:owner/repo#17"}`),
		Scope:  json.RawMessage(`{"task_id":"github:owner/repo#17","issue_number":17,"title":"selected","body":"changed","acceptance_criteria":["criterion"],"candidate_sha256":"` + strings.Repeat("0", 64) + `"}`),
	}
	_, err := (runtimePreparer{}).Prepare(context.Background(), selection, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid acceptance criteria") {
		t.Fatalf("mutated selected candidate was not rejected before side effects: %v", err)
	}
}
