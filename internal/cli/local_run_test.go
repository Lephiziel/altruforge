package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/workspace"
	"github.com/spf13/cobra"
)

func TestLocalRecoveryIdentityRejectsChangedBasePolicyAndRepository(t *testing.T) {
	const base = "0123456789abcdef0123456789abcdef01234567"
	const policy = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	current := workspace.LocalResult{Repository: "example/project", BaseCommit: base}
	tests := []struct {
		name       string
		repository string
		base       string
		policy     string
		want       bool
	}{
		{name: "unchanged", repository: "example/project", base: base, policy: policy, want: true},
		{name: "changed repository", repository: "example/other", base: base, policy: policy},
		{name: "changed base", repository: "example/project", base: "1123456789abcdef0123456789abcdef01234567", policy: policy},
		{name: "changed policy", repository: "example/project", base: base, policy: "1123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := localRecoveryIdentityMatches(current, test.repository, test.base, policy, test.policy)
			if got != test.want {
				t.Fatalf("recovery identity match=%t, want %t", got, test.want)
			}
		})
	}
}

func TestLocalCandidateDiffIsBoundToVerifiedCommit(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "local repo")
	localGitFixture(t, repo, "init", "-b", "main")
	localGitFixture(t, repo, "config", "user.name", "Fixture")
	localGitFixture(t, repo, "config", "user.email", "fixture@example.invalid")
	file := filepath.Join(repo, "change.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	localGitFixture(t, repo, "add", ".")
	localGitFixture(t, repo, "commit", "-m", "base")
	base := strings.TrimSpace(localGitFixture(t, repo, "rev-parse", "HEAD"))
	if err := os.WriteFile(file, []byte("candidate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	localGitFixture(t, repo, "add", ".")
	localGitFixture(t, repo, "commit", "-m", "candidate")
	candidate := strings.TrimSpace(localGitFixture(t, repo, "rev-parse", "HEAD"))
	verification := orchestrator.Verification{Passed: true, Data: json.RawMessage(`{"candidate_sha":"` + candidate + `","candidate_tree_digest":"sha256:` + strings.Repeat("a", 64) + `","review":{"blocked":false}}`)}
	path, err := writeLocalCandidateDiff(context.Background(), repo, base, verification)
	if err != nil {
		t.Fatal(err)
	}
	diff, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(diff, []byte("+candidate")) {
		t.Fatalf("inspectable diff=%q err=%v", diff, err)
	}
	localGitFixture(t, repo, "checkout", "--detach", base)
	if _, err = writeLocalCandidateDiff(context.Background(), repo, base, verification); err == nil {
		t.Fatal("changed HEAD was accepted as the previously verified candidate")
	}
}

func localGitFixture(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, output)
	}
	return string(output)
}

func TestLocalPolicyInstructionsRemainPinnedWithDirtySource(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	localGitFixture(t, repo, "init", "-b", "main")
	localGitFixture(t, repo, "config", "user.name", "Fixture")
	localGitFixture(t, repo, "config", "user.email", "fixture@example.invalid")
	manifestBytes, err := os.ReadFile(filepath.Join("..", "..", "examples", "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(repo, ".altruforge"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(repo, ".altruforge", "project.yaml"), manifestBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("pinned instructions\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(repo, ".altruforge", "instructions.md"), []byte("additional pinned instructions\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	localGitFixture(t, repo, "add", ".")
	localGitFixture(t, repo, "commit", "-m", "policy base")
	base := strings.TrimSpace(localGitFixture(t, repo, "rev-parse", "HEAD"))

	pinned, err := loadLocalPinnedPolicy(context.Background(), repo, base, manifestBytes, manifest.ContributorLimits{MaxDurationSeconds: 900, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(repo, "AGENTS.md"), []byte("uncommitted hostile instructions\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	afterDirty, err := loadLocalPinnedPolicy(context.Background(), repo, base, manifestBytes, manifest.ContributorLimits{MaxDurationSeconds: 900, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}
	if afterDirty.PolicyDigest != pinned.PolicyDigest || afterDirty.Instructions["AGENTS.md"] != "pinned instructions\n" {
		t.Fatalf("dirty source changed pinned local policy: before=%s after=%s instructions=%q", pinned.PolicyDigest, afterDirty.PolicyDigest, afterDirty.Instructions["AGENTS.md"])
	}
}

func TestLocalResumeBeforePreparedCheckpointFinishesFromRecoveredWorkspace(t *testing.T) {
	configDir := t.TempDir()
	const runID = "run_5123456789abcdef0123456789abcdef"
	workspacePath := localResumeWorkspacePath("", configDir, runID)
	localGitFixture(t, workspacePath, "init", "-b", "main")
	localGitFixture(t, workspacePath, "config", "user.name", "Fixture")
	localGitFixture(t, workspacePath, "config", "user.email", "fixture@example.invalid")
	file := filepath.Join(workspacePath, "change.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	localGitFixture(t, workspacePath, "add", ".")
	localGitFixture(t, workspacePath, "commit", "-m", "base")
	base := strings.TrimSpace(localGitFixture(t, workspacePath, "rev-parse", "HEAD"))
	if err := os.WriteFile(file, []byte("candidate\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	localGitFixture(t, workspacePath, "add", ".")
	localGitFixture(t, workspacePath, "commit", "-m", "candidate")
	candidate := strings.TrimSpace(localGitFixture(t, workspacePath, "rev-parse", "HEAD"))

	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "resume.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	run, err := db.CreateLocalWithLimits(ctx, runID, time.Minute, 2)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []store.State{store.Preflighting, store.Selecting, store.Preparing, store.Implementing, store.Verifying} {
		run, err = db.Transition(ctx, runID, state, string(state), "run.state_changed", json.RawMessage(`{"state":"fixture"}`))
		if err != nil {
			t.Fatal(err)
		}
	}
	run, err = db.Transition(ctx, runID, store.Paused, "simulated-restart", "run.state_changed", json.RawMessage(`{"state":"paused"}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []store.State{store.Preflighting, store.Selecting, store.Preparing, store.Implementing, store.Verifying} {
		run, err = db.Transition(ctx, runID, state, "recovery-"+string(state), "run.state_changed", json.RawMessage(`{"state":"fixture-recovered"}`))
		if err != nil {
			t.Fatal(err)
		}
	}
	recoveredPath := localResumeWorkspacePath("", configDir, runID)
	if recoveredPath != workspacePath {
		t.Fatalf("empty prepared checkpoint did not resolve the run workspace: %q", recoveredPath)
	}
	outcome := orchestrator.Outcome{
		Run:          run,
		Prepared:     orchestrator.Prepared{Workspace: recoveredPath, Base: base, ExecutorID: "fixture"},
		Verification: orchestrator.Verification{Passed: true, Data: json.RawMessage(`{"candidate_sha":"` + candidate + `","candidate_tree_digest":"sha256:` + strings.Repeat("a", 64) + `","review":{"blocked":false}}`)},
	}
	cmd := &cobra.Command{}
	cmd.SetContext(ctx)
	if err = finishResumedLocalCandidate(cmd, db, outcome, recoveredPath, "example/project", "local:fixture", true); err != nil {
		t.Fatal(err)
	}
	persisted, err := db.Get(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.State != store.CandidateReady {
		t.Fatalf("recovered candidate state=%s, want candidate_ready", persisted.State)
	}
}

func TestLocalCandidatePersistsReviewEvidenceDiffAndNoPublicationRights(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "local-candidate.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const runID = "run_4123456789abcdef0123456789abcdef"
	run, err := db.CreateLocalWithLimits(ctx, runID, 2*time.Minute, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i, state := range []store.State{store.Preflighting, store.Selecting, store.Preparing, store.Implementing, store.Verifying} {
		run, err = db.Transition(ctx, runID, state, string(rune('a'+i)), "run.state_changed", json.RawMessage(`{"state":"fixture"}`))
		if err != nil {
			t.Fatal(err)
		}
	}
	const candidateSHA = "0123456789abcdef0123456789abcdef01234567"
	const treeDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	outcome := orchestrator.Outcome{
		Run: run,
		Prepared: orchestrator.Prepared{
			Base: "1123456789abcdef0123456789abcdef01234567", Policy: "sha256:" + treeDigest[7:],
			ExecutorID: "registry.example/executor@sha256:" + treeDigest[7:],
		},
		Verification: orchestrator.Verification{Passed: true, Data: json.RawMessage(`{"candidate_sha":"` + candidateSHA + `","candidate_tree_digest":"` + treeDigest + `","review":{"blocked":false,"summary":"fixture review"}}`)},
	}
	var stdout bytes.Buffer
	cmd := &cobra.Command{}
	cmd.SetOut(&stdout)
	cmd.SetContext(ctx)
	if err = outputLocalCandidate(cmd, db, outcome, "example/project", "local:fixture", "/tmp/local-candidate.diff", true); err != nil {
		t.Fatal(err)
	}
	persisted, err := db.Get(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.State != store.CandidateReady {
		t.Fatalf("run state = %s, want candidate_ready after evidence persistence", persisted.State)
	}
	events, err := db.Events(ctx, runID, 0)
	if err != nil {
		t.Fatal(err)
	}
	checkpointSequence, candidateStateSequence := int64(0), int64(0)
	for _, event := range events {
		switch event.Type {
		case "checkpoint.saved":
			if event.Sequence > checkpointSequence {
				checkpointSequence = event.Sequence
			}
		case "run.state_changed":
			if strings.Contains(string(event.Data), `"candidate_ready"`) {
				candidateStateSequence = event.Sequence
			}
		}
	}
	if checkpointSequence == 0 || candidateStateSequence <= checkpointSequence {
		t.Fatalf("candidate terminal state was not committed after its evidence checkpoint: events=%+v", events)
	}
	var checkpoint struct {
		Candidate struct {
			CandidateID           string          `json:"candidate_id"`
			ReviewStatus          string          `json:"review_status"`
			DiffPath              string          `json:"diff_path"`
			PublicationAuthorized bool            `json:"publication_authorized"`
			Evidence              json.RawMessage `json:"check_evidence"`
		} `json:"local_candidate"`
	}
	if err = json.Unmarshal(persisted.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if checkpoint.Candidate.CandidateID != "git:"+candidateSHA || checkpoint.Candidate.ReviewStatus != "independent_review_passed" ||
		checkpoint.Candidate.DiffPath != "/tmp/local-candidate.diff" || checkpoint.Candidate.PublicationAuthorized ||
		len(checkpoint.Candidate.Evidence) == 0 {
		t.Fatalf("local candidate evidence was not persisted safely: %s", persisted.Checkpoint)
	}
	if err = invalidateExistingLocalRun(ctx, db, persisted); err != nil {
		t.Fatal(err)
	}
	persisted, err = db.Get(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	var invalidated struct {
		Candidate struct {
			Invalidated bool   `json:"invalidated"`
			Reason      string `json:"invalidation_reason"`
		} `json:"local_candidate"`
	}
	if err = json.Unmarshal(persisted.Checkpoint, &invalidated); err != nil ||
		!invalidated.Candidate.Invalidated || invalidated.Candidate.Reason != "explicit_retry" {
		t.Fatalf("explicit candidate invalidation was not persisted: %s (%v)", persisted.Checkpoint, err)
	}
}
