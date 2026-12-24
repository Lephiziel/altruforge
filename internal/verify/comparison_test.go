package verify

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
)

type comparisonRunnerFunc struct {
	id string
	fn func(context.Context, string, []string, []TrustedCheckFile, time.Duration) ComparisonExecution
}

func (r comparisonRunnerFunc) Identity() string { return r.id }
func (r comparisonRunnerFunc) RunTree(c context.Context, p string, a []string, files []TrustedCheckFile, d time.Duration) ComparisonExecution {
	return r.fn(c, p, a, files, d)
}

func TestCompareRegressionRealGoFixture(t *testing.T) {
	baseDir, candidateDir, baseSHA, candidateSHA := goComparisonFixture(t)
	t.Logf("fixture revisions: base=%s candidate=%s", baseSHA, candidateSHA)
	wantMarker := "regression-marker: expected fix"
	runner := comparisonRunnerFunc{id: "controlled-go@go1.27.3", fn: func(ctx context.Context, dir string, argv []string, files []TrustedCheckFile, _ time.Duration) ComparisonExecution {
		if len(files) != 1 || files[0].Path != "regression_test.go" || string(files[0].Content) != string(mustRead(t, filepath.Join(baseDir, "regression_test.go"))) {
			t.Fatal("runner did not receive the exact trusted regression test overlay")
		}
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err == nil {
			code := 0
			return ComparisonExecution{ExitCode: &code, Output: string(out)}
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code := exitErr.ExitCode()
			return ComparisonExecution{ExitCode: &code, Output: string(out)}
		}
		return ComparisonExecution{Err: err, Output: string(out)}
	}}
	req := fixtureComparison(t, baseDir, candidateDir, baseSHA, candidateSHA, runner)
	req.ExpectedBaselineMarker = wantMarker
	got, err := CompareRegression(context.Background(), req)
	if err != nil || got.Outcome != ComparisonRegressionReproduced {
		t.Fatalf("comparison=%+v err=%v", got, err)
	}
	if got.BaseSHA != baseSHA || got.CandidateSHA != candidateSHA || got.PolicySHA != req.PolicySHA ||
		got.CheckDigest == "" || got.ExecutorID != runner.id || got.BaseTreeDigest == got.CandidateDigest {
		t.Fatalf("comparison identity not bound: %+v", got)
	}
}

func TestComparisonOutcomeMatrixAndNonzeroIsNotAssertion(t *testing.T) {
	tests := []struct {
		name      string
		base      ComparisonExecution
		candidate ComparisonExecution
		want      ComparisonOutcome
	}{
		{"regression reproduced", ce(1, "assert marker"), ce(0, ""), ComparisonRegressionReproduced},
		{"pass/pass", ce(0, ""), ce(0, ""), ComparisonPassPass},
		{"pass/fail", ce(0, ""), ce(1, "random failure"), ComparisonPassFail},
		{"pass/assertion failure", ce(0, ""), ce(1, "assert marker"), ComparisonPassFail},
		{"fail/fail", ce(1, "random failure"), ce(1, "random failure"), ComparisonFailFail},
		{"timeout", ComparisonExecution{TimedOut: true}, ce(0, ""), ComparisonTimeout},
		{"infrastructure", ComparisonExecution{Err: errors.New("runner unavailable")}, ce(0, ""), ComparisonInfrastructureError},
		{"skipped", ComparisonExecution{Skipped: true}, ce(0, ""), ComparisonSkipped},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, candidate := fakeSnapshot("1111111111111111111111111111111111111111"), fakeSnapshot("2222222222222222222222222222222222222222")
			calls := 0
			runner := comparisonRunnerFunc{id: "runner-v1", fn: func(context.Context, string, []string, []TrustedCheckFile, time.Duration) ComparisonExecution {
				calls++
				if calls == 1 {
					return tt.base
				}
				return tt.candidate
			}}
			req := ComparisonRequest{BaseSHA: base.CandidateSHA, CandidateSHA: candidate.CandidateSHA,
				PolicySHA: "sha256:" + strings.Repeat("a", 64), Check: manifest.Check{ID: "test", Argv: []string{"go", "test"}, TimeoutSeconds: 2},
				TrustedCheckFiles:      []TrustedCheckFile{{Path: "regression_test.go", Content: []byte("trusted test")}},
				ExpectedBaselineMarker: "assert marker", Base: snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) { return base, nil }),
				Candidate: snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) { return candidate, nil }),
				BasePath:  "/base", CandidatePath: "/candidate", Runner: runner}
			got, err := CompareRegression(context.Background(), req)
			if err != nil || got.Outcome != tt.want {
				t.Fatalf("got=%s want=%s err=%v", got.Outcome, tt.want, err)
			}
		})
	}
}

func TestComparisonRejectsPolicyOverrideStaleAndVerifierEdit(t *testing.T) {
	baseDir, candidateDir, baseSHA, candidateSHA := goComparisonFixture(t)
	runner := comparisonRunnerFunc{id: "runner", fn: func(context.Context, string, []string, []TrustedCheckFile, time.Duration) ComparisonExecution {
		return ce(0, "")
	}}
	req := fixtureComparison(t, baseDir, candidateDir, baseSHA, candidateSHA, runner)
	req.CandidatePolicySHA = req.PolicySHA
	if _, err := CompareRegression(context.Background(), req); err == nil {
		t.Fatal("candidate policy override accepted")
	}
	req.CandidatePolicySHA = ""
	req.CandidateSHA = baseSHA
	if _, err := CompareRegression(context.Background(), req); err == nil {
		t.Fatal("stale candidate accepted")
	}

	// A candidate changing the verifier is rejected before the trusted runner is invoked.
	req = fixtureComparison(t, baseDir, candidateDir, baseSHA, candidateSHA, runner)
	req.Candidate = snapshotFunc(func(context.Context) (WorkspaceSnapshot, error) {
		s := fakeSnapshot(candidateSHA)
		s.Paths = []string{"internal/verify/verify.go"}
		return s, nil
	})
	if _, err := CompareRegression(context.Background(), req); err == nil {
		t.Fatal("candidate verifier modification accepted")
	}
}

func TestComparisonRejectsCandidateReplacingTrustedTest(t *testing.T) {
	baseDir, _, baseSHA, _ := goComparisonFixture(t)
	candidateDir := filepath.Join(t.TempDir(), "candidate")
	if err := exec.Command("git", "clone", "-q", baseDir, candidateDir).Run(); err != nil {
		t.Fatal(err)
	}
	gt(t, candidateDir, "config", "user.email", "test@example.invalid")
	gt(t, candidateDir, "config", "user.name", "test")
	testPath := filepath.Join(candidateDir, "regression_test.go")
	if err := os.WriteFile(testPath, []byte("package regression\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, candidateDir, "add", ".")
	gt(t, candidateDir, "commit", "-qm", "remove regression assertion")
	candidateSHA := strings.TrimSpace(string(gt(t, candidateDir, "rev-parse", "HEAD")))
	runs := 0
	runner := comparisonRunnerFunc{id: "runner", fn: func(context.Context, string, []string, []TrustedCheckFile, time.Duration) ComparisonExecution {
		runs++
		return ce(0, "")
	}}
	req := fixtureComparison(t, baseDir, candidateDir, baseSHA, candidateSHA, runner)
	if _, err := CompareRegression(context.Background(), req); err == nil {
		t.Fatal("candidate that empties the trusted regression test was accepted")
	}
	if runs != 0 {
		t.Fatalf("runner executed %d times after trusted test substitution", runs)
	}
}

func TestComparisonCancellationLeavesNoRunnerWorkspace(t *testing.T) {
	baseDir, candidateDir, baseSHA, candidateSHA := goComparisonFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	var runnerWorkspace string
	runner := comparisonRunnerFunc{id: "runner", fn: func(ctx context.Context, dir string, _ []string, _ []TrustedCheckFile, _ time.Duration) ComparisonExecution {
		calls++
		var err error
		runnerWorkspace, err = os.MkdirTemp("", "altruforge-comparison-runner-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(runnerWorkspace)
		cancel()
		<-ctx.Done()
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("fixture was removed: %v", err)
		}
		return ComparisonExecution{TimedOut: true}
	}}
	req := fixtureComparison(t, baseDir, candidateDir, baseSHA, candidateSHA, runner)
	_, _ = CompareRegression(ctx, req)
	if calls != 1 {
		t.Fatalf("runner calls=%d, want one", calls)
	}
	if _, err := os.Stat(runnerWorkspace); !os.IsNotExist(err) {
		t.Fatalf("runner cleanup did not remove temporary workspace %q: %v", runnerWorkspace, err)
	}
}

func fixtureComparison(t *testing.T, baseDir, candidateDir, baseSHA, candidateSHA string, runner ComparisonRunner) ComparisonRequest {
	t.Helper()
	return ComparisonRequest{BaseSHA: baseSHA, CandidateSHA: candidateSHA,
		PolicySHA:              "sha256:" + strings.Repeat("a", 64),
		Check:                  manifest.Check{ID: "regression", Argv: []string{"go", "test", "./..."}, TimeoutSeconds: 10, Required: true},
		ExpectedBaselineMarker: "regression-marker: expected fix",
		TrustedCheckFiles:      []TrustedCheckFile{{Path: "regression_test.go", Content: mustRead(t, filepath.Join(baseDir, "regression_test.go"))}},
		Base:                   GitWorkspace{Dir: baseDir, Base: baseSHA}, Candidate: GitWorkspace{Dir: candidateDir, Base: baseSHA},
		BasePath: baseDir, CandidatePath: candidateDir, Runner: runner}
}

func goComparisonFixture(t *testing.T) (string, string, string, string) {
	t.Helper()
	root := t.TempDir()
	baseDir := filepath.Join(root, "base")
	if err := os.Mkdir(baseDir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(name, content string) {
		p := filepath.Join(baseDir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module fixture.invalid/regression\n\ngo 1.27.3\n")
	write("impl.go", `package regression
func fixed() bool { return false }
`)
	write("regression_test.go", `package regression
import "testing"
func TestRegression(t *testing.T) {
 if !fixed() { t.Fatal("regression-marker: expected fix") }
}
`)
	gt(t, baseDir, "init", "-q")
	gt(t, baseDir, "config", "user.email", "test@example.invalid")
	gt(t, baseDir, "config", "user.name", "test")
	gt(t, baseDir, "add", ".")
	gt(t, baseDir, "commit", "-qm", "buggy baseline")
	baseSHA := strings.TrimSpace(string(gt(t, baseDir, "rev-parse", "HEAD")))
	candidateDir := filepath.Join(root, "candidate")
	if err := exec.Command("git", "clone", "-q", baseDir, candidateDir).Run(); err != nil {
		t.Fatal(err)
	}
	gt(t, candidateDir, "config", "user.email", "test@example.invalid")
	gt(t, candidateDir, "config", "user.name", "test")
	writeCandidate := filepath.Join(candidateDir, "impl.go")
	if err := os.WriteFile(writeCandidate, []byte(strings.Replace(string(mustRead(t, writeCandidate)), "return false", "return true", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, candidateDir, "add", ".")
	gt(t, candidateDir, "commit", "-qm", "fix regression")
	candidateSHA := strings.TrimSpace(string(gt(t, candidateDir, "rev-parse", "HEAD")))
	return baseDir, candidateDir, baseSHA, candidateSHA
}

func fakeSnapshot(sha string) WorkspaceSnapshot {
	return WorkspaceSnapshot{CandidateSHA: sha, TreeDigest: "sha256:" + strings.Repeat("c", 64), WorkspaceFingerprint: "sha256:" + strings.Repeat("d", 64)}
}
func ce(code int, output string) ComparisonExecution {
	return ComparisonExecution{ExitCode: &code, Output: output}
}
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
