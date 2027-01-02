// Package publish validates verified run evidence and coordinates idempotent
// Draft PR handoff through an explicitly authorized GitHub target.
package publish

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/google/uuid"
)

var (
	runPattern   = regexp.MustCompile(`^run_[0-9a-f]{32}$`)
	taskPattern  = regexp.MustCompile(`^github:[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*$`)
	repoPattern  = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	leasePattern = regexp.MustCompile(`^lease_[0-9a-f]{32}$`)
	shaPattern   = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	digest       = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	snapshotHash = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Evidence is the immutable data authorized for publication.
type Evidence struct {
	RunID, TaskID, LeaseID, BaseSHA, BaseRef, PolicyDigest string
	Generation                                             uint64
	ActorID                                                int64
	ActorLogin, Repository, Fork, Workspace, ResultSHA     string
	Target, BranchPrefix                                   string
	TargetOwnerID                                          int64
	ResultTreeDigest, Title, Scope, Summary                string
	Recovery                                               *coordinator.RecoveryBinding
	Checks                                                 []Check
	Limitations                                            []string
	ConsentDigest                                          string
	LegacyAuto                                             bool
}

// Consent binds an explicit contributor action to the immutable publication
// identity shown by the review command.
type Consent struct {
	ActorID    int64  `json:"actor_id"`
	TaskID     string `json:"task_id"`
	LeaseID    string `json:"lease_id"`
	Generation uint64 `json:"generation"`
	BaseSHA    string `json:"base_sha"`
	Result     string `json:"result_sha"`
	ResultTree string `json:"result_tree_digest"`
	Policy     string `json:"policy_digest"`
	Target     string `json:"target"`
	Digest     string `json:"digest"`
}

type Check struct {
	ID       string `json:"id"`
	Required bool   `json:"required"`
	ExitCode *int   `json:"exit_code"`
	TimedOut bool   `json:"timed_out"`
	Passed   bool   `json:"passed"`
}

type PullRequest struct {
	Number  int    `json:"number"`
	URL     string `json:"url"`
	Draft   bool   `json:"draft"`
	State   string `json:"state,omitempty"`
	HeadSHA string `json:"head_sha"`
	Checks  string `json:"upstream_checks"`
}

// Journal is implemented by the durable run store.
type Journal interface {
	Get(context.Context, string) (store.Run, error)
	Transition(context.Context, string, store.State, string, string, json.RawMessage) (store.Run, error)
	SaveCheckpoint(context.Context, string, json.RawMessage, string) error
	BeginSideEffect(context.Context, string, string, string, json.RawMessage) error
	SetSideEffectStatus(context.Context, string, string, string) error
}

// Authority must re-read the coordinator's current lease and perform its
// idempotent publish registration. It must reject stale generations.
type Authority interface {
	Authorize(context.Context, Evidence) error
	RecordPublished(context.Context, Evidence, PullRequest) error
}

// Forge reconciles by stable run/task identity before performing any write.
// PushResult must push exactly the immutable commit, never a mutable workspace
// branch tip.
type Forge interface {
	Find(context.Context, Evidence) (PullRequest, bool, error)
	PushResult(context.Context, Evidence, string) error
	CreateDraft(context.Context, Evidence, string, string) (PullRequest, error)
}

type Publisher struct {
	Journal   Journal
	Authority Authority
	Forge     Forge
}

var runLocks = struct {
	sync.Mutex
	byRun map[string]*runLock
}{byRun: map[string]*runLock{}}

type runLock struct {
	mu   sync.Mutex
	refs int
}

func lockRun(runID string) func() {
	runLocks.Lock()
	entry := runLocks.byRun[runID]
	if entry == nil {
		entry = &runLock{}
		runLocks.byRun[runID] = entry
	}
	entry.refs++
	runLocks.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		runLocks.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(runLocks.byRun, runID)
		}
		runLocks.Unlock()
	}
}

type Result struct {
	Run store.Run
	PR  PullRequest
}

// Publish is safe to retry with the same run and evidence. A failed or
// ambiguous Forge operation leaves a durable intent; retries reconcile before
// attempting another external write.
func (p Publisher) Publish(ctx context.Context, e Evidence) (Result, error) {
	if p.Journal == nil || p.Authority == nil || p.Forge == nil {
		return Result{}, errors.New("publication journal, authority, and forge are required")
	}
	if err := validate(e); err != nil {
		return Result{}, err
	}
	unlock := lockRun(e.RunID)
	defer unlock()
	run, err := p.Journal.Get(ctx, e.RunID)
	if err != nil {
		return Result{}, fmt.Errorf("load run: %w", err)
	}
	if run.State == store.AwaitingReview {
		pr, err := completedPR(run, e)
		if err != nil {
			return Result{Run: run}, err
		}
		if err = p.Journal.SetSideEffectStatus(ctx, e.RunID, "draft-pr-"+e.RunID, "complete"); err != nil {
			return Result{Run: run, PR: pr}, fmt.Errorf("repair completed publication side-effect status: %w", err)
		}
		return Result{Run: run, PR: pr}, nil
	}
	if e.LegacyAuto {
		if run.State != store.Paused && run.State != store.Publishing {
			return Result{}, fmt.Errorf("legacy publication requires paused verified run, got %s", run.State)
		}
	} else if run.State != store.AwaitingConsent && run.State != store.Paused && run.State != store.Publishing {
		return Result{}, fmt.Errorf("publication requires explicit contributor consent, got %s", run.State)
	}
	if err = verifyCheckpoint(run, e); err != nil {
		return Result{}, err
	}
	if !e.LegacyAuto {
		if err = VerifyConsent(run, e); err != nil {
			return Result{}, err
		}
	}
	intentID := "draft-pr-" + e.RunID
	intent, _ := json.Marshal(struct {
		RunID      string `json:"run_id"`
		TaskID     string `json:"task_id"`
		LeaseID    string `json:"lease_id"`
		Generation uint64 `json:"generation"`
		ResultSHA  string `json:"result_sha"`
		TreeDigest string `json:"result_tree_digest"`
	}{e.RunID, e.TaskID, e.LeaseID, e.Generation, e.ResultSHA, e.ResultTreeDigest})
	if err = p.Journal.BeginSideEffect(ctx, e.RunID, intentID, "draft_pr", intent); err != nil {
		return Result{}, fmt.Errorf("persist publication intent: %w", err)
	}
	if run.State == store.AwaitingConsent || run.State == store.Paused {
		run, err = p.Journal.Transition(ctx, e.RunID, store.Publishing, intentID+"-state-"+uuid.NewString(), "run.state_changed", json.RawMessage(`{"state":"publishing"}`))
		if err != nil {
			return Result{}, fmt.Errorf("persist publishing state: %w", err)
		}
	}
	// The durable intent and publishing state precede even the coordinator
	// lease read, so recovery always reconciles any external observation.
	if err = p.Authority.Authorize(ctx, e); err != nil {
		return Result{Run: run}, fmt.Errorf("publication is not currently authorized: %w", err)
	}

	pr, found, err := p.Forge.Find(ctx, e)
	if err != nil {
		return Result{Run: run}, fmt.Errorf("reconcile existing Draft PR: %w", err)
	}
	if found {
		if pr.State == "closed" || pr.State == "merged" {
			if err = p.Journal.SetSideEffectStatus(ctx, e.RunID, intentID, "observed"); err != nil {
				return Result{Run: run, PR: pr}, fmt.Errorf("persist observed closed publication PR: %w", err)
			}
			blocked, transitionErr := p.Journal.Transition(ctx, e.RunID, store.Blocked,
				intentID+"-closed-pr-"+uuid.NewString(), "run.state_changed",
				json.RawMessage(`{"state":"blocked","reason":"matching_publication_pr_closed"}`))
			if transitionErr != nil {
				return Result{Run: run, PR: pr}, fmt.Errorf("matching publication PR #%d is %s; refusing duplicate and failed to persist blocked outcome: %w", pr.Number, pr.State, transitionErr)
			}
			return Result{Run: blocked, PR: pr}, fmt.Errorf("matching publication PR #%d is %s; refusing to create another PR for this run", pr.Number, pr.State)
		}
		if err = checkPR(pr, e); err != nil {
			return Result{Run: run}, err
		}
	} else {
		branch := branchFor(e)
		// Pushes are deterministic and constrained to the immutable result SHA.
		if err = p.Forge.PushResult(ctx, e, branch); err != nil {
			return Result{Run: run}, fmt.Errorf("push immutable result to authorized publication target (retry reconciles before writing): %w", err)
		}
		body, bodyErr := RenderDescription(e)
		if bodyErr != nil {
			return Result{Run: run}, bodyErr
		}
		pr, err = p.Forge.CreateDraft(ctx, e, branch, body)
		if err != nil {
			// A lost response is not failure: persist no negative observation.
			return Result{Run: run}, fmt.Errorf("Draft PR creation is ambiguous; retry with the same run to reconcile: %w", err)
		}
		if err = checkPR(pr, e); err != nil {
			return Result{Run: run}, err
		}
	}
	if err = p.Authority.RecordPublished(ctx, e, pr); err != nil {
		return Result{Run: run, PR: pr}, fmt.Errorf("Draft PR exists but coordinator registration is unresolved; retry/reconcile: %w", err)
	}
	if err = p.Journal.SetSideEffectStatus(ctx, e.RunID, intentID, "observed"); err != nil {
		return Result{Run: run, PR: pr}, fmt.Errorf("persist observed Draft PR: %w", err)
	}
	var checkpointData map[string]json.RawMessage
	if json.Unmarshal(run.Checkpoint, &checkpointData) != nil || checkpointData == nil {
		return Result{Run: run, PR: pr}, errors.New("cannot preserve verified checkpoint while recording publication")
	}
	published, _ := json.Marshal(struct {
		RunID            string      `json:"run_id"`
		TaskID           string      `json:"task_id"`
		ResultSHA        string      `json:"result_sha"`
		ResultTreeDigest string      `json:"result_tree_digest"`
		PR               PullRequest `json:"pull_request"`
	}{e.RunID, e.TaskID, e.ResultSHA, e.ResultTreeDigest, pr})
	checkpointData["publication"] = published
	checkpoint, _ := json.Marshal(checkpointData)
	if err = p.Journal.SaveCheckpoint(ctx, e.RunID, checkpoint, intentID+"-result"); err != nil {
		return Result{Run: run, PR: pr}, fmt.Errorf("persist publication result: %w", err)
	}
	run, err = p.Journal.Transition(ctx, e.RunID, store.AwaitingReview, intentID+"-awaiting-review", "publication.created", json.RawMessage(`{"state":"awaiting_review"}`))
	if err != nil {
		return Result{Run: run, PR: pr}, fmt.Errorf("persist awaiting_review outcome: %w", err)
	}
	if err = p.Journal.SetSideEffectStatus(ctx, e.RunID, intentID, "complete"); err != nil {
		return Result{Run: run, PR: pr}, fmt.Errorf("complete publication record: %w", err)
	}
	return Result{Run: run, PR: pr}, nil
}

// ConsentFor creates the approval identity shown to the contributor. The
// caller persists it only after an affirmative submit action.
func ConsentFor(e Evidence) (Consent, error) {
	if err := validate(e); err != nil {
		return Consent{}, err
	}
	c := Consent{
		ActorID: e.ActorID, TaskID: e.TaskID, LeaseID: e.LeaseID, Generation: e.Generation,
		BaseSHA: e.BaseSHA, Result: e.ResultSHA, ResultTree: e.ResultTreeDigest, Policy: normalizePolicy(e.PolicyDigest),
		Target: PublicationTarget(e),
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return Consent{}, err
	}
	sum := sha256.Sum256(raw)
	c.Digest = hex.EncodeToString(sum[:])
	return c, nil
}

// PublicationTarget describes the upstream PR destination and exact source
// branch that will supply its immutable head.
func PublicationTarget(e Evidence) string {
	target := e.Repository + ":" + e.BaseRef + " <- " + publicationRepository(e) + ":" + branchFor(e)
	if e.Target == "owner" {
		target += " [same-repository owner route]"
	}
	return target
}

func branchFor(e Evidence) string {
	prefix := e.BranchPrefix
	if prefix == "" {
		prefix = "altruforge/"
	}
	return prefix + e.RunID
}

func publicationRepository(e Evidence) string {
	if e.Target == "owner" {
		return e.Repository
	}
	return e.Fork
}

func validBranchPrefix(prefix string) bool {
	if !strings.HasSuffix(prefix, "/") || len(prefix) < 2 || strings.HasPrefix(prefix, "/") ||
		strings.ContainsAny(prefix, " ~^:?*[\\\x00\r\n") || strings.Contains(prefix, "..") ||
		strings.Contains(prefix, "@{") {
		return false
	}
	for _, segment := range strings.Split(strings.TrimSuffix(prefix, "/"), "/") {
		if segment == "" || strings.HasPrefix(segment, ".") || strings.HasSuffix(segment, ".") ||
			strings.HasSuffix(segment, ".lock") {
			return false
		}
	}
	return true
}

// VerifyConsent rejects an approval for another actor, base, result, policy,
// or upstream target.
func VerifyConsent(run store.Run, e Evidence) error {
	var cp struct {
		Consent Consent `json:"publication_consent"`
	}
	if json.Unmarshal(run.Checkpoint, &cp) != nil || cp.Consent.Digest == "" {
		return errors.New("publication requires persisted explicit consent")
	}
	expected, err := ConsentFor(e)
	if err != nil {
		return err
	}
	if cp.Consent.ActorID != expected.ActorID || cp.Consent.TaskID != expected.TaskID ||
		cp.Consent.LeaseID != expected.LeaseID || cp.Consent.Generation != expected.Generation ||
		cp.Consent.BaseSHA != expected.BaseSHA ||
		cp.Consent.Result != expected.Result || cp.Consent.ResultTree != expected.ResultTree ||
		cp.Consent.Policy != expected.Policy ||
		cp.Consent.Target != expected.Target || cp.Consent.Digest != expected.Digest ||
		(e.ConsentDigest != "" && e.ConsentDigest != expected.Digest) {
		return errors.New("publication consent is stale or does not match the immutable candidate and target")
	}
	return nil
}

// ValidateVerifiedCheckpoint exposes the publisher's immutable evidence gate
// to read-only review surfaces without granting them publication authority.
func ValidateVerifiedCheckpoint(run store.Run, e Evidence) error {
	if run.Mode != "github" || run.State != store.AwaitingConsent && run.State != store.Paused && run.State != store.Publishing {
		return errors.New("run is not a reviewable GitHub publication candidate")
	}
	return verifyCheckpoint(run, e)
}

func completedPR(run store.Run, e Evidence) (PullRequest, error) {
	var cp struct {
		TaskID      string `json:"task_id"`
		Publication struct {
			RunID            string      `json:"run_id"`
			TaskID           string      `json:"task_id"`
			ResultSHA        string      `json:"result_sha"`
			ResultTreeDigest string      `json:"result_tree_digest"`
			PR               PullRequest `json:"pull_request"`
		} `json:"publication"`
	}
	if json.Unmarshal(run.Checkpoint, &cp) != nil ||
		cp.TaskID != e.TaskID || cp.Publication.RunID != e.RunID ||
		cp.Publication.TaskID != e.TaskID ||
		cp.Publication.ResultSHA != e.ResultSHA || cp.Publication.ResultTreeDigest != e.ResultTreeDigest {
		return PullRequest{}, errors.New("completed publication does not match requested run, task, and immutable result")
	}
	if err := checkPR(cp.Publication.PR, e); err != nil {
		return PullRequest{}, err
	}
	return cp.Publication.PR, nil
}

func validate(e Evidence) error {
	if !runPattern.MatchString(e.RunID) || !taskPattern.MatchString(e.TaskID) ||
		!leasePattern.MatchString(e.LeaseID) || e.Generation == 0 || e.ActorID < 1 || e.ActorLogin == "" ||
		!shaPattern.MatchString(e.BaseSHA) || !shaPattern.MatchString(e.ResultSHA) ||
		!digest.MatchString(e.PolicyDigest) || !digest.MatchString(e.ResultTreeDigest) ||
		e.BaseRef == "" || !repoPattern.MatchString(e.Repository) || !repoPattern.MatchString(e.Fork) || e.Workspace == "" ||
		!strings.EqualFold(strings.TrimPrefix(strings.SplitN(e.TaskID, "#", 2)[0], "github:"), e.Repository) {
		return errors.New("publication identity is incomplete or invalid")
	}
	if e.Target != "" && e.Target != "fork" && e.Target != "owner" {
		return errors.New("publication target mode is invalid")
	}
	if e.Recovery != nil && (e.Recovery.ResultCommit != e.ResultSHA ||
		e.Recovery.ResultTreeDigest != e.ResultTreeDigest ||
		!snapshotHash.MatchString(e.Recovery.TaskFingerprint)) {
		return errors.New("recovered publication evidence does not match its immutable candidate binding")
	}
	if e.BranchPrefix != "" && !validBranchPrefix(e.BranchPrefix) {
		return errors.New("publication branch prefix is invalid")
	}
	if len(e.Title) > 1024 || len(e.Scope) > 1<<16 || len(e.Summary) > 1<<16 ||
		len(e.Checks) == 0 || len(e.Checks) > 100 || len(e.Limitations) > 50 {
		return errors.New("publication description or evidence exceeds supported bounds")
	}
	for _, text := range append([]string{e.Title, e.Scope, e.Summary}, e.Limitations...) {
		if len(text) > 1<<16 || strings.Contains(text, "<!-- altruforge-run:") ||
			strings.Contains(text, "<!-- altruforge-task:") {
			return errors.New("publication text is oversized or contains reserved identity markers")
		}
	}
	for _, check := range e.Checks {
		if check.ID == "" || len(check.ID) > 256 {
			return errors.New("publication check identity is invalid")
		}
	}
	repositoryParts, forkParts := strings.Split(e.Repository, "/"), strings.Split(e.Fork, "/")
	if repositoryParts[0] == "." || repositoryParts[0] == ".." || repositoryParts[1] == "." || repositoryParts[1] == ".." ||
		forkParts[0] == "." || forkParts[0] == ".." || forkParts[1] == "." || forkParts[1] == ".." ||
		(e.Target != "owner" && !strings.EqualFold(forkParts[0], e.ActorLogin)) {
		return errors.New("publication fork is not owned by the active contributor")
	}
	if e.Target == "owner" && (!strings.EqualFold(strings.SplitN(e.Repository, "/", 2)[0], e.ActorLogin) ||
		!strings.EqualFold(e.Fork, e.Repository)) {
		return errors.New("owner publication actor does not own the configured repository")
	}
	if e.Target == "owner" && (e.TargetOwnerID < 1 || e.TargetOwnerID != e.ActorID) {
		return errors.New("owner publication numeric identity does not match the authorized actor")
	}
	return nil
}

func verifyCheckpoint(run store.Run, e Evidence) error {
	var cp struct {
		TaskID    string `json:"task_id"`
		Selection struct {
			Lease json.RawMessage `json:"lease"`
		} `json:"selection"`
		Base         string `json:"base"`
		Policy       string `json:"policy"`
		Verification struct {
			Passed bool `json:"passed"`
			Data   struct {
				Passed              bool    `json:"passed"`
				BaseSHA             string  `json:"base_sha"`
				PolicySHA           string  `json:"policy_sha"`
				CandidateSHA        string  `json:"candidate_sha"`
				CandidateTreeDigest string  `json:"candidate_tree_digest"`
				Checks              []Check `json:"checks"`
				Review              struct {
					Blocked bool   `json:"blocked"`
					Summary string `json:"summary"`
				} `json:"review"`
			} `json:"data"`
		} `json:"verification_result"`
	}
	if json.Unmarshal(run.Checkpoint, &cp) != nil || cp.TaskID != e.TaskID ||
		cp.Base != e.BaseSHA || normalizePolicy(cp.Policy) != normalizePolicy(e.PolicyDigest) ||
		!cp.Verification.Passed || !cp.Verification.Data.Passed ||
		cp.Verification.Data.BaseSHA != e.BaseSHA || cp.Verification.Data.PolicySHA != e.PolicyDigest ||
		cp.Verification.Data.CandidateSHA != e.ResultSHA || cp.Verification.Data.CandidateTreeDigest != e.ResultTreeDigest ||
		cp.Verification.Data.Review.Blocked || strings.TrimSpace(cp.Verification.Data.Review.Summary) == "" {
		return errors.New("durable checkpoint does not contain matching immutable passing verification and review evidence")
	}
	var lease struct {
		LeaseID    string `json:"lease_id"`
		TaskID     string `json:"task_id"`
		RunID      string `json:"run_id"`
		Generation uint64 `json:"generation"`
		Holder     struct {
			GitHubUserID int64  `json:"github_user_id"`
			GitHubLogin  string `json:"github_login"`
		} `json:"holder"`
		BaseSHA      string `json:"base_sha"`
		BaseRef      string `json:"base_ref"`
		PolicyDigest string `json:"policy_digest"`
		Recovery     *struct {
			PreviousLeaseID    string `json:"previous_lease_id"`
			PreviousGeneration uint64 `json:"previous_generation"`
			ResultCommit       string `json:"result_commit"`
			ResultTreeDigest   string `json:"result_tree_digest"`
			TaskFingerprint    string `json:"task_fingerprint"`
		} `json:"recovery"`
	}
	if json.Unmarshal(cp.Selection.Lease, &lease) != nil ||
		lease.LeaseID != e.LeaseID || lease.TaskID != e.TaskID || lease.RunID != e.RunID ||
		lease.Generation != e.Generation || lease.Holder.GitHubUserID != e.ActorID ||
		!strings.EqualFold(lease.Holder.GitHubLogin, e.ActorLogin) ||
		lease.BaseSHA != e.BaseSHA || lease.BaseRef != e.BaseRef || lease.PolicyDigest != e.PolicyDigest {
		return errors.New("selected lease identity does not match publication request")
	}
	if lease.Recovery != nil && (lease.Recovery.PreviousLeaseID == "" ||
		lease.Recovery.PreviousGeneration+1 != lease.Generation ||
		lease.Recovery.ResultCommit != e.ResultSHA ||
		lease.Recovery.ResultTreeDigest != e.ResultTreeDigest ||
		!snapshotHash.MatchString(lease.Recovery.TaskFingerprint)) {
		return errors.New("recovered publication lease is not bound to this immutable candidate")
	}
	if len(cp.Verification.Data.Checks) == 0 {
		return errors.New("verified result has no check evidence")
	}
	for _, check := range cp.Verification.Data.Checks {
		if check.ID == "" || check.Required && (!check.Passed || check.ExitCode == nil || *check.ExitCode != 0 || check.TimedOut) {
			return fmt.Errorf("verification check %q failed or lacks evidence", check.ID)
		}
	}
	if e.Checks != nil {
		a, _ := json.Marshal(e.Checks)
		b, _ := json.Marshal(cp.Verification.Data.Checks)
		if string(a) != string(b) {
			return errors.New("supplied check evidence differs from durable verified evidence")
		}
	}
	return nil
}

func normalizePolicy(value string) string { return strings.TrimPrefix(value, "sha256:") }

func checkPR(pr PullRequest, e Evidence) error {
	if pr.Number < 1 || !pr.Draft || pr.HeadSHA != e.ResultSHA {
		return errors.New("reconciled PR is not a Draft for the immutable result commit")
	}
	u, err := url.Parse(pr.URL)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") ||
		u.Path != fmt.Sprintf("/%s/pull/%d", e.Repository, pr.Number) {
		return errors.New("reconciled PR URL does not identify the configured upstream repository")
	}
	return nil
}

const maxDescriptionRunes = 80000

type publicScope struct {
	TaskID          string   `json:"task_id"`
	IssueNumber     int      `json:"issue_number"`
	Criteria        []string `json:"acceptance_criteria"`
	CandidateSHA256 string   `json:"candidate_sha256"`
}

// RenderDescription builds the public PR description from pinned publication
// evidence. The complete Scope remains available in local checkpoints; only
// this bounded projection is sent to GitHub.
func RenderDescription(e Evidence) (string, error) {
	markers := "<!-- altruforge-run:" + e.RunID + " -->\n<!-- altruforge-task:" + e.TaskID + " -->"
	var selected publicScope
	if err := json.Unmarshal([]byte(e.Scope), &selected); err != nil {
		return "", errors.New("publication scope is not a valid selected issue snapshot")
	}
	parts := strings.SplitN(e.TaskID, "#", 2)
	if len(parts) != 2 || selected.TaskID != e.TaskID || selected.IssueNumber < 1 ||
		!snapshotHash.MatchString(selected.CandidateSHA256) || !strings.EqualFold(parts[1], fmt.Sprint(selected.IssueNumber)) {
		return "", errors.New("publication scope does not match the selected task identity")
	}
	issueURL := "https://github.com/" + strings.TrimPrefix(parts[0], "github:") + "/issues/" + fmt.Sprint(selected.IssueNumber)
	summary := safeText(e.Summary, 1000)
	if summary == "" {
		summary = "Implementation and required checks completed; independent review found no blocking issue."
	}
	var checks strings.Builder
	for _, c := range e.Checks {
		checkID, idErr := safeCheckID(c.ID)
		if idErr != nil {
			return "", idErr
		}
		exitCode := "unobserved"
		if c.ExitCode != nil {
			exitCode = fmt.Sprint(*c.ExitCode)
		}
		fmt.Fprintf(&checks, "- Check ID: %s; passed=%t, exit_code=%s, timed_out=%t (required=%t)\n", checkID, c.Passed, exitCode, c.TimedOut, c.Required)
	}
	if len(e.Checks) == 0 {
		return "", errors.New("Draft PR requires check evidence")
	}
	var limitations strings.Builder
	for _, limitation := range e.Limitations {
		fmt.Fprintf(&limitations, "- %s\n", safeText(limitation, 60))
	}
	if limitations.Len() == 0 {
		limitations.WriteString("- Upstream CI and human review have not yet been observed.\n")
	}
	criteria, omitted := renderCriteria(selected.Criteria, 5000)
	if len(selected.Criteria) == 0 {
		criteria += "- See the source issue for acceptance criteria.\n"
	}
	if omitted > 0 {
		criteria += fmt.Sprintf("\n_Omitted %d acceptance criteria to keep this description compact; see the [original issue](%s)._ \n", omitted, issueURL)
	}
	body := fmt.Sprintf(`%s

## Task
[%s](%s)

## Result
%s

## Scope
### Acceptance criteria
%s

Issue snapshot digest: `+"`sha256:%s`"+`

## Checks
%s
## Limitations
%s
## Provenance
- AI assistance: this change was prepared with AI assistance; no provider endorsement is implied.
- Base commit: %s
- Immutable result commit: %s
- Result tree digest: %s
- Policy digest: %s
- Run: %s
- This PR is a draft; auto-merge is not enabled.
`, markers, e.TaskID, issueURL, summary, criteria, selected.CandidateSHA256, checks.String(), limitations.String(), e.BaseSHA, e.ResultSHA, e.ResultTreeDigest, e.PolicyDigest, e.RunID)
	if utf8.RuneCountInString(body) > maxDescriptionRunes {
		return "", errors.New("publication description exceeds the supported bound")
	}
	return body, nil
}

func safeText(value string, limit int) string {
	var out strings.Builder
	count := 0
	for _, r := range strings.TrimSpace(value) {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			r = ' '
		}
		if r == '\n' {
			out.WriteString("\n> ")
		} else if r == '\t' {
			out.WriteByte(' ')
		} else {
			switch r {
			case '\\', '`', '*', '_', '[', ']', '(', ')', '#', '!', '|', '<', '>':
				out.WriteByte('\\')
			}
			out.WriteRune(r)
		}
		count++
		if count >= limit {
			out.WriteString("…")
			break
		}
	}
	return strings.TrimSpace(out.String())
}

func safeCheckID(value string) (string, error) {
	if value == "" || len(value) > 256 || !utf8.ValidString(value) {
		return "", errors.New("publication check identity is invalid")
	}
	var out strings.Builder
	for _, r := range value {
		if unicode.IsControl(r) {
			return "", errors.New("publication check identity contains a control character")
		}
		switch r {
		case '\\', '`', '*', '_', '[', ']', '(', ')', '#', '!', '|', '<', '>':
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String(), nil
}

func renderCriteria(criteria []string, budget int) (string, int) {
	var out strings.Builder
	omitted := 0
	used := 0
	for i, criterion := range criteria {
		text := safeText(criterion, 600)
		line := fmt.Sprintf("%d. %s\n", i+1, text)
		n := utf8.RuneCountInString(line)
		if used+n > budget {
			omitted = len(criteria) - i
			break
		}
		out.WriteString(line)
		used += n
	}
	return out.String(), omitted
}

func truncateRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) > limit {
		return string(runes[:limit]) + "…"
	}
	return value
}
