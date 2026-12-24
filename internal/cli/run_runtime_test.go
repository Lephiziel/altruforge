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
	"github.com/Lephiziel/altruforge/internal/publish"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/task"
	"github.com/Lephiziel/altruforge/internal/verify"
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

func TestPublicationEvidenceRendersPilotShapedPRDescription(t *testing.T) {
	runID := "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	taskID := "github:owner/repo#8"
	base := strings.Repeat("1", 40)
	result := strings.Repeat("2", 40)
	policy := "sha256:" + strings.Repeat("a", 64)
	tree := "sha256:" + strings.Repeat("b", 64)
	issueDigest := strings.Repeat("c", 64)
	scope := selectedScope{
		TaskID: taskID, IssueNumber: 8, Title: "Pilot acceptance quality",
		Body:   "This private body is retained locally, not copied into the PR.",
		Labels: []string{"agent-ready", "internal-label"},
		Criteria: []string{
			"Add pilot-shaped acceptance evidence.\nKeep the review readable.",
			"Preserve immutable commit identity.",
		},
		CandidateSHA256: issueDigest, Reason: "internal ranking metadata",
	}
	lease, err := json.Marshal(coordinator.Lease{
		LeaseID: "lease_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Generation: 3,
		Holder:  coordinator.Holder{GitHubUserID: 7, GitHubLogin: "contributor"},
		BaseSHA: base, BaseRef: "main",
	})
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := json.Marshal(preparedRuntimeData{
		Repository: "owner/repo", Fork: "contributor/repo", Scope: scope,
	})
	if err != nil {
		t.Fatal(err)
	}
	verification, err := json.Marshal(verify.Result{
		CandidateSHA: result, CandidateTreeDigest: tree, PolicySHA: policy,
		Review: verify.ReviewResult{Summary: "Pilot-shaped result is ready for human review."},
		Checks: []verify.CheckResult{{ID: "go-test", Required: true, ExitCode: intPointer(0), Passed: true}},
	})
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := publicationEvidence(orchestrator.Outcome{
		Run:          store.Run{ID: runID},
		Selection:    orchestrator.Selection{TaskID: taskID, Lease: lease},
		Prepared:     orchestrator.Prepared{Workspace: "/tmp/pilot", Policy: policy, Data: prepared},
		Verification: orchestrator.Verification{Passed: true, Data: verification},
	})
	if err != nil {
		t.Fatal(err)
	}
	var preserved selectedScope
	if err = json.Unmarshal([]byte(evidence.Scope), &preserved); err != nil {
		t.Fatal(err)
	}
	if preserved.Body != scope.Body || strings.Join(preserved.Labels, ",") != strings.Join(scope.Labels, ",") ||
		preserved.Reason != scope.Reason || preserved.CandidateSHA256 != issueDigest {
		t.Fatal("publication evidence did not preserve the complete selected issue snapshot locally")
	}
	body, err := publish.RenderDescription(evidence)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"[github:owner/repo#8](https://github.com/owner/repo/issues/8)",
		"Pilot-shaped result is ready for human review.",
		"1. Add pilot-shaped acceptance evidence.",
		"> Keep the review readable.",
		"2. Preserve immutable commit identity.",
		"Issue snapshot digest: `sha256:" + issueDigest + "`",
		"Base commit: " + base, "Immutable result commit: " + result,
		"Result tree digest: " + tree, "Policy digest: " + policy,
		"Run: " + runID, "AI assistance:",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered PR description omitted %q:\n%s", want, body)
		}
	}
	for _, forbidden := range []string{"This private body", "internal-label", "internal ranking metadata"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("private issue selection data leaked (%q):\n%s", forbidden, body)
		}
	}
}

func intPointer(value int) *int { return &value }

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
