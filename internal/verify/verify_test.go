package verify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/executor"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/store"
)

type runnerFunc func(context.Context, []string, time.Duration) (int, bool, error)

func (f runnerFunc) Run(c context.Context, a []string, d time.Duration) (int, bool, error) {
	return f(c, a, d)
}

type snapshotFunc func(context.Context) (WorkspaceSnapshot, error)

func (f snapshotFunc) Snapshot(c context.Context) (WorkspaceSnapshot, error) { return f(c) }

type reviewerFunc func(context.Context, ReviewInput) (ReviewResult, error)

func (f reviewerFunc) Review(c context.Context, i ReviewInput) (ReviewResult, error) { return f(c, i) }

func TestChecksFailurePreventsReview(t *testing.T) {
	called := false
	v := testVerifier()
	v.Runner = runnerFunc(func(context.Context, []string, time.Duration) (int, bool, error) { return 1, false, nil })
	v.Review = reviewerFunc(func(context.Context, ReviewInput) (ReviewResult, error) {
		called = true
		return ReviewResult{Summary: "ok"}, nil
	})
	r, e := v.Verify(context.Background(), time.Second)
	if e != nil || r.Passed || called || r.Reason == "" {
		t.Fatalf("required failure not blocked: %+v %v", r, e)
	}
}
func TestPostCheckPolicyIsRevalidatedBeforeReview(t *testing.T) {
	v := testVerifier()
	pathCalls := 0
	v.Source = snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) {
		pathCalls++
		if pathCalls == 1 {
			return testSnapshot(), nil
		}
		return WorkspaceSnapshot{Paths: []string{"docs/out-of-scope.md"}, Diff: "changed", CandidateSHA: testSnapshot().CandidateSHA, TreeDigest: "sha256:" + strings.Repeat("c", 64), WorkspaceFingerprint: "sha256:" + strings.Repeat("c", 64)}, nil
	})
	reviewCalled := false
	v.Review = reviewerFunc(func(context.Context, ReviewInput) (ReviewResult, error) {
		reviewCalled = true
		return ReviewResult{Summary: "reviewed"}, nil
	})
	r, err := v.Verify(context.Background(), time.Second)
	if err != nil || r.Passed || r.Reason == "" || reviewCalled || len(r.Checks) != 1 {
		t.Fatalf("post-check policy violation was not rejected with evidence: %+v %v", r, err)
	}
}
func TestCheckMutationInvalidatesSourceSnapshot(t *testing.T) {
	v := testVerifier()
	diff := "original"
	v.Source = snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) {
		return WorkspaceSnapshot{Paths: []string{"src/main.go"}, Diff: diff, CandidateSHA: testSnapshot().CandidateSHA, TreeDigest: "sha256:" + strings.Repeat("c", 64), WorkspaceFingerprint: "sha256:" + strings.Repeat("c", 64)}, nil
	})
	v.Runner = runnerFunc(func(context.Context, []string, time.Duration) (int, bool, error) {
		diff = "mutated by check"
		return 0, false, nil
	})
	reviewCalled := false
	v.Review = reviewerFunc(func(context.Context, ReviewInput) (ReviewResult, error) {
		reviewCalled = true
		return ReviewResult{Summary: "reviewed"}, nil
	})
	r, err := v.Verify(context.Background(), time.Second)
	if err != nil || r.Passed || r.Reason != "check modified the source snapshot" || reviewCalled {
		t.Fatalf("check mutation was not rejected: %+v %v", r, err)
	}
}
func TestPolicyRejectsOutOfScopeAndVerifierChanges(t *testing.T) {
	for _, p := range []string{"docs/a.md", "internal/verify/verify.go", "internal/orchestrator/orchestrator.go", "internal/agent/codex/reviewer.go"} {
		v := testVerifier()
		v.Source = snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) {
			return WorkspaceSnapshot{Paths: []string{p}, Diff: "patch", CandidateSHA: testSnapshot().CandidateSHA, TreeDigest: "sha256:" + strings.Repeat("c", 64), WorkspaceFingerprint: "sha256:" + strings.Repeat("c", 64)}, nil
		})
		v.Runner = runnerFunc(func(context.Context, []string, time.Duration) (int, bool, error) {
			t.Fatal("ran out-of-policy command")
			return 0, false, nil
		})
		r, e := v.Verify(context.Background(), time.Second)
		if e != nil || r.Passed || r.Reason == "" {
			t.Fatalf("accepted %s: %+v %v", p, r, e)
		}
	}
}
func TestReviewBlockAndErrorFailClosed(t *testing.T) {
	v := testVerifier()
	v.Review = reviewerFunc(func(_ context.Context, i ReviewInput) (ReviewResult, error) {
		if i.Task != "task" || i.TaskID != "github:owner/repo#7" ||
			!reflect.DeepEqual(i.TaskCriteria, []string{"must pass"}) ||
			i.Diff != "patch" || !reflect.DeepEqual(i.ChangedPaths, []string{"src/main.go"}) ||
			i.CandidateSHA != testSnapshot().CandidateSHA || i.TreeDigest == "" ||
			len(i.Evidence) != 1 || i.Base == "" || i.PolicySHA == "" ||
			!i.ScopeVerified {
			t.Fatalf("incomplete review context: %+v", i)
		}
		return ReviewResult{Blocked: true, Summary: "finding"}, nil
	})
	r, e := v.Verify(context.Background(), time.Second)
	if e != nil || r.Passed || r.Reason == "" {
		t.Fatalf("review block ignored: %+v %v", r, e)
	}
	v.Review = reviewerFunc(func(context.Context, ReviewInput) (ReviewResult, error) { return ReviewResult{}, errors.New("offline") })
	if _, e = v.Verify(context.Background(), time.Second); e == nil {
		t.Fatal("review error must fail closed")
	}
}

func TestVerifierRejectsCandidateIdentityChangeBeforeReview(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*WorkspaceSnapshot)
	}{
		{
			name: "candidate commit",
			mutate: func(snapshot *WorkspaceSnapshot) {
				snapshot.CandidateSHA = "3333333333333333333333333333333333333333"
			},
		},
		{
			name: "candidate tree",
			mutate: func(snapshot *WorkspaceSnapshot) {
				snapshot.TreeDigest = "sha256:dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := testVerifier()
			snapshots := 0
			v.Source = snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) {
				snapshots++
				snapshot := testSnapshot()
				if snapshots > 1 {
					tc.mutate(&snapshot)
				}
				return snapshot, nil
			})
			reviewCalled := false
			v.Review = reviewerFunc(func(context.Context, ReviewInput) (ReviewResult, error) {
				reviewCalled = true
				return ReviewResult{Summary: "must not run"}, nil
			})
			result, err := v.Verify(context.Background(), time.Second)
			if err != nil || result.Passed || result.Reason != "check modified the source snapshot" || reviewCalled {
				t.Fatalf("changed candidate identity was not rejected before review: %+v %v called=%t", result, err, reviewCalled)
			}
		})
	}
}
func TestMissingEvidenceAndZeroChecksFailClosed(t *testing.T) {
	v := testVerifier()
	v.Runner = runnerFunc(func(context.Context, []string, time.Duration) (int, bool, error) {
		return 0, false, errors.New("no observed result")
	})
	r, e := v.Verify(context.Background(), time.Second)
	if e != nil || r.Passed || r.Checks[0].ExitCode != nil {
		t.Fatalf("missing evidence accepted: %+v %v", r, e)
	}
	v.Checks = nil
	if _, e = v.Verify(context.Background(), time.Second); e == nil {
		t.Fatal("empty check set accepted")
	}
}
func TestOrchestratorAdapterCarriesStructuredGate(t *testing.T) {
	a := OrchestratorAdapter{Build: func(context.Context, orchestrator.Prepared) (Verifier, error) { return testVerifier(), nil }}
	r, e := a.Verify(context.Background(), orchestrator.Prepared{}, time.Second)
	if e != nil || !r.Passed || !json.Valid(r.Data) {
		t.Fatalf("adapter lost gate: %+v %v", r, e)
	}
}
func TestOrchestratorAdapterPreservesCheckEvidenceWhenReviewErrors(t *testing.T) {
	v := testVerifier()
	v.Review = reviewerFunc(func(context.Context, ReviewInput) (ReviewResult, error) {
		return ReviewResult{}, errors.New("review unavailable")
	})
	a := OrchestratorAdapter{Build: func(context.Context, orchestrator.Prepared) (Verifier, error) { return v, nil }}
	got, err := a.Verify(context.Background(), orchestrator.Prepared{}, time.Second)
	if err == nil {
		t.Fatal("review error was not returned")
	}
	var result Result
	if !json.Valid(got.Data) || json.Unmarshal(got.Data, &result) != nil || got.Passed || len(result.Checks) != 1 {
		t.Fatalf("partial check evidence not retained: %+v, data=%s, err=%v", got, got.Data, err)
	}
}
func TestGenerateReportsForAllNonHandoffStatuses(t *testing.T) {
	now := time.Now().UTC()
	task := "github:org/repo#7"
	base := "1111111111111111111111111111111111111111"
	sha := "2222222222222222222222222222222222222222"
	lease := 1
	for _, state := range []store.State{store.Paused, store.NoWork, store.Blocked, store.Failed, store.Cancelled} {
		r := store.Run{ID: "run_00000000000000000000000000000000", State: state, CreatedAt: now, UpdatedAt: now}
		m := ReportMetadata{Repository: "org/repo", TaskID: &task, BaseSHA: base, PolicyDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ResultSHA: &sha, LeaseGeneration: &lease, Limitations: []string{}}
		if state == store.NoWork {
			m.TaskID = nil
		}
		got, e := GenerateReport(r, m)
		if e != nil {
			t.Fatalf("%s: %v", state, e)
		}
		if _, e = got.MarshalValidated(); e != nil {
			t.Fatal(e)
		}
	}
}
func TestGenerateAwaitingReviewRequiresStoredGate(t *testing.T) {
	now := time.Now().UTC()
	sha := "2222222222222222222222222222222222222222"
	task := "github:org/repo#7"
	lease := 1
	cp := json.RawMessage(`{"verification_result":{"passed":true,"data":{"passed":true,"base_sha":"1111111111111111111111111111111111111111","policy_sha":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","candidate_sha":"2222222222222222222222222222222222222222","candidate_tree_digest":"sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","checks":[{"id":"unit","required":true,"exit_code":0,"timed_out":false,"passed":true}],"review":{"blocked":false,"summary":"reviewed"}}}}`)
	r := store.Run{ID: "run_00000000000000000000000000000000", State: store.AwaitingReview, CreatedAt: now, UpdatedAt: now, Checkpoint: cp}
	treeDigest := "sha256:" + strings.Repeat("c", 64)
	m := ReportMetadata{Repository: "org/repo", TaskID: &task, BaseSHA: "1111111111111111111111111111111111111111", ResultSHA: &sha, ResultTreeDigest: &treeDigest, PolicyDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", LeaseGeneration: &lease, PullRequest: &PullRequestReport{URL: "https://github.com/org/repo/pull/7", Number: 7, Draft: true, HeadSHA: sha, UpstreamChecks: "pending"}, Limitations: []string{}, Execution: &ExecutionReport{ImageDigest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Platform: "linux/amd64"}}
	if _, e := GenerateReport(r, m); e != nil {
		t.Fatal(e)
	}
	r.Checkpoint = json.RawMessage(`{}`)
	if _, e := GenerateReport(r, m); e == nil {
		t.Fatal("unverified run generated successful handoff")
	}
}
func TestGenerateAwaitingConsentKeepsVerifiedCandidateWithoutPR(t *testing.T) {
	now := time.Now().UTC()
	sha := "2222222222222222222222222222222222222222"
	task := "github:org/repo#7"
	lease := 1
	tree := "sha256:" + strings.Repeat("c", 64)
	cp := json.RawMessage(`{"verification_result":{"passed":true,"data":{"passed":true,"base_sha":"1111111111111111111111111111111111111111","policy_sha":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","candidate_sha":"2222222222222222222222222222222222222222","candidate_tree_digest":"sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","checks":[{"id":"unit","required":true,"exit_code":0,"timed_out":false,"passed":true}],"review":{"blocked":false,"summary":"reviewed"}}}}`)
	run := store.Run{ID: "run_00000000000000000000000000000000", State: store.AwaitingConsent, CreatedAt: now, UpdatedAt: now, Checkpoint: cp}
	meta := ReportMetadata{
		Repository: "org/repo", TaskID: &task, BaseSHA: "1111111111111111111111111111111111111111",
		ResultSHA: &sha, ResultTreeDigest: &tree,
		PolicyDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", LeaseGeneration: &lease,
		PullRequest: &PullRequestReport{URL: "https://github.com/org/repo/pull/7", Number: 7, Draft: true, HeadSHA: sha, UpstreamChecks: "pending"},
		Limitations: []string{},
	}
	report, err := GenerateReport(run, meta)
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "awaiting_consent" || report.PullRequest != nil || report.ResultSHA == nil {
		t.Fatalf("awaiting_consent report implies publication or loses candidate identity: %+v", report)
	}
}
func TestGenerateAwaitingReviewRejectsDifferentVerifiedTree(t *testing.T) {
	now := time.Now().UTC()
	task := "github:org/repo#7"
	resultSHA := "2222222222222222222222222222222222222222"
	lease := 1
	verifiedTree := "sha256:" + strings.Repeat("c", 64)
	reportTree := "sha256:" + strings.Repeat("d", 64)
	cp := json.RawMessage(`{"verification_result":{"passed":true,"data":{"passed":true,"base_sha":"1111111111111111111111111111111111111111","policy_sha":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","candidate_sha":"2222222222222222222222222222222222222222","candidate_tree_digest":"sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","checks":[{"id":"unit","required":true,"exit_code":0,"timed_out":false,"passed":true}],"review":{"blocked":false,"summary":"reviewed"}}}}`)
	run := store.Run{ID: "run_00000000000000000000000000000000", State: store.AwaitingReview, CreatedAt: now, UpdatedAt: now, Checkpoint: cp}
	meta := ReportMetadata{
		Repository: "org/repo", TaskID: &task, BaseSHA: "1111111111111111111111111111111111111111",
		ResultSHA: &resultSHA, ResultTreeDigest: &reportTree,
		PolicyDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", LeaseGeneration: &lease,
		PullRequest: &PullRequestReport{URL: "https://github.com/org/repo/pull/7", Number: 7, Draft: true, HeadSHA: resultSHA, UpstreamChecks: "pending"},
		Limitations: []string{},
	}
	if verifiedTree == reportTree {
		t.Fatal("test setup requires different tree digests")
	}
	if _, err := GenerateReport(run, meta); err == nil {
		t.Fatal("report rebound passing verification evidence to a different candidate tree")
	}
}
func TestGenerateReportCannotRebindVerifiedCommitAToCommitB(t *testing.T) {
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "a@b.invalid")
	gt(t, d, "config", "user.name", "test")
	source := filepath.Join(d, "src", "main.go")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, d, "add", ".")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))

	if err := os.WriteFile(source, []byte("candidate A\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, d, "add", ".")
	gt(t, d, "commit", "-qm", "candidate A")
	commitA := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	treeA, err := (GitWorkspace{Dir: d, Base: base}).TreeDigest(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	reviewResult := Result{
		Passed: true, BaseSHA: base,
		PolicySHA:           "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		CandidateSHA:        commitA,
		CandidateTreeDigest: treeA,
		Checks:              []CheckResult{{ID: "unit", Required: true, ExitCode: intPtr(0), Passed: true}},
		Review:              ReviewResult{Summary: "reviewed candidate A"},
	}
	data, err := json.Marshal(reviewResult)
	if err != nil {
		t.Fatal(err)
	}
	verification, err := json.Marshal(struct {
		Passed bool            `json:"passed"`
		Data   json.RawMessage `json:"data"`
	}{true, data})
	if err != nil {
		t.Fatal(err)
	}
	checkpoint, err := json.Marshal(map[string]json.RawMessage{"verification_result": verification})
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(source, []byte("different candidate B\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, d, "add", ".")
	gt(t, d, "commit", "-qm", "candidate B")
	commitB := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	treeB, err := (GitWorkspace{Dir: d, Base: base}).TreeDigest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if commitA == commitB || treeA == treeB {
		t.Fatal("test candidates must differ by both commit and tree identity")
	}

	now := time.Now().UTC()
	task := "github:org/repo#7"
	lease := 1
	run := store.Run{ID: "run_00000000000000000000000000000000", State: store.AwaitingReview, CreatedAt: now, UpdatedAt: now, Checkpoint: checkpoint}
	meta := ReportMetadata{
		Repository: "org/repo", TaskID: &task, BaseSHA: base, ResultSHA: &commitB, ResultTreeDigest: &treeB,
		PolicyDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", LeaseGeneration: &lease,
		PullRequest: &PullRequestReport{URL: "https://github.com/org/repo/pull/7", Number: 7, Draft: true, HeadSHA: commitB, UpstreamChecks: "pending"},
		Limitations: []string{},
	}
	meta.ResultSHA = &commitA
	meta.ResultTreeDigest = &treeA
	meta.PullRequest.HeadSHA = commitA
	if _, err := GenerateReport(run, meta); err != nil {
		t.Fatalf("report rejected the exact commit and tree that were verified: %v", err)
	}
	meta.ResultSHA = &commitB
	meta.ResultTreeDigest = &treeB
	meta.PullRequest.HeadSHA = commitB
	if _, err := GenerateReport(run, meta); err == nil {
		t.Fatal("report accepted candidate B using verifier evidence persisted for candidate A")
	}
	meta.ResultTreeDigest = &treeA
	if _, err := GenerateReport(run, meta); err == nil {
		t.Fatal("report accepted candidate B by pairing its SHA with candidate A's tree digest")
	}
}

func TestConvertedCheckoutKeepsReportDigestBoundToCandidateTree(t *testing.T) {
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "a@b.invalid")
	gt(t, d, "config", "user.name", "test")
	source := filepath.Join(d, "src", "main.go")
	if err := os.MkdirAll(filepath.Dir(source), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, d, "add", ".")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))

	candidate := []byte("package main\n\nfunc main() {}\n")
	if err := os.WriteFile(source, candidate, 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, d, "add", ".")
	gt(t, d, "commit", "-qm", "candidate")
	candidateSHA := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	gitWorkspace := GitWorkspace{Dir: d, Base: base}
	lfSnapshot, err := gitWorkspace.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	verifyWorkspace := func() Result {
		t.Helper()
		v := testVerifier()
		v.Base = base
		v.Source = gitWorkspace
		// This tests checkout content, not deadlines. Allow bounded room for
		// repeated native Git startup on loaded Windows runners.
		result, verifyErr := v.Verify(context.Background(), 10*time.Second)
		if verifyErr != nil || !result.Passed {
			t.Fatalf("verification failed: result=%+v err=%v", result, verifyErr)
		}
		return result
	}
	generateAwaitingReview := func(result Result) error {
		t.Helper()
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		verification, err := json.Marshal(struct {
			Passed bool            `json:"passed"`
			Data   json.RawMessage `json:"data"`
		}{result.Passed, data})
		if err != nil {
			return err
		}
		checkpoint, err := json.Marshal(struct {
			Verification json.RawMessage `json:"verification_result"`
		}{verification})
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		taskID, lease := "github:org/repo#7", 1
		reportTree := result.CandidateTreeDigest
		run := store.Run{
			ID: "run_00000000000000000000000000000000", State: store.AwaitingReview,
			CreatedAt: now, UpdatedAt: now, Checkpoint: checkpoint,
		}
		meta := ReportMetadata{
			Repository: "org/repo", TaskID: &taskID, BaseSHA: base,
			ResultSHA: &candidateSHA, ResultTreeDigest: &reportTree,
			PolicyDigest:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
			LeaseGeneration: &lease,
			PullRequest: &PullRequestReport{
				URL: "https://github.com/org/repo/pull/7", Number: 7,
				Draft: true, HeadSHA: candidateSHA, UpstreamChecks: "pending",
			},
			Limitations: []string{},
			Execution:   &ExecutionReport{ImageDigest: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Platform: "linux/amd64"},
		}
		_, err = GenerateReport(run, meta)
		return err
	}

	lfResult := verifyWorkspace()
	if lfResult.CandidateTreeDigest != lfSnapshot.TreeDigest {
		t.Fatalf("verified LF digest=%s, snapshot digest=%s", lfResult.CandidateTreeDigest, lfSnapshot.TreeDigest)
	}
	if err := generateAwaitingReview(lfResult); err != nil {
		t.Fatalf("LF candidate report rejected: %v", err)
	}

	gt(t, d, "config", "core.autocrlf", "true")
	if err := os.WriteFile(source, bytes.ReplaceAll(candidate, []byte("\n"), []byte("\r\n")), 0600); err != nil {
		t.Fatal(err)
	}
	crlfSnapshot, err := gitWorkspace.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if crlfSnapshot.TreeDigest != lfSnapshot.TreeDigest {
		t.Fatalf("converted checkout changed candidate digest: LF=%s CRLF=%s", lfSnapshot.TreeDigest, crlfSnapshot.TreeDigest)
	}
	if crlfSnapshot.WorkspaceFingerprint == lfSnapshot.WorkspaceFingerprint {
		t.Fatal("raw workspace fingerprint did not distinguish LF and CRLF bytes")
	}
	crlfResult := verifyWorkspace()
	if crlfResult.CandidateTreeDigest != lfResult.CandidateTreeDigest {
		t.Fatalf("LF/CRLF verifier digests differ: %s vs %s", lfResult.CandidateTreeDigest, crlfResult.CandidateTreeDigest)
	}
	if err := generateAwaitingReview(crlfResult); err != nil {
		t.Fatalf("CRLF candidate report rejected with immutable tree digest: %v", err)
	}
}

func TestGenerateAwaitingReviewRejectsRequiredCheckMarkedFailedEvenWithZeroExit(t *testing.T) {
	now := time.Now().UTC()
	sha := "2222222222222222222222222222222222222222"
	task := "github:org/repo#7"
	lease := 1
	r := store.Run{
		ID: "run_00000000000000000000000000000000", State: store.AwaitingReview,
		CreatedAt: now, UpdatedAt: now,
		Checkpoint: json.RawMessage(`{"verification_result":{"passed":true,"data":{"passed":true,"checks":[{"id":"unit","required":true,"exit_code":0,"timed_out":false,"passed":false}],"review":{"blocked":false,"summary":"reviewed"}}}}`),
	}
	m := ReportMetadata{
		Repository: "org/repo", TaskID: &task,
		BaseSHA: "1111111111111111111111111111111111111111", ResultSHA: &sha,
		PolicyDigest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", LeaseGeneration: &lease,
		PullRequest: &PullRequestReport{URL: "https://github.com/org/repo/pull/7", Number: 7, Draft: true, HeadSHA: sha, UpstreamChecks: "pending"},
		Limitations: []string{},
	}
	if _, err := GenerateReport(r, m); err == nil {
		t.Fatal("required check marked failed must block an awaiting_review report even when its exit code is zero")
	}
}
func TestReportRejectsPullRequestHeadDifferentFromResultSHA(t *testing.T) {
	now := time.Now().UTC()
	task := "github:org/repo#7"
	resultSHA := "2222222222222222222222222222222222222222"
	headSHA := "3333333333333333333333333333333333333333"
	lease := 1
	r := Report{
		SchemaVersion: "0.1", RunID: "run_00000000000000000000000000000000",
		Status: string(store.AwaitingReview), Repository: "org/repo", TaskID: &task,
		StartedAt: now, FinishedAt: now,
		BaseSHA: "1111111111111111111111111111111111111111", ResultSHA: &resultSHA,
		ResultTreeDigest: stringPtr("sha256:" + strings.Repeat("c", 64)),
		PolicyDigest:     "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		LeaseGeneration:  &lease, Checks: []CheckResult{{ID: "unit", Required: true, ExitCode: intPtr(0), Passed: true}},
		Review:      ReviewReport{Status: "passed", Summary: "reviewed"},
		PullRequest: &PullRequestReport{URL: "https://github.com/org/repo/pull/7", Number: 7, Draft: true, HeadSHA: headSHA, UpstreamChecks: "pending"},
		Usage:       UsageReport{Available: false}, Summary: "handoff", Limitations: []string{},
	}
	if _, err := r.MarshalValidated(); err == nil {
		t.Fatal("report accepted PR head that differs from the verified result SHA")
	}
}

func intPtr(v int) *int          { return &v }
func stringPtr(v string) *string { return &v }
func TestDockerIntegrationExecutorRunner(t *testing.T) {
	if os.Getenv("ALTRUFORGE_DOCKER_INTEGRATION") != "1" {
		t.Skip("set ALTRUFORGE_DOCKER_INTEGRATION=1 for live Docker test")
	}
	ex := executor.Executor{Docker: os.Getenv("ALTRUFORGE_DOCKER_CLI")}
	policy := manifest.Execution{Backend: "docker", Image: "busybox:1.36.1", Platform: "linux/" + runtime.GOARCH, Network: manifest.Network{Mode: "deny", AllowHosts: []string{}}, CPUs: .5, MemoryMB: 512}
	prepared, e := ex.Prepare(context.Background(), policy, func(context.Context, executor.Identity) error { return nil })
	if e != nil {
		t.Fatal(e)
	}
	w, e := executor.PrepareWorkspace(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer w.Cleanup()
	r := ExecutorRunner{Executor: ex, Workspace: w, Prepared: prepared, TaskID: "github:owner/repo#17"}
	code, to, e := r.Run(context.Background(), []string{"sh", "-c", "printf integration-check"}, 30*time.Second)
	if e != nil || code != 0 || to {
		t.Fatalf("pass result: %d %v %v", code, to, e)
	}
	code, to, e = r.Run(context.Background(), []string{"sh", "-c", "exit 17"}, 30*time.Second)
	if e != nil || code != 17 || to {
		t.Fatalf("failure result: %d %v %v", code, to, e)
	}
	code, to, e = r.Run(context.Background(), []string{"sh", "-c", "[ \"$ALTRUFORGE_TASK_ID\" = 'github:owner/repo#17' ]"}, 30*time.Second)
	if e != nil || code != 0 || to {
		t.Fatalf("trusted task identity was not passed to check: %d %v %v", code, to, e)
	}
}

func TestTaskIdentityEnvironment(t *testing.T) {
	tests := []struct {
		name    string
		taskID  string
		want    map[string]string
		wantErr bool
	}{
		{name: "empty task identity", want: nil},
		{name: "trusted task identity", taskID: "github:owner/repo#17", want: map[string]string{"ALTRUFORGE_TASK_ID": "github:owner/repo#17"}},
		{name: "reject newline", taskID: "github:owner/repo#17\nALTRUFORGE_TASK_ID=other", wantErr: true},
		{name: "reject NUL", taskID: "github:owner/repo#17\x00", wantErr: true},
		{name: "reject excessive length", taskID: strings.Repeat("x", 2049), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := taskIdentityEnvironment(tt.taskID)
			if (err != nil) != tt.wantErr {
				t.Fatalf("taskIdentityEnvironment() error = %v, wantErr %v", err, tt.wantErr)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("taskIdentityEnvironment() = %#v, want %#v", got, tt.want)
			}
		})
	}
}
func testVerifier() Verifier {
	return Verifier{RunID: "run_0123456789abcdef0123456789abcdef", Workspace: "/tmp/work", Task: "task", TaskID: "github:owner/repo#7", TaskCriteria: []string{"must pass"}, Base: "1111111111111111111111111111111111111111", PolicySHA: "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Policy: manifest.PathPolicy{AllowedPaths: []string{"src/**"}, DeniedPaths: []string{"**/secret*"}}, Checks: []manifest.Check{{ID: "unit", Argv: []string{"test"}, TimeoutSeconds: 3, Required: true}}, Runner: runnerFunc(func(context.Context, []string, time.Duration) (int, bool, error) { return 0, false, nil }), Source: snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) { return testSnapshot(), nil }), Review: reviewerFunc(func(context.Context, ReviewInput) (ReviewResult, error) { return ReviewResult{Summary: "passed"}, nil })}
}

func testSnapshot() WorkspaceSnapshot {
	return WorkspaceSnapshot{Paths: []string{"src/main.go"}, Diff: "patch", CandidateSHA: "2222222222222222222222222222222222222222", TreeDigest: "sha256:" + strings.Repeat("c", 64), WorkspaceFingerprint: "sha256:" + strings.Repeat("d", 64)}
}
