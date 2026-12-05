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
}

func (r ExecutorRunner) Run(ctx context.Context, argv []string, d time.Duration) (int, bool, error) {
	if r.Workspace == nil || r.Prepared == nil || d <= 0 {
		return 0, false, errors.New("prepared executor and workspace are required")
	}
	c, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	got, err := r.Executor.Run(c, r.Workspace, r.Prepared, argv, nil)
	return got.ExitCode, got.TimedOut || errors.Is(c.Err(), context.DeadlineExceeded), err
}

type ChangedPaths interface {
	Paths(context.Context) ([]string, error)
}
type ReviewInput struct {
	RunID     string
	Workspace string
	Task      string
	Diff      string
	Evidence  []CheckResult
	Base      string
	PolicySHA string
}
type ReviewResult struct {
	Blocked bool   `json:"blocked"`
	Summary string `json:"summary"`
}
type IndependentReviewer interface {
	Review(context.Context, ReviewInput) (ReviewResult, error)
}
type Verifier struct {
	RunID     string
	Workspace string
	Task      string
	Base      string
	PolicySHA string
	Policy    manifest.PathPolicy
	Checks    []manifest.Check
	Runner    CommandRunner
	Paths     ChangedPaths
	Diff      func(context.Context) (string, error)
	Review    IndependentReviewer
}
type Result struct {
	Passed bool          `json:"passed"`
	Checks []CheckResult `json:"checks"`
	Review ReviewResult  `json:"review"`
	Paths  []string      `json:"changed_paths"`
	Reason string        `json:"reason,omitempty"`
}

func (v Verifier) Verify(ctx context.Context, budget time.Duration) (Result, error) {
	if v.Runner == nil || v.Paths == nil || v.Diff == nil || v.Review == nil || budget <= 0 || len(v.Checks) == 0 {
		return Result{}, errors.New("runner, paths, diff, reviewer, checks and positive budget are required")
	}
	paths, err := v.Paths.Paths(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("inspect changed paths: %w", err)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if verifierProtected(p) || !v.Policy.Allowed(p) {
			return Result{Paths: paths, Reason: "changed path violates pinned policy or modifies verifier configuration"}, nil
		}
	}
	diff, err := v.Diff(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("collect review diff: %w", err)
	}
	bounded, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	result := Result{Paths: paths, Checks: []CheckResult{}}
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
	review, err := v.Review.Review(bounded, ReviewInput{RunID: v.RunID, Workspace: v.Workspace, Task: v.Task, Diff: diff, Evidence: append([]CheckResult(nil), result.Checks...), Base: v.Base, PolicySHA: v.PolicySHA})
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
	r, err := v.Verify(ctx, budget)
	if err != nil {
		return orchestrator.Verification{Data: json.RawMessage(`{"passed":false,"reason":"verification unavailable"}`)}, err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return orchestrator.Verification{}, err
	}
	return orchestrator.Verification{Passed: r.Passed, Data: b}, nil
}
