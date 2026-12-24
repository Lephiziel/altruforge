// Package task discovers, filters, selects, and claims project-authorized GitHub issues.
package task

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/google/uuid"
)

const (
	DefaultClaimAttempts = 3
	MaxRankCandidates    = 20
	DefaultRankTimeout   = 15 * time.Second
)

var (
	ErrRankingUnavailable     = errors.New("agent-ranked selection requires a ranking provider")
	ErrRankingInvalid         = errors.New("ranker selected an issue outside the eligible candidate set")
	ErrSelectionBudget        = errors.New("task selection claim budget exhausted")
	ErrUnexpectedEligibleTask = errors.New("no-work acceptance found eligible work; refusing to rank or claim")
	criteriaHeading           = regexp.MustCompile(`(?i)^#{1,6}\s+acceptance\s+criteria\s*$`)
	criteriaBullet            = regexp.MustCompile(`^\s*(?:[-*+]\s+|\d+[.)]\s+)(.*)$`)
	criteriaCheckbox          = regexp.MustCompile(`^\[[ xX]\]\s*`)
	harnessRunMarker          = regexp.MustCompile(`<!--\s*altruforge-run:(run_[0-9a-f]{32})\s*-->`)
	harnessTaskMarker         = regexp.MustCompile(`<!--\s*altruforge-task:(github:[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*)\s*-->`)
	placeholderCriteriaText   = map[string]bool{
		"tbd": true, "todo": true, "n/a": true, "none": true,
		"to be determined": true, "to be defined": true, "not applicable": true,
	}
)

type Candidate struct {
	Number   int
	State    string
	Title    string
	Body     string
	Labels   []string
	Created  time.Time
	Criteria []string
}

// CandidateSnapshot freezes the untrusted issue data used for one selection.
// Its digest is carried into the run checkpoint and publication handoff.
type CandidateSnapshot struct {
	TaskID          string    `json:"task_id"`
	Number          int       `json:"number"`
	State           string    `json:"state"`
	Title           string    `json:"title"`
	Body            string    `json:"body"`
	Labels          []string  `json:"labels"`
	Created         time.Time `json:"created_at"`
	Criteria        []string  `json:"acceptance_criteria"`
	CandidateSHA256 string    `json:"candidate_sha256"`
}

func SnapshotCandidate(repository string, c Candidate) CandidateSnapshot {
	snapshot := CandidateSnapshot{
		TaskID: c.TaskID(repository), Number: c.Number, State: c.State, Title: c.Title,
		Body: c.Body, Labels: append([]string(nil), c.Labels...), Created: c.Created.UTC(),
		Criteria: append([]string(nil), c.Criteria...),
	}
	payload, _ := json.Marshal(struct {
		TaskID   string    `json:"task_id"`
		Number   int       `json:"number"`
		State    string    `json:"state"`
		Title    string    `json:"title"`
		Body     string    `json:"body"`
		Labels   []string  `json:"labels"`
		Created  time.Time `json:"created_at"`
		Criteria []string  `json:"criteria"`
	}{
		snapshot.TaskID, snapshot.Number, snapshot.State, snapshot.Title,
		snapshot.Body, snapshot.Labels, snapshot.Created, snapshot.Criteria,
	})
	sum := sha256.Sum256(payload)
	snapshot.CandidateSHA256 = hex.EncodeToString(sum[:])
	return snapshot
}

func (c Candidate) TaskID(repository string) string {
	return "github:" + repository + "#" + fmt.Sprint(c.Number)
}

type Source interface {
	ListIssues(context.Context) ([]Candidate, error)
	OpenHarnessPRTasks(context.Context) (map[string]bool, error)
}

// Ranker returns one task ID from the provided eligible subset. It receives issue
// text only as untrusted data and has no policy or tool authority.
type Ranker interface {
	Rank(context.Context, []Candidate) (taskID string, err error)
}

// LeaseClaimer submits a contributor-authorized request to the trusted
// coordinator and returns its authoritative lease result.
type LeaseClaimer interface {
	Claim(context.Context, coordinator.Request) (*coordinator.Lease, error)
}

type RunJournal interface {
	Get(context.Context, string) (store.Run, error)
	Transition(context.Context, string, store.State, string, string, json.RawMessage) (store.Run, error)
	SaveCheckpoint(context.Context, string, json.RawMessage, string) error
	BeginSideEffect(context.Context, string, string, string, json.RawMessage) error
	SetSideEffectStatus(context.Context, string, string, string) error
}

type Selector struct {
	Source            Source
	Backend           coordinator.Backend
	Claimer           LeaseClaimer
	Journal           RunJournal
	Ranker            Ranker
	MaxClaimAttempts  int
	MaxRankCandidates int
	RankTimeout       time.Duration
	NoWorkOnly        bool
}

type sideEffectReader interface {
	SideEffects(context.Context, string) ([]store.SideEffect, error)
}

type Request struct {
	RunID        string
	Repository   string
	Holder       coordinator.Holder
	BaseSHA      string
	BaseRef      string
	PolicyDigest string
	Policy       manifest.Manifest
}

type Result struct {
	NoWork    bool
	Candidate Candidate
	Lease     *coordinator.Lease
	Reason    string
}

// EligibilitySummary is the deterministic, policy-only result shared by run
// selection and read-only previews. Counts are categorized by the first
// matching exclusion so they are stable and add up to the inspected issues.
type EligibilitySummary struct {
	Candidates []Candidate    `json:"candidates"`
	Excluded   map[string]int `json:"excluded"`
	Inspected  int            `json:"inspected"`
}

// FilterCandidates applies the same deterministic eligibility rules to a
// frozen issue/coordinator snapshot. It performs no I/O and never ranks.
func FilterCandidates(repository string, issues []Candidate, openPRTasks map[string]bool, state coordinator.State, serverNow time.Time, policy manifest.Manifest) (EligibilitySummary, error) {
	if !repositoryPattern.MatchString(repository) {
		return EligibilitySummary{}, errors.New("repository must be owner/name")
	}
	result := EligibilitySummary{Inspected: len(issues), Excluded: map[string]int{}}
	publishedTasks := make(map[string]bool, len(state.Published))
	for _, pull := range state.Published {
		publishedTasks[pull.TaskID] = true
	}
	for _, issue := range issues {
		if issue.Number < 1 || len(issue.Title) > 1024 || len(issue.Body) > 1<<20 || len(issue.Labels) > 100 {
			return EligibilitySummary{}, fmt.Errorf("GitHub issue source returned invalid or oversized issue #%d", issue.Number)
		}
		exclusion := ""
		switch {
		case issue.State != "open":
			exclusion = "not_open"
		case !matchesLabels(issue.Labels, policy.Tasks.RequiredLabels, policy.Tasks.ExcludedLabels):
			exclusion = "labels"
		default:
			issue.Criteria = ActionableCriteria(issue.Body)
			if len(issue.Criteria) == 0 {
				exclusion = "missing_acceptance_criteria"
			} else {
				taskID := issue.TaskID(repository)
				_, reserved := state.Reservations[taskID]
				switch {
				case openPRTasks[taskID]:
					exclusion = "open_pull_request"
				case publishedTasks[taskID]:
					exclusion = "published"
				case reserved:
					exclusion = "reserved"
				case state.Leases[taskID].TaskID != "" && state.Leases[taskID].ExpiresAt.After(serverNow):
					exclusion = "leased"
				}
			}
		}
		if exclusion != "" {
			result.Excluded[exclusion]++
			continue
		}
		result.Candidates = append(result.Candidates, issue)
	}
	sort.Slice(result.Candidates, func(i, j int) bool {
		if result.Candidates[i].Created.Equal(result.Candidates[j].Created) {
			return result.Candidates[i].Number < result.Candidates[j].Number
		}
		return result.Candidates[i].Created.Before(result.Candidates[j].Created)
	})
	return result, nil
}

// ActionableCriteria requires an explicit Acceptance Criteria heading and at
// least one non-placeholder list item. Other issue prose is never interpreted
// as authority or used to expand the project policy.
func ActionableCriteria(body string) []string {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	inside := false
	var criteria []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inside {
			if criteriaHeading.MatchString(trimmed) {
				inside = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			break
		}
		match := criteriaBullet.FindStringSubmatch(line)
		if len(match) != 2 {
			continue
		}
		item := strings.TrimSpace(match[1])
		item = strings.TrimSpace(criteriaCheckbox.ReplaceAllString(item, ""))
		if item == "" || placeholderCriteriaText[strings.ToLower(strings.Trim(item, ".:;"))] {
			continue
		}
		criteria = append(criteria, item)
	}
	return criteria
}

func (s *Selector) Select(ctx context.Context, req Request) (Result, error) {
	if s == nil || s.Source == nil || s.Backend == nil || s.Journal == nil {
		return Result{}, errors.New("task source, coordinator backend, and run journal are required")
	}
	if !repositoryPattern.MatchString(req.Repository) {
		return Result{}, errors.New("repository must be owner/name")
	}
	if !runIDPattern.MatchString(req.RunID) || req.Holder.GitHubUserID < 1 || req.Holder.GitHubLogin == "" || !commitPattern.MatchString(strings.ToLower(req.BaseSHA)) || req.BaseRef == "" || req.BaseRef != req.Policy.Project.DefaultBranch || !policyDigestPattern.MatchString(req.PolicyDigest) {
		return Result{}, errors.New("selection requires run, authenticated holder, pinned base, branch, and policy digest")
	}
	if !req.Policy.Enabled || req.Policy.Tasks.Source != "github_issues" {
		return Result{}, errors.New("project is disabled or does not use GitHub issues")
	}
	if !strings.EqualFold(req.Policy.Project.Repository, req.Repository) {
		return Result{}, errors.New("selection repository does not match the trusted project policy")
	}
	if req.Policy.Tasks.MaxActiveLeases < 1 || req.Policy.Tasks.MaxOpenPullRequests < 1 || req.Policy.Limits.MaxDurationSeconds < 60 || req.Policy.Limits.MaxDurationSeconds > 86400 {
		return Result{}, errors.New("project lease, open-PR, and run-duration limits are invalid")
	}
	if req.Policy.Tasks.Selection != "oldest_first" && req.Policy.Tasks.Selection != "agent_ranked" {
		return Result{}, fmt.Errorf("unsupported task selection strategy %q", req.Policy.Tasks.Selection)
	}
	if recovered, ok, recoverErr := s.recoverGrantedClaim(ctx, req); recoverErr != nil {
		return Result{}, recoverErr
	} else if ok {
		return recovered, nil
	}
	attempts := s.MaxClaimAttempts
	if attempts <= 0 {
		attempts = DefaultClaimAttempts
	}
	attempts = min(attempts, DefaultClaimAttempts)
	for attempt := 1; attempt <= attempts; attempt++ {
		candidates, err := s.eligible(ctx, req)
		if err != nil {
			return Result{}, err
		}
		if len(candidates) == 0 {
			if err = s.recordNoWork(ctx, req.RunID, attempt); err != nil {
				return Result{}, err
			}
			return Result{NoWork: true}, nil
		}
		if s.NoWorkOnly {
			return Result{}, ErrUnexpectedEligibleTask
		}
		selected, reason, err := s.selectCandidate(ctx, candidates, req.Policy.Tasks.Selection, req.Repository)
		if err != nil {
			return Result{}, err
		}
		claim := coordinator.Request{
			RequestID:       fmt.Sprintf("task-claim-%s-%d-%d", req.RunID, selected.Number, attempt),
			Action:          "claim",
			TaskID:          selected.TaskID(req.Repository),
			RunID:           req.RunID,
			Holder:          req.Holder,
			BaseSHA:         strings.ToLower(req.BaseSHA),
			BaseRef:         req.BaseRef,
			Policy:          "sha256:" + strings.TrimPrefix(req.PolicyDigest, "sha256:"),
			DurationSeconds: int64(req.Policy.Limits.MaxDurationSeconds),
		}
		if claim.DurationSeconds < 60 || claim.DurationSeconds > 86400 {
			return Result{}, errors.New("project task lease duration must be between 60 and 86400 seconds")
		}
		snapshot := SnapshotCandidate(req.Repository, selected)
		if err = s.saveCandidateSnapshot(ctx, req.RunID, snapshot, attempt); err != nil {
			return Result{}, err
		}
		if _, err = s.Journal.Transition(ctx, req.RunID, store.Claiming,
			fmt.Sprintf("task-claiming-%s-%d", req.RunID, attempt),
			"run.state_changed", json.RawMessage(`{"state":"claiming"}`)); err != nil {
			return Result{}, fmt.Errorf("persist task claim phase: %w", err)
		}
		selectionID := fmt.Sprintf("task-selected-%s-%d", req.RunID, attempt)
		selectionData, _ := json.Marshal(struct {
			TaskID             string   `json:"task_id"`
			IssueNumber        int      `json:"issue_number"`
			Title              string   `json:"title"`
			AcceptanceCriteria []string `json:"acceptance_criteria"`
			SelectionReason    string   `json:"selection_reason"`
			CandidateAttempt   int      `json:"candidate_attempt"`
		}{claim.TaskID, selected.Number, selected.Title, selected.Criteria, reason, attempt})
		if _, err = s.Journal.Transition(ctx, req.RunID, store.Claiming, selectionID, "task.selected", selectionData); err != nil {
			return Result{}, fmt.Errorf("persist task selection event: %w", err)
		}
		effectID := "lease-" + strings.TrimPrefix(claim.RequestID, "task-claim-")
		claimData, _ := json.Marshal(claim)
		if err = s.Journal.BeginSideEffect(ctx, req.RunID, effectID, "github_task_lease", claimData); err != nil {
			return Result{}, fmt.Errorf("persist lease claim intent: %w", err)
		}
		var lease *coordinator.Lease
		var claimErr error
		if s.Claimer != nil {
			lease, claimErr = s.Claimer.Claim(ctx, claim)
		} else {
			engine := coordinator.Engine{Backend: s.Backend, Limits: coordinator.Limits{MaxActiveLeases: req.Policy.Tasks.MaxActiveLeases, MaxOpenPullRequests: req.Policy.Tasks.MaxOpenPullRequests}}
			var grant coordinator.Result
			grant, claimErr = engine.Do(ctx, claim)
			lease = grant.Lease
		}
		if claimErr == nil {
			if lease == nil {
				return Result{}, errors.New("coordinator returned success without a lease")
			}
			if err = s.Journal.SetSideEffectStatus(ctx, req.RunID, effectID, "complete"); err != nil {
				return Result{}, fmt.Errorf("persist acquired lease result: %w", err)
			}
			if err = s.ensureClaimingPhase(ctx, req.RunID); err != nil {
				return Result{}, err
			}
			return Result{Candidate: selected, Lease: lease, Reason: reason}, nil
		}
		if !errors.Is(claimErr, coordinator.ErrTaskUnavailable) && !errors.Is(claimErr, coordinator.ErrContended) {
			return Result{}, claimErr
		}
		if err = s.Journal.SetSideEffectStatus(ctx, req.RunID, effectID, "observed"); err != nil {
			return Result{}, fmt.Errorf("persist lease claim conflict: %w", err)
		}
		if _, err = s.Journal.Transition(ctx, req.RunID, store.Selecting, "task-reselect-"+req.RunID+fmt.Sprintf("-%d", attempt), "run.state_changed", json.RawMessage(`{"state":"selecting","reason":"lease_conflict"}`)); err != nil {
			return Result{}, fmt.Errorf("return run to selection after lease conflict: %w", err)
		}
	}
	return Result{}, ErrSelectionBudget
}

// recoverGrantedClaim closes the crash window after the coordinator grants a
// lease but before the orchestrator persists the selected task checkpoint.
// The claim intent and immutable candidate are durable before the external
// request; recovery reads the authoritative grant and returns that same task,
// rather than rediscovering a queue from which the run's own lease is excluded.
func (s *Selector) recoverGrantedClaim(ctx context.Context, req Request) (Result, bool, error) {
	reader, ok := s.Journal.(sideEffectReader)
	if !ok {
		return Result{}, false, nil
	}
	run, err := s.Journal.Get(ctx, req.RunID)
	if err != nil {
		return Result{}, false, fmt.Errorf("load run before claim recovery: %w", err)
	}
	var checkpoint struct {
		Candidate *CandidateSnapshot `json:"selected_candidate"`
	}
	if err = json.Unmarshal(run.Checkpoint, &checkpoint); err != nil {
		return Result{}, false, fmt.Errorf("decode selected candidate for claim recovery: %w", err)
	}
	if checkpoint.Candidate == nil {
		return Result{}, false, nil
	}
	snapshot := checkpoint.Candidate
	candidate := Candidate{
		Number: snapshot.Number, State: snapshot.State, Title: snapshot.Title,
		Body: snapshot.Body, Labels: snapshot.Labels, Created: snapshot.Created,
		Criteria: snapshot.Criteria,
	}
	if snapshot.TaskID != candidate.TaskID(req.Repository) ||
		snapshot.CandidateSHA256 != SnapshotCandidate(req.Repository, candidate).CandidateSHA256 {
		return Result{}, false, errors.New("saved candidate snapshot failed claim-recovery validation")
	}
	effects, err := reader.SideEffects(ctx, req.RunID)
	if err != nil {
		return Result{}, false, fmt.Errorf("load claim intents for recovery: %w", err)
	}
	for i := len(effects) - 1; i >= 0; i-- {
		effect := effects[i]
		if effect.Kind != "github_task_lease" {
			continue
		}
		var claim coordinator.Request
		if err = json.Unmarshal(effect.Payload, &claim); err != nil {
			return Result{}, false, fmt.Errorf("decode durable task claim intent: %w", err)
		}
		if claim.RunID != req.RunID || claim.TaskID != snapshot.TaskID ||
			claim.Action != "claim" || claim.Holder != req.Holder ||
			claim.BaseSHA != strings.ToLower(req.BaseSHA) || claim.BaseRef != req.BaseRef ||
			claim.Policy != "sha256:"+strings.TrimPrefix(req.PolicyDigest, "sha256:") ||
			claim.DurationSeconds != int64(req.Policy.Limits.MaxDurationSeconds) {
			continue
		}
		state, _, now, readErr := s.Backend.Read(ctx)
		if readErr != nil {
			return Result{}, false, fmt.Errorf("reconcile durable task claim: %w", readErr)
		}
		lease, exists := state.Leases[claim.TaskID]
		if !exists || !lease.ExpiresAt.After(now) ||
			lease.RunID != claim.RunID || lease.TaskID != claim.TaskID ||
			lease.Holder != claim.Holder || lease.BaseSHA != claim.BaseSHA ||
			lease.BaseRef != claim.BaseRef || lease.PolicyDigest != claim.Policy {
			continue
		}
		if err = s.Journal.SetSideEffectStatus(ctx, req.RunID, effect.ID, "complete"); err != nil {
			return Result{}, false, fmt.Errorf("persist reconciled task lease: %w", err)
		}
		if err = s.ensureClaimingPhase(ctx, req.RunID); err != nil {
			return Result{}, false, err
		}
		copy := lease
		reason := "recovered_existing_claim"
		return Result{Candidate: candidate, Lease: &copy, Reason: reason}, true, nil
	}
	return Result{}, false, nil
}

func (s *Selector) ensureClaimingPhase(ctx context.Context, runID string) error {
	run, err := s.Journal.Get(ctx, runID)
	if err != nil {
		return fmt.Errorf("load run before restoring claim phase: %w", err)
	}
	if run.State == store.Claiming {
		return nil
	}
	if run.State != store.Selecting {
		return fmt.Errorf("cannot restore task claim from run state %s", run.State)
	}
	if _, err = s.Journal.Transition(ctx, runID, store.Claiming,
		"task-claim-granted-"+runID+"-"+uuid.NewString(),
		"run.state_changed", json.RawMessage(`{"state":"claiming","resume":true}`)); err != nil {
		return fmt.Errorf("persist granted task claim phase: %w", err)
	}
	return nil
}

func (s *Selector) saveCandidateSnapshot(ctx context.Context, runID string, snapshot CandidateSnapshot, attempt int) error {
	run, err := s.Journal.Get(ctx, runID)
	if err != nil {
		return fmt.Errorf("load run before persisting selected candidate: %w", err)
	}
	data := map[string]json.RawMessage{}
	if len(run.Checkpoint) > 0 {
		if err = json.Unmarshal(run.Checkpoint, &data); err != nil || data == nil {
			return errors.New("run checkpoint is invalid before selected candidate persistence")
		}
	}
	encodedSnapshot, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	data["selected_candidate"] = encodedSnapshot
	encoded, err := json.Marshal(data)
	if err != nil {
		return err
	}
	eventID := fmt.Sprintf("candidate-snapshot-%s-%d", runID, attempt)
	if err = s.Journal.SaveCheckpoint(ctx, runID, encoded, eventID); err != nil {
		return fmt.Errorf("persist immutable selected candidate: %w", err)
	}
	return nil
}

func (s *Selector) eligible(ctx context.Context, req Request) ([]Candidate, error) {
	issues, err := s.Source.ListIssues(ctx)
	if err != nil {
		return nil, fmt.Errorf("discover GitHub issues: %w", err)
	}
	openPRTasks, err := s.Source.OpenHarnessPRTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("discover existing harness pull requests: %w", err)
	}
	state, _, now, err := s.Backend.Read(ctx)
	if err != nil {
		return nil, fmt.Errorf("read authoritative lease state: %w", err)
	}
	summary, err := FilterCandidates(req.Repository, issues, openPRTasks, state, now, req.Policy)
	if err != nil {
		return nil, err
	}
	return summary.Candidates, nil
}

func (s *Selector) selectCandidate(ctx context.Context, eligible []Candidate, strategy, repository string) (Candidate, string, error) {
	if strategy == "oldest_first" {
		return eligible[0], "oldest eligible issue by creation time, then issue number", nil
	}
	if s.Ranker == nil {
		return Candidate{}, "", ErrRankingUnavailable
	}
	limit := s.MaxRankCandidates
	if limit <= 0 || limit > MaxRankCandidates {
		limit = MaxRankCandidates
	}
	bounded := eligible[:min(len(eligible), limit)]
	timeout := s.RankTimeout
	if timeout <= 0 || timeout > DefaultRankTimeout {
		timeout = DefaultRankTimeout
	}
	rankCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	taskID, err := s.Ranker.Rank(rankCtx, append([]Candidate(nil), bounded...))
	if err != nil {
		return Candidate{}, "", fmt.Errorf("rank eligible GitHub issues: %w", err)
	}
	if err = rankCtx.Err(); err != nil {
		return Candidate{}, "", fmt.Errorf("agent ranking exceeded its time budget: %w", err)
	}
	for _, candidate := range bounded {
		if candidate.TaskID(repository) == taskID {
			return candidate, "agent-ranked among the bounded eligible candidate set", nil
		}
	}
	return Candidate{}, "", fmt.Errorf("%w: %q", ErrRankingInvalid, taskID)
}

func (s *Selector) recordNoWork(ctx context.Context, runID string, attempt int) error {
	data := json.RawMessage(`{"state":"no_work","reason":"no_permitted_github_issue"}`)
	_, err := s.Journal.Transition(ctx, runID, store.NoWork, fmt.Sprintf("task-no-work-%s-%d", runID, attempt), "run.state_changed", data)
	if err != nil {
		return fmt.Errorf("persist no_work outcome: %w", err)
	}
	return nil
}

func matchesLabels(labels, required, excluded []string) bool {
	set := make(map[string]bool, len(labels))
	for _, label := range labels {
		set[strings.ToLower(strings.TrimSpace(label))] = true
	}
	for _, label := range required {
		if !set[strings.ToLower(label)] {
			return false
		}
	}
	for _, label := range excluded {
		if set[strings.ToLower(label)] {
			return false
		}
	}
	return true
}

var (
	repositoryPattern   = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	runIDPattern        = regexp.MustCompile(`^run_[0-9a-f]{32}$`)
	commitPattern       = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	policyDigestPattern = regexp.MustCompile(`^(?:sha256:)?[0-9a-f]{64}$`)
)
