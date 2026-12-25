package verify

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
)

type Report struct {
	SchemaVersion    string             `json:"schema_version"`
	RunID            string             `json:"run_id"`
	Status           string             `json:"status"`
	Repository       string             `json:"repository"`
	TaskID           *string            `json:"task_id"`
	StartedAt        time.Time          `json:"started_at"`
	FinishedAt       time.Time          `json:"finished_at"`
	BaseSHA          string             `json:"base_sha"`
	ResultSHA        *string            `json:"result_sha"`
	ResultTreeDigest *string            `json:"result_tree_digest"`
	PolicyDigest     string             `json:"policy_digest"`
	Attempts         int                `json:"attempts"`
	ElapsedSeconds   float64            `json:"elapsed_seconds"`
	LeaseGeneration  *int               `json:"lease_generation"`
	Execution        *ExecutionReport   `json:"execution"`
	Checks           []CheckResult      `json:"checks"`
	Review           ReviewReport       `json:"review"`
	PullRequest      *PullRequestReport `json:"pull_request"`
	Usage            UsageReport        `json:"usage"`
	Summary          string             `json:"summary"`
	Limitations      []string           `json:"limitations"`
}
type ExecutionReport struct {
	ImageDigest string `json:"image_digest"`
	Platform    string `json:"platform"`
}
type ReviewReport struct {
	Status  string `json:"status"`
	Summary string `json:"summary"`
}
type PullRequestReport struct {
	URL            string `json:"url"`
	Number         int    `json:"number"`
	Draft          bool   `json:"draft"`
	HeadSHA        string `json:"head_sha"`
	UpstreamChecks string `json:"upstream_checks"`
}
type UsageReport struct {
	Available   bool    `json:"available"`
	TotalTokens *int64  `json:"total_tokens"`
	Source      *string `json:"source"`
}
type ReportMetadata struct {
	Repository       string
	TaskID           *string
	BaseSHA          string
	ResultSHA        *string
	ResultTreeDigest *string
	PolicyDigest     string
	LeaseGeneration  *int
	Execution        *ExecutionReport
	PullRequest      *PullRequestReport
	Summary          string
	Limitations      []string
}

var (
	runIDRE  = regexp.MustCompile(`^run_[0-9a-f]{32}$`)
	repoRE   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	taskRE   = regexp.MustCompile(`^github:[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*$`)
	shaRE    = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// GenerateReport binds report evidence to the durable run checkpoint. Identity
// metadata must come from the pinned selection/preparation, never mutable files.
func GenerateReport(run store.Run, m ReportMetadata) (Report, error) {
	switch run.State {
	case store.Paused, store.NoWork, store.Blocked, store.Failed, store.Cancelled, store.AwaitingReview, store.AwaitingConsent:
	default:
		return Report{}, fmt.Errorf("run state %q has no terminal/paused report", run.State)
	}
	if run.State == store.NoWork {
		m.TaskID = nil
		m.ResultSHA = nil
		m.ResultTreeDigest = nil
		m.PullRequest = nil
		m.LeaseGeneration = nil
	}
	if run.State == store.AwaitingConsent {
		m.PullRequest = nil
	}
	if len(m.PolicyDigest) == 64 && strings.Trim(m.PolicyDigest, "0123456789abcdef") == "" {
		m.PolicyDigest = "sha256:" + m.PolicyDigest
	}
	r := Report{SchemaVersion: "0.1", RunID: run.ID, Status: string(run.State), Repository: m.Repository, TaskID: m.TaskID, StartedAt: run.CreatedAt.UTC(), FinishedAt: run.UpdatedAt.UTC(), BaseSHA: m.BaseSHA, ResultSHA: m.ResultSHA, ResultTreeDigest: m.ResultTreeDigest, PolicyDigest: m.PolicyDigest, Attempts: run.Attempts, ElapsedSeconds: run.Elapsed.Seconds(), LeaseGeneration: m.LeaseGeneration, Execution: m.Execution, Checks: []CheckResult{}, Review: ReviewReport{Status: "not_run", Summary: "Independent review was not run."}, PullRequest: m.PullRequest, Usage: UsageReport{Available: false}, Summary: m.Summary, Limitations: append([]string{}, m.Limitations...)}
	if r.Summary == "" {
		r.Summary = "Run ended with status " + r.Status + "."
	}
	gateOK := false
	if run.State != store.NoWork {
		var cp struct {
			Verification json.RawMessage `json:"verification_result"`
		}
		if json.Unmarshal(run.Checkpoint, &cp) == nil && len(cp.Verification) > 0 {
			var v struct {
				Passed bool `json:"passed"`
				Data   struct {
					Passed              bool          `json:"passed"`
					BaseSHA             string        `json:"base_sha"`
					PolicySHA           string        `json:"policy_sha"`
					CandidateSHA        string        `json:"candidate_sha"`
					CandidateTreeDigest string        `json:"candidate_tree_digest"`
					Checks              []CheckResult `json:"checks"`
					Review              ReviewResult  `json:"review"`
				} `json:"data"`
			}
			if json.Unmarshal(cp.Verification, &v) == nil {
				gateOK = v.Passed && v.Data.Passed
				r.Checks = append([]CheckResult{}, v.Data.Checks...)
				if run.State == store.AwaitingReview || run.State == store.AwaitingConsent {
					expectedPolicy := m.PolicyDigest
					if !strings.HasPrefix(expectedPolicy, "sha256:") {
						expectedPolicy = "sha256:" + expectedPolicy
					}
					if v.Data.BaseSHA != m.BaseSHA || v.Data.PolicySHA != expectedPolicy ||
						m.ResultSHA == nil || v.Data.CandidateSHA != *m.ResultSHA ||
						v.Data.CandidateTreeDigest == "" || m.ResultTreeDigest == nil ||
						v.Data.CandidateTreeDigest != *m.ResultTreeDigest {
						gateOK = false
					}
				}
				if v.Data.Review.Summary != "" {
					status := "passed"
					if v.Data.Review.Blocked {
						status = "blocked"
					}
					r.Review = ReviewReport{Status: status, Summary: v.Data.Review.Summary}
				}
			}
		}
	}
	if (run.State == store.AwaitingReview || run.State == store.AwaitingConsent) && (!gateOK || r.Review.Status != "passed") {
		return Report{}, errors.New("reviewable publication outcome lacks persisted passing verifier and review evidence")
	}
	if _, e := r.MarshalValidated(); e != nil {
		return Report{}, e
	}
	return r, nil
}
func (r Report) MarshalValidated() ([]byte, error) {
	if r.SchemaVersion != "0.1" || !runIDRE.MatchString(r.RunID) || !repoRE.MatchString(r.Repository) || !shaRE.MatchString(r.BaseSHA) || !digestRE.MatchString(r.PolicyDigest) || r.Attempts < 0 || r.ElapsedSeconds < 0 || r.Summary == "" || r.StartedAt.IsZero() || r.FinishedAt.IsZero() || r.FinishedAt.Before(r.StartedAt) {
		return nil, errors.New("invalid report identity, timestamp, or summary")
	}
	switch r.Status {
	case "awaiting_review", "awaiting_consent", "paused", "no_work", "blocked", "failed", "cancelled":
	default:
		return nil, errors.New("report status is not terminal/paused")
	}
	if r.TaskID != nil && !taskRE.MatchString(*r.TaskID) {
		return nil, errors.New("invalid task ID")
	}
	if r.ResultSHA != nil && !shaRE.MatchString(*r.ResultSHA) {
		return nil, errors.New("invalid result SHA")
	}
	if r.ResultTreeDigest != nil && !digestRE.MatchString(*r.ResultTreeDigest) {
		return nil, errors.New("invalid result tree digest")
	}
	if r.LeaseGeneration != nil && *r.LeaseGeneration < 1 {
		return nil, errors.New("invalid lease generation")
	}
	if r.Checks == nil || r.Limitations == nil {
		return nil, errors.New("checks and limitations must be arrays")
	}
	if r.Execution != nil && (!digestRE.MatchString(r.Execution.ImageDigest) || (r.Execution.Platform != "linux/amd64" && r.Execution.Platform != "linux/arm64")) {
		return nil, errors.New("invalid execution identity")
	}
	if r.PullRequest != nil {
		u, e := url.Parse(r.PullRequest.URL)
		if e != nil || !u.IsAbs() || r.PullRequest.Number < 1 || !r.PullRequest.Draft || !shaRE.MatchString(r.PullRequest.HeadSHA) || !oneOf(r.PullRequest.UpstreamChecks, "pending", "passed", "failed", "unknown") {
			return nil, errors.New("invalid pull request evidence")
		}
		if r.ResultSHA == nil || *r.ResultSHA != r.PullRequest.HeadSHA || r.ResultTreeDigest == nil {
			return nil, errors.New("pull request head must match immutable result SHA")
		}
	}
	if r.Usage.Available && (r.Usage.TotalTokens == nil || *r.Usage.TotalTokens < 0 || r.Usage.Source == nil || *r.Usage.Source == "") {
		return nil, errors.New("available usage requires measured nonnegative tokens and source")
	}
	if !r.Usage.Available && (r.Usage.TotalTokens != nil || r.Usage.Source != nil) {
		return nil, errors.New("unavailable usage must have null measurement and source")
	}
	for _, c := range r.Checks {
		if c.ID == "" || c.Passed && (c.ExitCode == nil || *c.ExitCode != 0 || c.TimedOut) {
			return nil, fmt.Errorf("invalid evidence for check %q", c.ID)
		}
	}
	if !oneOf(r.Review.Status, "passed", "blocked", "not_run") {
		return nil, errors.New("invalid review status")
	}
	if r.Status == "awaiting_review" {
		if r.TaskID == nil || r.ResultSHA == nil || r.ResultTreeDigest == nil || r.LeaseGeneration == nil || r.PullRequest == nil || r.Review.Status != "passed" || len(r.Checks) == 0 {
			return nil, errors.New("awaiting_review lacks handoff evidence")
		}
		for _, c := range r.Checks {
			if c.Required && (!c.Passed || c.ExitCode == nil || *c.ExitCode != 0 || c.TimedOut) {
				return nil, errors.New("awaiting_review includes failed required check")
			}
		}
	}
	if r.Status == "no_work" && (r.TaskID != nil || r.ResultSHA != nil || r.ResultTreeDigest != nil || r.PullRequest != nil) {
		return nil, errors.New("no_work cannot identify a task, result, or PR")
	}
	for _, s := range r.Limitations {
		if s == "" {
			return nil, errors.New("empty limitation")
		}
	}
	return json.Marshal(r)
}
func oneOf(s string, choices ...string) bool {
	for _, c := range choices {
		if s == c {
			return true
		}
	}
	return false
}
