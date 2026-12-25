package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/publish"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/spf13/cobra"
)

func TestCandidateDiffUsesImmutableResultNotMutableWorkspace(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "test")
	file := filepath.Join(dir, "candidate.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("candidate.txt diff=af07\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("config", "diff.af07.textconv", "echo HIDDEN_BY_TEXTCONV")
	run("config", "diff.af07.cachetextconv", "false")
	run("add", "candidate.txt")
	run("add", ".gitattributes")
	run("commit", "-qm", "base")
	base := run("rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("reviewed result\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "candidate.txt")
	run("commit", "-qm", "result")
	result := run("rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("unreviewed workspace mutation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "candidate.txt")
	run("commit", "-qm", "replacement object")
	replacement := run("rev-parse", "HEAD")
	run("replace", result, replacement)
	diff, err := candidateDiff(context.Background(), publish.Evidence{Workspace: dir, BaseSHA: base, ResultSHA: result})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+reviewed result") || strings.Contains(diff, "unreviewed workspace mutation") ||
		strings.Contains(diff, "HIDDEN_BY_TEXTCONV") || strings.Contains(diff, "replacement object") {
		t.Fatalf("review diff did not match immutable result: %q", diff)
	}
}

func TestCandidateDiffDoesNotRunPromisorHelperForMissingBlob(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "test")
	file := filepath.Join(dir, "candidate.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "candidate.txt")
	run("commit", "-qm", "base")
	base := run("rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("result with promisor blob\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "candidate.txt")
	run("commit", "-qm", "result")
	result := run("rev-parse", "HEAD")
	baseTree := run("rev-parse", base+"^{tree}")
	resultTree := run("rev-parse", result+"^{tree}")
	blob := run("rev-parse", result+":candidate.txt")
	blobPath := filepath.Join(dir, ".git", "objects", blob[:2], blob[2:])
	if err := os.Remove(blobPath); err != nil {
		t.Fatalf("remove loose result blob %s: %v", blob, err)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	run("config", "extensions.partialClone", "origin")
	run("config", "remote.origin.promisor", "true")
	run("config", "remote.origin.url", "file:///no-such-af07-promisor")
	run("config", "remote.origin.uploadpack", executable)
	marker := filepath.Join(t.TempDir(), "promisor-helper-ran")
	t.Setenv("ALTRUFORGE_TEST_PROMISOR_HELPER_MARKER", marker)

	if runtime.GOOS != "windows" {
		unprotectedEnv := make([]string, 0)
		for _, entry := range isolatedGitEnvironment() {
			if entry != "GIT_NO_LAZY_FETCH=1" {
				unprotectedEnv = append(unprotectedEnv, entry)
			}
		}
		unprotected := exec.Command("git", "--no-replace-objects", "-C", dir, "diff",
			"--no-ext-diff", "--no-textconv", "--no-renames", "--binary", baseTree, resultTree, "--")
		unprotected.Env = unprotectedEnv
		if _, err = unprotected.Output(); err == nil {
			t.Fatal("fixture control unexpectedly read a missing promisor blob")
		}
		if _, err = os.Stat(marker); err != nil {
			t.Fatalf("fixture control did not execute its safe local promisor marker helper: %v", err)
		}
		if err = os.Remove(marker); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = candidateDiff(context.Background(), publish.Evidence{Workspace: dir, BaseSHA: base, ResultSHA: result}); err == nil {
		t.Fatal("review diff succeeded despite a missing result blob")
	}
	if _, err = os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("configured promisor helper ran during review (stat err=%v)", err)
	}
}

func TestFormatReviewExitCodeUsesNumericValue(t *testing.T) {
	code := 0
	if got := formatReviewExitCode(&code); got != "0" {
		t.Fatalf("exit code display = %q, want numeric 0", got)
	}
	if got := formatReviewExitCode(nil); got != "unobserved" {
		t.Fatalf("missing exit code display = %q", got)
	}
}

func TestSubmitAndCancelRaceWithFakeForgeInBothOrders(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	if err := os.MkdirAll(filepath.Join(config, "altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(config, "altruforge", "runs.sqlite")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	cancelFirstID := store.NewID()
	seedReviewCandidate(t, db, cancelFirstID)
	cancelFirst, err := db.Get(ctx, cancelFirstID)
	if err != nil {
		t.Fatal(err)
	}
	cancelEvidence, err := evidenceFromRun(cancelFirst)
	if err != nil {
		t.Fatal(err)
	}
	cancelConsent, err := publish.ConsentFor(cancelEvidence)
	if err != nil {
		t.Fatal(err)
	}
	cancelled, err := cancelWaitingPublication(ctx, db, cancelFirstID, "cancel_race_won")
	if err != nil || cancelled.State != store.Cancelled {
		t.Fatalf("cancel-first result=%+v err=%v", cancelled, err)
	}
	cancelForge := &raceTestForge{}
	cancelInspectCalls := 0
	cancelErr := submitReviewedPublicationWith(ctx, newPublicationTestCommand(), cancelFirstID, cancelConsent.Digest, true,
		publicationSubmitDependencies{
			inspect: func(context.Context, string) (selectionInput, error) {
				cancelInspectCalls++
				return publicationTestProject(), nil
			},
			publish: func(ctx context.Context, journal *store.Store, evidence publish.Evidence) (publish.Result, error) {
				return (publish.Publisher{Journal: journal, Authority: raceTestAuthority{}, Forge: cancelForge}).Publish(ctx, evidence)
			},
		})
	if cancelErr == nil || cancelInspectCalls != 0 || cancelForge.creates != 0 {
		t.Fatalf("submit after cancellation: err=%v inspect=%d PR creates=%d", cancelErr, cancelInspectCalls, cancelForge.creates)
	}

	submitFirstID := store.NewID()
	seedReviewCandidate(t, db, submitFirstID)
	submitRun, err := db.Get(ctx, submitFirstID)
	if err != nil {
		t.Fatal(err)
	}
	submitEvidence, err := evidenceFromRun(submitRun)
	if err != nil {
		t.Fatal(err)
	}
	submitConsent, err := publish.ConsentFor(submitEvidence)
	if err != nil {
		t.Fatal(err)
	}
	forge := &raceTestForge{}
	inspectEntered, continueSubmit := make(chan struct{}), make(chan struct{})
	submitDone := make(chan error, 1)
	go func() {
		submitDone <- submitReviewedPublicationWith(ctx, newPublicationTestCommand(), submitFirstID, submitConsent.Digest, true,
			publicationSubmitDependencies{
				inspect: func(context.Context, string) (selectionInput, error) {
					close(inspectEntered)
					<-continueSubmit
					return publicationTestProject(), nil
				},
				publish: func(ctx context.Context, journal *store.Store, evidence publish.Evidence) (publish.Result, error) {
					return (publish.Publisher{Journal: journal, Authority: raceTestAuthority{}, Forge: forge}).Publish(ctx, evidence)
				},
			})
	}()
	<-inspectEntered // submit now holds the shared run lock before consent is recorded.
	if _, err = cancelWaitingPublication(ctx, db, submitFirstID, "cancel_race_lost"); err == nil {
		close(continueSubmit)
		<-submitDone
		t.Fatal("cancellation succeeded while submit held the shared run lock")
	}
	close(continueSubmit)
	if err = <-submitDone; err != nil {
		t.Fatalf("submit-first publication failed: %v", err)
	}
	if forge.creates != 1 {
		t.Fatalf("submit-first Forge create count=%d, want 1", forge.creates)
	}
	if _, err = cancelWaitingPublication(ctx, db, submitFirstID, "cancel_after_publication"); err == nil {
		t.Fatal("cancellation succeeded after fake Forge created the PR")
	}
	published, err := db.Get(ctx, submitFirstID)
	if err != nil || published.State != store.AwaitingReview {
		t.Fatalf("submit-first run state=%s err=%v", published.State, err)
	}
}

type raceTestAuthority struct{}

func (raceTestAuthority) Authorize(context.Context, publish.Evidence) error { return nil }
func (raceTestAuthority) RecordPublished(context.Context, publish.Evidence, publish.PullRequest) error {
	return nil
}

type raceTestForge struct{ creates int }

func (f *raceTestForge) Find(context.Context, publish.Evidence) (publish.PullRequest, bool, error) {
	return publish.PullRequest{}, false, nil
}
func (f *raceTestForge) PushResult(context.Context, publish.Evidence, string) error { return nil }
func (f *raceTestForge) CreateDraft(_ context.Context, evidence publish.Evidence, _, _ string) (publish.PullRequest, error) {
	f.creates++
	return publish.PullRequest{
		Number: 8, URL: "https://github.com/owner/repo/pull/8", Draft: true, State: "open",
		HeadSHA: evidence.ResultSHA, Checks: "pending",
	}, nil
}

func newPublicationTestCommand() *cobra.Command {
	cmd := &cobra.Command{}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	return cmd
}

func publicationTestProject() selectionInput {
	return selectionInput{
		Repository: "owner/repo",
		Holder:     coordinator.Holder{GitHubUserID: 123, GitHubLogin: "contributor"},
		Policy: manifest.Effective{
			BaseCommit: strings.Repeat("1", 40), PolicyDigest: strings.Repeat("a", 64),
		},
	}
}

func seedReviewCandidate(t *testing.T, db *store.Store, id string) {
	t.Helper()
	seedAwaitingConsent(t, db, id)
	base, result, policy, tree := strings.Repeat("1", 40), strings.Repeat("2", 40), "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	taskID, leaseID := "github:owner/repo#42", "lease_"+strings.Repeat("a", 32)
	holder := coordinator.Holder{GitHubUserID: 123, GitHubLogin: "contributor"}
	scope := selectedScope{
		TaskID: taskID, IssueNumber: 42, Title: "Fix issue", Criteria: []string{"Fix the selected issue."},
		CandidateSHA256: strings.Repeat("c", 64),
	}
	scopeRaw, _ := json.Marshal(scope)
	leaseRaw, _ := json.Marshal(coordinator.Lease{
		SchemaVersion: "0.1", LeaseID: leaseID, TaskID: taskID, RunID: id, Holder: holder,
		Generation: 1, BaseSHA: base, BaseRef: "main", PolicyDigest: policy,
	})
	selected := orchestrator.Selection{TaskID: taskID, Title: scope.Title, Lease: leaseRaw, Scope: scopeRaw}
	data := preparedRuntimeData{
		RunID: id, Repository: "owner/repo", Fork: "contributor/repo", Holder: holder,
		Policy: manifest.Effective{BaseCommit: base, PolicyDigest: strings.TrimPrefix(policy, "sha256:")},
		Scope:  scope,
	}
	preparedData, _ := json.Marshal(data)
	verification := map[string]any{
		"passed": true,
		"data": map[string]any{
			"passed": true, "base_sha": base, "policy_sha": policy,
			"candidate_sha": result, "candidate_tree_digest": tree,
			"checks": []publish.Check{{ID: "tests", Required: true, ExitCode: intPointer(0), Passed: true}},
			"review": map[string]any{"blocked": false, "summary": "Independent review passed."},
		},
	}
	checkpoint, _ := json.Marshal(map[string]any{
		"task_id": taskID, "selection": selected, "base": base, "policy": policy,
		"workspace": t.TempDir(), "executor_identity": "fixture",
		"prepared_data": json.RawMessage(preparedData), "verification_result": verification,
	})
	if err := db.SaveCheckpoint(context.Background(), id, checkpoint, "verified-"+id); err != nil {
		t.Fatal(err)
	}
}

func seedAwaitingConsent(t *testing.T, db *store.Store, id string) {
	t.Helper()
	ctx := context.Background()
	if _, err := db.CreateWithLimits(ctx, id, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	for i, state := range []store.State{
		store.Preflighting, store.Selecting, store.Claiming, store.Preparing,
		store.Implementing, store.Verifying, store.AwaitingConsent,
	} {
		data, _ := json.Marshal(map[string]string{"state": string(state)})
		if _, err := db.Transition(ctx, id, state, fmt.Sprintf("seed-%s-%d", id, i), "run.state_changed", data); err != nil {
			t.Fatal(err)
		}
	}
}
