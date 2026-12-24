package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/manifest"
)

// ComparisonOutcome is comparative evidence only; it is not a required-check verdict.
type ComparisonOutcome string

const (
	ComparisonRegressionReproduced ComparisonOutcome = "regression_reproduced"
	ComparisonPassPass             ComparisonOutcome = "pass_pass"
	ComparisonPassFail             ComparisonOutcome = "pass_fail"
	ComparisonFailFail             ComparisonOutcome = "fail_fail"
	ComparisonTimeout              ComparisonOutcome = "timeout"
	ComparisonInfrastructureError  ComparisonOutcome = "infrastructure_error"
	ComparisonSkipped              ComparisonOutcome = "skipped"
)

type ComparisonExecution struct {
	ExitCode *int
	Output   string
	TimedOut bool
	Err      error
	Skipped  bool
}

// ComparisonRunner must run checks in the supplied immutable tree without changing
// its identity. The same runner instance executes both sides.
type ComparisonRunner interface {
	Identity() string
	RunTree(context.Context, string, []string, time.Duration) ComparisonExecution
}

type ComparisonRequest struct {
	BaseSHA                string
	CandidateSHA           string
	PolicySHA              string
	CandidatePolicySHA     string
	Check                  manifest.Check
	ExpectedBaselineMarker string
	Base                   Snapshotter
	Candidate              Snapshotter
	BasePath               string
	CandidatePath          string
	Runner                 ComparisonRunner
}

type ComparisonSide struct {
	Outcome  string `json:"outcome"`
	ExitCode *int   `json:"exit_code,omitempty"`
}

type ComparisonResult struct {
	Outcome         ComparisonOutcome `json:"outcome"`
	BaseSHA         string            `json:"base_sha"`
	BaseTreeDigest  string            `json:"base_tree_digest"`
	CandidateSHA    string            `json:"candidate_sha"`
	CandidateDigest string            `json:"candidate_tree_digest"`
	PolicySHA       string            `json:"policy_sha"`
	CheckID         string            `json:"check_id"`
	CheckDigest     string            `json:"check_digest"`
	ExecutorID      string            `json:"executor_id"`
	Base            ComparisonSide    `json:"base"`
	Candidate       ComparisonSide    `json:"candidate"`
}

func CompareRegression(ctx context.Context, req ComparisonRequest) (ComparisonResult, error) {
	if req.Base == nil || req.Candidate == nil || req.Runner == nil ||
		req.BasePath == "" || req.CandidatePath == "" {
		return ComparisonResult{}, errors.New("base, candidate and comparison runner are required")
	}
	if !shaRE.MatchString(req.BaseSHA) || !shaRE.MatchString(req.CandidateSHA) || !digestRE.MatchString(req.PolicySHA) {
		return ComparisonResult{}, errors.New("full base and candidate SHAs and policy digest are required")
	}
	if req.CandidatePolicySHA != "" {
		return ComparisonResult{}, errors.New("candidate-supplied policy override is not permitted")
	}
	if req.Check.ID == "" || len(req.Check.Argv) == 0 || req.Check.TimeoutSeconds < 1 ||
		strings.TrimSpace(req.ExpectedBaselineMarker) == "" || strings.TrimSpace(req.Runner.Identity()) == "" {
		return ComparisonResult{}, errors.New("trusted check, expected baseline assertion marker and executor identity are required")
	}
	checkJSON, err := json.Marshal(struct {
		Check                  manifest.Check `json:"check"`
		ExpectedBaselineMarker string         `json:"expected_baseline_marker"`
	}{req.Check, req.ExpectedBaselineMarker})
	if err != nil {
		return ComparisonResult{}, err
	}
	checkSum := sha256.Sum256(checkJSON)
	result := ComparisonResult{
		BaseSHA: req.BaseSHA, CandidateSHA: req.CandidateSHA, PolicySHA: req.PolicySHA,
		CheckID: req.Check.ID, CheckDigest: "sha256:" + hex.EncodeToString(checkSum[:]),
		ExecutorID: req.Runner.Identity(),
	}
	base, err := req.Base.Snapshot(ctx)
	if err != nil {
		return result, fmt.Errorf("snapshot base: %w", err)
	}
	candidate, err := req.Candidate.Snapshot(ctx)
	if err != nil {
		return result, fmt.Errorf("snapshot candidate: %w", err)
	}
	if base.CandidateSHA != req.BaseSHA || len(base.Paths) != 0 ||
		candidate.CandidateSHA != req.CandidateSHA ||
		!digestRE.MatchString(base.TreeDigest) || !digestRE.MatchString(candidate.TreeDigest) {
		return result, errors.New("comparison trees do not match the pinned immutable revisions")
	}
	for _, path := range candidate.Paths {
		if verifierProtected(path) {
			return result, errors.New("candidate modifies trusted verification policy")
		}
	}
	result.BaseTreeDigest, result.CandidateDigest = base.TreeDigest, candidate.TreeDigest
	timeout := time.Duration(req.Check.TimeoutSeconds) * time.Second
	baseResult := runComparisonSide(ctx, req, req.BasePath, timeout)
	result.Base = comparisonSide(baseResult, req.ExpectedBaselineMarker)
	if baseResult.Skipped {
		result.Outcome = ComparisonSkipped
		if err := recheckComparisonTrees(ctx, req, base.TreeDigest, candidate.TreeDigest); err != nil {
			return result, err
		}
		return result, nil
	}
	if baseResult.TimedOut {
		result.Outcome = ComparisonTimeout
		if err := recheckComparisonTrees(ctx, req, base.TreeDigest, candidate.TreeDigest); err != nil {
			return result, err
		}
		return result, nil
	}
	if baseResult.Err != nil || baseResult.ExitCode == nil {
		result.Outcome = ComparisonInfrastructureError
		if err := recheckComparisonTrees(ctx, req, base.TreeDigest, candidate.TreeDigest); err != nil {
			return result, err
		}
		return result, nil
	}
	candidateResult := runComparisonSide(ctx, req, req.CandidatePath, timeout)
	result.Candidate = comparisonSide(candidateResult, req.ExpectedBaselineMarker)
	if candidateResult.Skipped {
		result.Outcome = ComparisonSkipped
	} else if candidateResult.TimedOut {
		result.Outcome = ComparisonTimeout
	} else if candidateResult.Err != nil || candidateResult.ExitCode == nil {
		result.Outcome = ComparisonInfrastructureError
	} else {
		switch {
		case result.Base.Outcome == "assertion_failure" && result.Candidate.Outcome == "pass":
			result.Outcome = ComparisonRegressionReproduced
		case result.Base.Outcome == "pass" && result.Candidate.Outcome == "pass":
			result.Outcome = ComparisonPassPass
		case result.Base.Outcome == "pass" && result.Candidate.Outcome == "failure":
			result.Outcome = ComparisonPassFail
		default:
			result.Outcome = ComparisonFailFail
		}
	}
	if err := recheckComparisonTrees(ctx, req, base.TreeDigest, candidate.TreeDigest); err != nil {
		return result, err
	}
	return result, nil
}

func runComparisonSide(ctx context.Context, req ComparisonRequest, path string, timeout time.Duration) ComparisonExecution {
	bounded, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	got := req.Runner.RunTree(bounded, path, append([]string(nil), req.Check.Argv...), timeout)
	if errors.Is(bounded.Err(), context.DeadlineExceeded) {
		got.TimedOut = true
	}
	return got
}

func comparisonSide(ex ComparisonExecution, marker string) ComparisonSide {
	side := ComparisonSide{ExitCode: ex.ExitCode}
	switch {
	case ex.Skipped:
		side.Outcome = "skipped"
	case ex.TimedOut:
		side.Outcome = "timeout"
	case ex.Err != nil || ex.ExitCode == nil:
		side.Outcome = "infrastructure_error"
	case *ex.ExitCode == 0:
		side.Outcome = "pass"
	case strings.Contains(ex.Output, marker):
		side.Outcome = "assertion_failure"
	default:
		side.Outcome = "failure"
	}
	return side
}

func recheckComparisonTrees(ctx context.Context, req ComparisonRequest, baseDigest, candidateDigest string) error {
	base, err := req.Base.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("recheck base after comparison: %w", err)
	}
	candidate, err := req.Candidate.Snapshot(ctx)
	if err != nil {
		return fmt.Errorf("recheck candidate after comparison: %w", err)
	}
	if base.CandidateSHA != req.BaseSHA || len(base.Paths) != 0 ||
		candidate.CandidateSHA != req.CandidateSHA || base.TreeDigest != baseDigest ||
		candidate.TreeDigest != candidateDigest {
		return errors.New("comparison runner changed an immutable tree")
	}
	return nil
}
