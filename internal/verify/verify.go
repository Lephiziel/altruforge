// Package verify implements the local policy, check, and independent-review gate.
package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/executor"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
)

type CheckResult struct {
	ID       string `json:"id"`
	Required bool   `json:"required"`
	ExitCode *int   `json:"exit_code"`
	TimedOut bool   `json:"timed_out"`
	Passed   bool   `json:"passed"`
}
type CommandRunner interface {
	Run(context.Context, []string, time.Duration) (int, bool, error)
}
type ExecutorRunner struct {
	Executor  executor.Executor
	Workspace *executor.Workspace
	Prepared  *executor.PreparedExecution
	TaskID    string
}

func (r ExecutorRunner) Run(ctx context.Context, argv []string, d time.Duration) (int, bool, error) {
	if r.Workspace == nil || r.Prepared == nil || d <= 0 {
		return 0, false, errors.New("prepared executor and workspace are required")
	}
	env, err := taskIdentityEnvironment(r.TaskID)
	if err != nil {
		return 0, false, err
	}
	c, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	got, err := r.Executor.Run(c, r.Workspace, r.Prepared, argv, env)
	return got.ExitCode, got.TimedOut || errors.Is(c.Err(), context.DeadlineExceeded), err
}

func taskIdentityEnvironment(taskID string) (map[string]string, error) {
	if taskID == "" {
		return nil, nil
	}
	if strings.ContainsAny(taskID, "\x00\r\n") || len(taskID) > 2048 {
		return nil, errors.New("selected task identity is invalid")
	}
	return map[string]string{"ALTRUFORGE_TASK_ID": taskID}, nil
}

type ReviewInput struct {
	RunID         string
	Workspace     string
	Task          string
	TaskID        string
	TaskCriteria  []string
	Diff          string
	ChangedPaths  []string
	CandidateSHA  string
	TreeDigest    string
	Evidence      []CheckResult
	Base          string
	PolicySHA     string
	ScopeVerified bool
}
type ReviewResult struct {
	Blocked bool   `json:"blocked"`
	Summary string `json:"summary"`
}
type IndependentReviewer interface {
	Review(context.Context, ReviewInput) (ReviewResult, error)
}
type Verifier struct {
	RunID        string
	Workspace    string
	Task         string
	TaskID       string
	TaskCriteria []string
	Base         string
	PolicySHA    string
	Policy       manifest.PathPolicy
	Checks       []manifest.Check
	Runner       CommandRunner
	Source       Snapshotter
	Review       IndependentReviewer
}
type Result struct {
	Passed              bool          `json:"passed"`
	BaseSHA             string        `json:"base_sha"`
	PolicySHA           string        `json:"policy_sha"`
	CandidateSHA        string        `json:"candidate_sha"`
	CandidateTreeDigest string        `json:"candidate_tree_digest"`
	Checks              []CheckResult `json:"checks"`
	Review              ReviewResult  `json:"review"`
	Paths               []string      `json:"changed_paths"`
	Reason              string        `json:"reason,omitempty"`
}

func (v Verifier) Verify(ctx context.Context, budget time.Duration) (Result, error) {
	if v.Runner == nil || v.Source == nil || v.Review == nil || budget <= 0 || len(v.Checks) == 0 {
		return Result{}, errors.New("runner, source snapshotter, reviewer, checks and positive budget are required")
	}
	if !shaRE.MatchString(v.Base) || !digestRE.MatchString(v.PolicySHA) {
		return Result{}, errors.New("full pinned base SHA and policy digest are required")
	}
	snapshot, err := v.Source.Snapshot(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("inspect workspace snapshot: %w", err)
	}
	if !shaRE.MatchString(snapshot.CandidateSHA) || !digestRE.MatchString(snapshot.TreeDigest) ||
		!digestRE.MatchString(snapshot.WorkspaceFingerprint) {
		return Result{}, errors.New("workspace snapshot has no valid candidate, tree, and content fingerprint")
	}
	paths, diff := snapshot.Paths, snapshot.Diff
	sort.Strings(paths)
	result := Result{
		BaseSHA: v.Base, PolicySHA: v.PolicySHA, CandidateSHA: snapshot.CandidateSHA,
		CandidateTreeDigest: snapshot.TreeDigest,
		Paths:               paths, Checks: []CheckResult{},
	}
	for _, p := range paths {
		if verifierProtected(p) || !v.Policy.Allowed(p) {
			result.Reason = "changed path violates pinned policy or modifies verifier configuration"
			return result, nil
		}
	}
	snapshotPaths := append([]string(nil), paths...)
	snapshotDiff, snapshotTree := diff, snapshot.TreeDigest
	snapshotFingerprint := snapshot.WorkspaceFingerprint
	bounded, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	for _, check := range v.Checks {
		if err := bounded.Err(); err != nil {
			return result, err
		}
		d := time.Duration(check.TimeoutSeconds) * time.Second
		c, stop := context.WithTimeout(bounded, d)
		exit, timedOut, runErr := v.Runner.Run(c, append([]string(nil), check.Argv...), d)
		if errors.Is(c.Err(), context.DeadlineExceeded) {
			timedOut = true
		}
		stop()
		var observed *int
		if runErr == nil || exit != 0 {
			x := exit
			observed = &x
		}
		passed := runErr == nil && !timedOut && exit == 0
		result.Checks = append(result.Checks, CheckResult{ID: check.ID, Required: check.Required, ExitCode: observed, TimedOut: timedOut, Passed: passed})
		if runErr == nil {
			after, inspectErr := v.Source.Snapshot(bounded)
			if inspectErr != nil {
				return result, fmt.Errorf("re-inspect workspace after check %s: %w", check.ID, inspectErr)
			}
			sort.Strings(after.Paths)
			if !sameStrings(snapshotPaths, after.Paths) || snapshotDiff != after.Diff ||
				snapshotTree != after.TreeDigest || snapshotFingerprint != after.WorkspaceFingerprint ||
				snapshot.CandidateSHA != after.CandidateSHA {
				result.Reason = "check modified the source snapshot"
				return result, nil
			}
		}
		if check.Required && !passed {
			result.Reason = "required check failed or lacked evidence"
		}
	}
	if result.Reason != "" {
		return result, nil
	}
	if err := bounded.Err(); err != nil {
		return result, err
	}
	// Re-apply policy to the source state observed after all checks.
	finalSnapshot, err := v.Source.Snapshot(bounded)
	if err != nil {
		return result, fmt.Errorf("re-inspect workspace after checks: %w", err)
	}
	paths = finalSnapshot.Paths
	sort.Strings(paths)
	result.Paths = paths
	for _, p := range paths {
		if verifierProtected(p) || !v.Policy.Allowed(p) {
			result.Reason = "changed path violates pinned policy or modifies verifier configuration"
			return result, nil
		}
	}
	if !sameStrings(snapshotPaths, paths) || finalSnapshot.Diff != snapshotDiff ||
		finalSnapshot.TreeDigest != snapshotTree ||
		finalSnapshot.WorkspaceFingerprint != snapshotFingerprint ||
		finalSnapshot.CandidateSHA != snapshot.CandidateSHA {
		// The check-by-check comparisons above prevent ordinary mutations. This
		// final snapshot comparison closes the gap before invoking the reviewer.
		result.Reason = "workspace changed after checks"
		return result, nil
	}
	review, err := v.Review.Review(bounded, ReviewInput{
		RunID: v.RunID, Workspace: v.Workspace, Task: v.Task, TaskID: v.TaskID,
		TaskCriteria: append([]string(nil), v.TaskCriteria...), Diff: finalSnapshot.Diff,
		ChangedPaths: append([]string(nil), finalSnapshot.Paths...), CandidateSHA: snapshot.CandidateSHA,
		TreeDigest: snapshotTree, Evidence: append([]CheckResult(nil), result.Checks...),
		Base: v.Base, PolicySHA: v.PolicySHA, ScopeVerified: true,
	})
	if err != nil {
		return result, fmt.Errorf("independent review unavailable: %w", err)
	}
	result.Review = review
	if review.Blocked {
		result.Reason = "independent review blocked"
		return result, nil
	}
	if strings.TrimSpace(review.Summary) == "" {
		result.Reason = "independent review returned no evidence"
		return result, nil
	}
	result.Passed = true
	return result, nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func verifierProtected(path string) bool {
	path = strings.ToLower(strings.TrimPrefix(strings.ReplaceAll(path, "\\", "/"), "./"))
	for _, p := range []string{"internal/verify", "internal/manifest", "internal/executor", "internal/orchestrator", "internal/agent/codex/reviewer.go", "spec/schemas/project.schema.json", "spec/schemas/run-report.schema.json", "spec/project-manifest.md", "spec/verification.md"} {
		if path == p {
			return true
		}
	}
	for _, p := range []string{"internal/verify/", "internal/manifest/", "internal/executor/", "internal/orchestrator/"} {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// OrchestratorAdapter composes a verifier from the durably prepared run and
// returns structured data MVP-10 persists before classifying the outcome.
type OrchestratorAdapter struct {
	Build func(context.Context, orchestrator.Prepared) (Verifier, error)
}

func (a OrchestratorAdapter) Verify(ctx context.Context, p orchestrator.Prepared, budget time.Duration) (orchestrator.Verification, error) {
	if a.Build == nil {
		return orchestrator.Verification{}, errors.New("per-run verifier builder is required")
	}
	v, err := a.Build(ctx, p)
	if err != nil {
		return orchestrator.Verification{}, err
	}
	r, verifyErr := v.Verify(ctx, budget)
	b, err := json.Marshal(r)
	if err != nil {
		return orchestrator.Verification{}, err
	}
	return orchestrator.Verification{Passed: r.Passed, Data: b}, verifyErr
}
