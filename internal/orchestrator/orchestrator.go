// Package orchestrator connects durable run state to task selection, bounded
// implementation, verification, cancellation, and explicit recovery.
package orchestrator

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
)

var (
	ErrAuthentication = errors.New("authentication is unavailable")
	ErrQuota          = errors.New("provider quota is exhausted")
	ErrCapability     = errors.New("required capability is unavailable")
	ErrStaleResume    = errors.New("run identity changed since checkpoint")
)

type Journal interface {
	Get(context.Context, string) (store.Run, error)
	CreateWithLimits(context.Context, string, time.Duration, int) (store.Run, error)
	Transition(context.Context, string, store.State, string, string, json.RawMessage) (store.Run, error)
	SaveCheckpoint(context.Context, string, json.RawMessage, string) error
	StopActiveInterval(context.Context, string, time.Time) error
	RecoverInterrupted(context.Context, string) (int, error)
}

// RecoverInterrupted durably converts unfinished work into paused runs. Call
// it during startup recovery before explicitly resuming a recovered run.
func (o *Orchestrator) RecoverInterrupted(ctx context.Context, recoveryID string) (int, error) {
	if o == nil || o.Journal == nil {
		return 0, errors.New("run journal is required")
	}
	return o.Journal.RecoverInterrupted(ctx, recoveryID)
}

// Selector adapts the eligible-task selection boundary.
type Selector interface {
	Select(context.Context, SelectionRequest) (Selection, error)
}

type SelectionRequest struct {
	RunID string
	Input json.RawMessage
}
type Selection struct {
	NoWork bool
	TaskID string
	Title  string
	Lease  json.RawMessage
	Scope  json.RawMessage
}

type Preparer interface {
	// Prepare must invoke persist once the immutable execution identity is
	// resolved and committed, before it launches any project-controlled command.
	Prepare(context.Context, Selection, json.RawMessage, func(Prepared) error) (Prepared, error)
}
type Prepared struct {
	Workspace  string
	Base       string
	Policy     string
	ExecutorID string
	ProviderID string
	Data       json.RawMessage
}

type Agent interface {
	Implement(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error)
}
type AgentResult struct {
	ProviderID string
	Checkpoint json.RawMessage
}

type Verifier interface {
	Verify(context.Context, Prepared, time.Duration) (Verification, error)
}
type Verification struct {
	Passed bool
	Data   json.RawMessage
}

// ResumeValidator must compare the selected-task lease generation, pinned
// base and policy, provider session, and executor identity with authoritative
// current values before any resumed work starts.
type ResumeValidator interface {
	ValidateResume(context.Context, store.Run, Prepared) error
}

type Config struct {
	RunID        string
	ProjectTime  time.Duration
	UserTime     time.Duration
	ProjectTries int
	UserTries    int
	Progress     func(ProgressEvent)
	Resume       bool
	Local        bool
	// CrashGap is a conservative allowance for the interval lost on process
	// death. It is charged on explicit resume because monotonic time cannot be
	// reconstructed portably across processes.
	CrashGap time.Duration
	// SelectionInput carries trusted, read-only preflight data to the selector.
	// It is not authoritative checkpoint data; the selector must independently
	// validate the task, actor, policy, and immutable base it uses.
	SelectionInput json.RawMessage
}

// ProgressEvent reports a non-authoritative user-facing run milestone.
type ProgressEvent struct {
	Stage  string
	RunID  string
	TaskID string
	Title  string
}

func reportProgress(cfg Config, event ProgressEvent) {
	if cfg.Progress != nil {
		event.RunID = cfg.RunID
		cfg.Progress(event)
	}
}

type Outcome struct {
	Run          store.Run
	Selection    Selection
	Verification Verification
	Prepared     Prepared
	Reason       string
}

type Orchestrator struct {
	Journal   Journal
	Selector  Selector
	Preparer  Preparer
	Agent     Agent
	Verifier  Verifier
	Validator ResumeValidator
	Now       func() time.Time
}

func (o *Orchestrator) Start(ctx context.Context, cfg Config) (out Outcome, retErr error) {
	if o == nil || o.Journal == nil || o.Selector == nil || o.Preparer == nil || o.Agent == nil || o.Verifier == nil {
		return Outcome{}, errors.New("journal, selector, preparer, agent, and verifier are required")
	}
	if cfg.RunID == "" {
		return Outcome{}, errors.New("run ID is required")
	}
	if cfg.ProjectTime <= 0 || cfg.UserTime <= 0 || cfg.ProjectTries <= 0 || cfg.UserTries <= 0 {
		return Outcome{}, errors.New("positive project and contributor time/attempt limits are required")
	}
	if cfg.ProjectTime < time.Second || cfg.UserTime < time.Second || cfg.ProjectTime%time.Second != 0 || cfg.UserTime%time.Second != 0 {
		return Outcome{}, errors.New("time limits must be whole seconds and at least one second")
	}
	limit := minDuration(cfg.ProjectTime, cfg.UserTime)
	attempts := min(cfg.ProjectTries, cfg.UserTries)
	now := time.Now
	if o.Now != nil {
		now = o.Now
	}
	run, err := o.Journal.Get(ctx, cfg.RunID)
	if err != nil {
		if cfg.Resume {
			return Outcome{}, fmt.Errorf("load run for resume: %w", err)
		}
		if cfg.Local {
			localJournal, ok := o.Journal.(interface {
				CreateLocalWithLimits(context.Context, string, time.Duration, int) (store.Run, error)
			})
			if !ok {
				return Outcome{}, errors.New("journal does not support local runs")
			}
			run, err = localJournal.CreateLocalWithLimits(ctx, cfg.RunID, limit, attempts)
		} else {
			run, err = o.Journal.CreateWithLimits(ctx, cfg.RunID, limit, attempts)
		}
		if err != nil {
			return Outcome{}, fmt.Errorf("create bounded run: %w", err)
		}
	} else if !cfg.Resume && !(cfg.Local && run.Mode == "local" && run.State == store.Created) {
		return Outcome{}, errors.New("run already exists; resume must be explicit")
	}
	wantMode := "github"
	if cfg.Local {
		wantMode = "local"
	}
	if run.Mode != wantMode && !(run.Mode == "" && !cfg.Local) {
		return Outcome{}, fmt.Errorf("%w: run mode differs", ErrStaleResume)
	}
	if run.RequestedLimit != limit || run.MaxAttempts != attempts {
		return Outcome{}, fmt.Errorf("%w: effective limits differ", ErrStaleResume)
	}
	if run.State == store.Created && !cfg.Resume {
		announcement, _ := json.Marshal(struct {
			TimeLimitSeconds int64 `json:"time_limit_seconds"`
			MaxAttempts      int   `json:"max_attempts"`
		}{int64(limit / time.Second), attempts})
		if _, err = o.Journal.Transition(ctx, run.ID, store.Created, eventID("budget-announced"), "budget.notice", announcement); err != nil {
			return Outcome{}, fmt.Errorf("persist effective run limits before work: %w", err)
		}
	}
	if !cfg.Resume && len(cfg.SelectionInput) != 0 {
		if _, err = saveCheckpointPhase(ctx, o.Journal, run.ID, cfg.SelectionInput, "selection", "selection-input"); err != nil {
			return Outcome{}, fmt.Errorf("persist trusted selection input before task discovery: %w", err)
		}
		run, err = o.Journal.Get(ctx, run.ID)
		if err != nil {
			return Outcome{}, err
		}
	}
	var resumedSelection Selection
	var resumedPrepared Prepared
	var selected Selection
	var prepared Prepared
	var checkpoint json.RawMessage
	resumePhase := checkpointPhase(run.Checkpoint)
	resumeSelecting := cfg.Resume && resumePhase == "selection"
	if cfg.Resume && cfg.Local && resumePhase == "implementation" {
		var saved struct {
			PreparedData json.RawMessage `json:"prepared_data"`
		}
		if json.Unmarshal(run.Checkpoint, &saved) == nil && len(saved.PreparedData) == 0 {
			resumeSelecting = true
		}
	}
	resumeVerification := cfg.Resume && resumePhase == "verification"
	if cfg.Resume {
		reportProgress(cfg, ProgressEvent{Stage: "run.recovery.started"})
		if run.State != store.Paused {
			return Outcome{}, fmt.Errorf("resume requires paused run, got %s", run.State)
		}
		if cfg.CrashGap <= 0 {
			return Outcome{}, errors.New("resume requires a positive conservative crash-gap allowance")
		}
		if err := o.Journal.StopActiveInterval(ctx, run.ID, now().Add(-cfg.CrashGap)); err != nil {
			return Outcome{}, fmt.Errorf("charge conservative crash-gap allowance: %w", err)
		}
		run.Elapsed += cfg.CrashGap
	}
	if run.Elapsed >= run.RequestedLimit {
		return o.stop(ctx, run, store.Failed, "time_budget_exhausted", errors.New("run time budget exhausted"))
	}
	interval := store.StartActiveInterval()
	intervalStopped := false
	defer func() {
		if !intervalStopped {
			_ = o.Journal.StopActiveInterval(context.Background(), cfg.RunID, interval)
		}
		if out.Run.ID != "" {
			if latest, e := o.Journal.Get(context.Background(), cfg.RunID); e == nil {
				out.Run = latest
			}
		}
	}()
	stopInterval := func() error {
		if intervalStopped {
			return nil
		}
		intervalStopped = true
		return o.Journal.StopActiveInterval(context.Background(), cfg.RunID, interval)
	}
	ctx, cancel := context.WithTimeout(ctx, run.RequestedLimit-run.Elapsed)
	defer cancel()

	if cfg.Resume && !resumeSelecting {
		if o.Validator == nil {
			return Outcome{}, errors.New("resume validator is required")
		}
		resumedSelection, resumedPrepared, err = decodeResume(run.Checkpoint)
		if err != nil {
			return o.stop(ctx, run, store.Blocked, "resume_checkpoint_invalid", err)
		}
		if err = o.Validator.ValidateResume(ctx, run, resumedPrepared); err != nil {
			return o.stop(ctx, run, store.Blocked, "resume_identity_changed", fmt.Errorf("%w: %v", ErrStaleResume, err))
		}
		verification, verified, verifyErr := decodeVerifiedCheckpoint(run.Checkpoint)
		if verifyErr != nil {
			return o.stop(ctx, run, store.Blocked, "verification_checkpoint_invalid", verifyErr)
		}
		if verified {
			if err = stopInterval(); err != nil {
				return Outcome{}, fmt.Errorf("persist elapsed run time before publication retry: %w", err)
			}
			latest, getErr := o.Journal.Get(ctx, run.ID)
			if getErr != nil {
				return Outcome{}, getErr
			}
			return Outcome{
				Run: latest, Selection: resumedSelection, Prepared: resumedPrepared,
				Verification: verification, Reason: "verification_complete_publication_pending",
			}, nil
		}
	}
	if resumeSelecting {
		var savedInput json.RawMessage
		var saved struct {
			SelectionInput json.RawMessage `json:"selection_input"`
		}
		if err = json.Unmarshal(run.Checkpoint, &saved); err != nil || len(saved.SelectionInput) == 0 {
			return o.stop(ctx, run, store.Blocked, "selection_resume_checkpoint_invalid", errors.New("selection resume lacks trusted project input"))
		}
		savedInput = saved.SelectionInput
		if !sameJSON(savedInput, cfg.SelectionInput) {
			return o.stop(ctx, run, store.Blocked, "selection_resume_identity_changed", ErrStaleResume)
		}
	}

	if run.State == store.Created || run.State == store.Paused {
		run, err = o.move(ctx, run.ID, store.Preflighting, "run.preflight", "run.state_changed", `{"state":"preflighting"}`)
		if err != nil {
			return Outcome{}, err
		}
	}
	if cfg.Resume && !resumeSelecting {
		run, err = o.move(ctx, run.ID, store.Selecting, "run.select", "run.state_changed", `{"state":"selecting","resume":true}`)
		if err != nil {
			return Outcome{}, err
		}
		if !cfg.Local {
			run, err = o.move(ctx, run.ID, store.Claiming, "run.revalidate_lease", "run.state_changed", `{"state":"claiming","resume":true}`)
			if err != nil {
				return Outcome{}, err
			}
		}
		run, err = o.move(ctx, run.ID, store.Preparing, "run.restore_preparation", "run.state_changed", `{"state":"preparing","resume":true}`)
		if err != nil {
			return Outcome{}, err
		}
		selected = resumedSelection
		prepared = resumedPrepared
		checkpoint = append(json.RawMessage(nil), run.Checkpoint...)
	} else {
		reportProgress(cfg, ProgressEvent{Stage: "task.selection.started"})
		if run.State == store.Preflighting {
			run, err = o.move(ctx, run.ID, store.Selecting, "run.select", "run.state_changed", `{"state":"selecting"}`)
			if err != nil {
				return Outcome{}, err
			}
		}
		selected, err = o.Selector.Select(ctx, SelectionRequest{RunID: run.ID, Input: append(json.RawMessage(nil), cfg.SelectionInput...)})
		if err != nil {
			return o.classify(ctx, run, "selection_failed", err)
		}
		if selected.NoWork {
			reportProgress(cfg, ProgressEvent{Stage: "task.selection.no_work"})
			noWorkRun, getErr := o.Journal.Get(ctx, run.ID)
			if getErr != nil {
				return Outcome{}, getErr
			}
			if noWorkRun.State != store.NoWork {
				noWorkRun, err = o.move(ctx, run.ID, store.NoWork, "run.no_work", "run.state_changed", `{"state":"no_work"}`)
				if err != nil {
					return Outcome{}, err
				}
			}
			return Outcome{Run: noWorkRun, Reason: "no_work"}, nil
		}
		if selected.TaskID == "" || !json.Valid(selected.Lease) || !json.Valid(selected.Scope) {
			return o.stop(ctx, run, store.Blocked, "selection_invalid", errors.New("selector returned incomplete task, lease, or scope"))
		}
		reportProgress(cfg, ProgressEvent{Stage: "task.selection.selected", TaskID: selected.TaskID, Title: selected.Title})
		if err = ctx.Err(); err != nil {
			return o.cancel(ctx, run, err)
		}
		run, err = o.Journal.Get(ctx, run.ID)
		if err != nil {
			return Outcome{}, err
		}
		selectionCheckpoint, _ := json.Marshal(struct {
			TaskID    string    `json:"task_id"`
			Selection Selection `json:"selection"`
		}{selected.TaskID, selected})
		selectionCheckpoint, err = mergeCheckpointMetadata(ctx, o.Journal, run.ID, selectionCheckpoint, "implementation")
		if err != nil {
			return Outcome{}, fmt.Errorf("preserve trusted selection input: %w", err)
		}
		if err = o.Journal.SaveCheckpoint(ctx, run.ID, selectionCheckpoint, eventID("selection-checkpoint")); err != nil {
			return Outcome{}, fmt.Errorf("persist selected task before preparation: %w", err)
		}
		persistedIdentity := false
		persist := func(p Prepared) error {
			if p.Workspace == "" || p.Base == "" || p.Policy == "" || p.ExecutorID == "" {
				return errors.New("prepared workspace must pin base, policy, and executor identity")
			}
			data, encodeErr := encodePrepared(selected, p)
			if encodeErr != nil {
				return encodeErr
			}
			data, encodeErr = mergeCheckpointMetadata(ctx, o.Journal, run.ID, data, "implementation")
			if encodeErr != nil {
				return encodeErr
			}
			if saveErr := o.Journal.SaveCheckpoint(ctx, run.ID, data, eventID("execution-identity")); saveErr != nil {
				return fmt.Errorf("persist resolved execution identity before commands: %w", saveErr)
			}
			checkpoint, persistedIdentity = data, true
			return nil
		}
		prepared, err = o.Preparer.Prepare(ctx, selected, run.Checkpoint, persist)
		if err != nil {
			return o.classify(ctx, run, "preparation_failed", err)
		}
		if !persistedIdentity {
			return o.stop(ctx, run, store.Blocked, "preparation_checkpoint_missing", errors.New("preparer did not durably checkpoint executor identity before running commands"))
		}
		reportProgress(cfg, ProgressEvent{Stage: "workspace.prepared", TaskID: selected.TaskID, Title: selected.Title})
		if ctxErr := ctx.Err(); ctxErr != nil {
			return o.classify(ctx, run, "preparation_interrupted", ctxErr)
		}
		run, err = o.Journal.Get(ctx, run.ID)
		if err != nil {
			return Outcome{}, err
		}
		if run.State == store.Claiming || (cfg.Local && run.State == store.Selecting) {
			run, err = o.move(ctx, run.ID, store.Preparing, "run.preparing", "run.state_changed", `{"state":"preparing"}`)
			if err != nil {
				return Outcome{}, err
			}
		}
	}
	var remaining time.Duration
	if !resumeVerification {
		reportProgress(cfg, ProgressEvent{Stage: "implementation.started", TaskID: selected.TaskID, Title: selected.Title})
		run, err = o.move(ctx, run.ID, store.Implementing, "run.implementing", "run.state_changed", `{"state":"implementing"}`)
		if err != nil {
			return Outcome{}, err
		}
		remaining = run.RequestedLimit - run.Elapsed - time.Since(interval)
		result, agentErr := o.Agent.Implement(ctx, run.ID, selected, prepared, remaining)
		if result.ProviderID != "" {
			prepared.ProviderID = result.ProviderID
		}
		if len(result.Checkpoint) > 0 || result.ProviderID != "" {
			updatedCheckpoint, persistErr := persistAgentResult(ctx, o.Journal, run.ID, checkpoint, result)
			if persistErr != nil {
				outcome, stopErr := o.classify(ctx, run, "agent_checkpoint_failed", persistErr)
				outcome.Selection = selected
				return outcome, stopErr
			}
			checkpoint = updatedCheckpoint
		}
		if agentErr != nil {
			outcome, stopErr := o.classify(ctx, run, "implementation_failed", agentErr)
			outcome.Selection = selected
			return outcome, stopErr
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			outcome, stopErr := o.classify(ctx, run, "implementation_interrupted", ctxErr)
			outcome.Selection = selected
			return outcome, stopErr
		}
		run, err = o.Journal.Get(ctx, run.ID)
		if err != nil {
			return Outcome{}, err
		}
		if err = ctx.Err(); err != nil {
			return o.classify(ctx, run, "execution_interrupted", err)
		}
	}
	run, err = o.move(ctx, run.ID, store.Verifying, "run.verifying", "run.state_changed", `{"state":"verifying"}`)
	if err != nil {
		return Outcome{}, err
	}
	reportProgress(cfg, ProgressEvent{Stage: "verification.started", TaskID: selected.TaskID, Title: selected.Title})
	checkpoint, err = saveCheckpointPhase(ctx, o.Journal, run.ID, nil, "verification", "verification-phase")
	if err != nil {
		return Outcome{}, fmt.Errorf("persist verification recovery phase: %w", err)
	}
	remaining = run.RequestedLimit - run.Elapsed - time.Since(interval)
	if remaining <= 0 {
		return o.stop(ctx, run, store.Failed, "time_budget_exhausted", errors.New("run time budget exhausted"))
	}
	verification, err := o.Verifier.Verify(ctx, prepared, remaining)
	if saveErr := persistVerification(ctx, o.Journal, run.ID, checkpoint, verification); saveErr != nil {
		outcome, stopErr := o.classify(ctx, run, "verification_checkpoint_failed", saveErr)
		outcome.Selection, outcome.Verification = selected, verification
		return outcome, stopErr
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		outcome, stopErr := o.classify(ctx, run, "verification_interrupted", ctxErr)
		outcome.Selection, outcome.Verification = selected, verification
		return outcome, stopErr
	}
	if err != nil {
		outcome, stopErr := o.classify(ctx, run, "verification_failed", err)
		outcome.Selection, outcome.Verification = selected, verification
		return outcome, stopErr
	}
	if !verification.Passed {
		outcome, stopErr := o.stop(ctx, run, store.Failed, "verification_failed", errors.New("required verification did not pass"))
		outcome.Selection, outcome.Verification = selected, verification
		return outcome, stopErr
	}
	reportProgress(cfg, ProgressEvent{Stage: "verification.passed", TaskID: selected.TaskID, Title: selected.Title})
	if cfg.Local {
		if err = stopInterval(); err != nil {
			return Outcome{}, fmt.Errorf("persist elapsed local run time: %w", err)
		}
		run, err = o.Journal.Get(ctx, run.ID)
		if err != nil {
			return Outcome{}, err
		}
		return Outcome{
			Run: run, Selection: selected, Verification: verification, Prepared: prepared,
			Reason: "local_candidate_verified",
		}, nil
	}
	// MVP-12 owns publication. Keep the durable run resumable at this handoff
	// boundary rather than claiming a PR or leaving active work running.
	if err = stopInterval(); err != nil {
		return Outcome{}, fmt.Errorf("persist elapsed run time: %w", err)
	}
	run, err = o.Journal.Get(ctx, run.ID)
	if err != nil {
		return Outcome{}, err
	}
	out, err = o.stop(ctx, run, store.Paused, "verification_complete_publication_pending", nil)
	out.Selection, out.Verification, out.Prepared = selected, verification, prepared
	return out, err
}

func decodeVerifiedCheckpoint(raw json.RawMessage) (Verification, bool, error) {
	var checkpoint struct {
		Result *struct {
			Passed bool            `json:"passed"`
			Data   json.RawMessage `json:"data"`
		} `json:"verification_result"`
	}
	if err := json.Unmarshal(raw, &checkpoint); err != nil {
		return Verification{}, false, err
	}
	if checkpoint.Result == nil {
		return Verification{}, false, nil
	}
	if !json.Valid(checkpoint.Result.Data) {
		return Verification{}, false, errors.New("saved verification result data is invalid")
	}
	if !checkpoint.Result.Passed {
		return Verification{}, false, nil
	}
	return Verification{Passed: true, Data: checkpoint.Result.Data}, true, nil
}

func (o *Orchestrator) move(ctx context.Context, id string, state store.State, suffix, typ string, data string) (store.Run, error) {
	r, err := o.Journal.Transition(ctx, id, state, eventID(suffix), typ, json.RawMessage(data))
	if err != nil {
		return store.Run{}, fmt.Errorf("persist %s state: %w", state, err)
	}
	return r, nil
}
func (o *Orchestrator) stop(ctx context.Context, run store.Run, state store.State, reason string, cause error) (Outcome, error) {
	data, _ := json.Marshal(struct {
		State  store.State `json:"state"`
		Reason string      `json:"reason"`
	}{state, reason})
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	r, err := o.Journal.Transition(persistCtx, run.ID, state, eventID(reason), "run.state_changed", data)
	if err != nil {
		return Outcome{}, errors.Join(cause, fmt.Errorf("persist %s outcome: %w", state, err))
	}
	return Outcome{Run: r, Reason: reason}, cause
}
func (o *Orchestrator) cancel(ctx context.Context, run store.Run, cause error) (Outcome, error) {
	return o.stop(ctx, run, store.Cancelled, "cancelled", cause)
}
func (o *Orchestrator) classify(ctx context.Context, run store.Run, reason string, err error) (Outcome, error) {
	var state store.State = store.Failed
	if errors.Is(err, ErrQuota) || hasQuotaMarker(err) {
		state = store.Paused
	} else if errors.Is(err, ErrAuthentication) || hasProviderMarker(err, "authentication") ||
		errors.Is(err, ErrCapability) || hasProviderMarker(err, "capability") {
		state = store.Blocked
	}
	if errors.Is(err, context.Canceled) {
		state = store.Cancelled
	} else if errors.Is(err, context.DeadlineExceeded) {
		state = store.Paused
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			state = store.Failed
			reason = "time_budget_exhausted"
		}
	}
	return o.stop(ctx, run, state, reason, err)
}

type quotaMarker interface {
	IsQuotaError() bool
}

type authenticationMarker interface {
	IsAuthenticationError() bool
}

type capabilityMarker interface {
	IsCapabilityError() bool
}

func hasQuotaMarker(err error) bool {
	var marked quotaMarker
	return errors.As(err, &marked) && marked.IsQuotaError()
}

func hasProviderMarker(err error, kind string) bool {
	switch kind {
	case "authentication":
		var marked authenticationMarker
		return errors.As(err, &marked) && marked.IsAuthenticationError()
	case "capability":
		var marked capabilityMarker
		return errors.As(err, &marked) && marked.IsCapabilityError()
	default:
		return false
	}
}

func persistAgentResult(ctx context.Context, journal Journal, runID string, checkpoint json.RawMessage, result AgentResult) (json.RawMessage, error) {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &data); err != nil || data == nil {
		return nil, errors.New("prepared checkpoint is invalid")
	}
	// Provider adapters checkpoint progress incrementally. Merge the final
	// result into the latest durable value rather than replacing those fields
	// with the stale pre-agent checkpoint held by the orchestrator.
	latest, err := journal.Get(ctx, runID)
	if err != nil {
		return nil, fmt.Errorf("load latest agent checkpoint: %w", err)
	}
	var durable map[string]json.RawMessage
	if err = json.Unmarshal(latest.Checkpoint, &durable); err != nil || durable == nil {
		return nil, errors.New("latest durable agent checkpoint is invalid")
	}
	for key, value := range durable {
		data[key] = value
	}
	if result.ProviderID != "" {
		data["provider_ref"], _ = json.Marshal(result.ProviderID)
	}
	if len(result.Checkpoint) > 0 {
		var value map[string]json.RawMessage
		if !json.Valid(result.Checkpoint) || json.Unmarshal(result.Checkpoint, &value) != nil || value == nil {
			return nil, errors.New("agent recovery checkpoint must be a JSON object")
		}
		data["agent_checkpoint"] = result.Checkpoint
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("encode agent recovery checkpoint: %w", err)
	}
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err = journal.SaveCheckpoint(persistCtx, runID, encoded, eventID("agent-checkpoint")); err != nil {
		return nil, fmt.Errorf("persist agent recovery checkpoint: %w", err)
	}
	return encoded, nil
}

func persistVerification(ctx context.Context, journal Journal, runID string, checkpoint json.RawMessage, verification Verification) error {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &data); err != nil || data == nil {
		return errors.New("prepared checkpoint is invalid")
	}
	latest, err := journal.Get(ctx, runID)
	if err != nil {
		return fmt.Errorf("load latest verification checkpoint: %w", err)
	}
	var durable map[string]json.RawMessage
	if err = json.Unmarshal(latest.Checkpoint, &durable); err != nil || durable == nil {
		return errors.New("latest durable verification checkpoint is invalid")
	}
	for key, value := range durable {
		data[key] = value
	}
	if len(verification.Data) == 0 {
		verification.Data = json.RawMessage(`null`)
	} else if !json.Valid(verification.Data) {
		return errors.New("verification result data is not valid JSON")
	}
	value, err := json.Marshal(struct {
		Passed bool            `json:"passed"`
		Data   json.RawMessage `json:"data"`
	}{verification.Passed, verification.Data})
	if err != nil {
		return fmt.Errorf("encode verification result: %w", err)
	}
	data["verification_result"] = value
	phase := "verification"
	if verification.Passed {
		phase = "publication"
	}
	data["resume_phase"], _ = json.Marshal(phase)
	encoded, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("encode verified run checkpoint: %w", err)
	}
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err = journal.SaveCheckpoint(persistCtx, runID, encoded, eventID("verification-result")); err != nil {
		return fmt.Errorf("persist verification result: %w", err)
	}
	return nil
}

func checkpointPhase(raw json.RawMessage) string {
	var checkpoint struct {
		Phase string `json:"resume_phase"`
	}
	if json.Unmarshal(raw, &checkpoint) != nil {
		return ""
	}
	return checkpoint.Phase
}

func saveCheckpointPhase(ctx context.Context, journal Journal, runID string, selectionInput json.RawMessage, phase, eventPrefix string) (json.RawMessage, error) {
	run, err := journal.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	data := map[string]json.RawMessage{}
	if len(run.Checkpoint) != 0 {
		if err = json.Unmarshal(run.Checkpoint, &data); err != nil || data == nil {
			return nil, errors.New("run checkpoint is malformed")
		}
	}
	if len(selectionInput) != 0 {
		data["selection_input"] = append(json.RawMessage(nil), selectionInput...)
	}
	data["resume_phase"], _ = json.Marshal(phase)
	encoded, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	if err = journal.SaveCheckpoint(ctx, runID, encoded, eventID(eventPrefix)); err != nil {
		return nil, err
	}
	return encoded, nil
}

func mergeCheckpointMetadata(ctx context.Context, journal Journal, runID string, checkpoint json.RawMessage, phase string) (json.RawMessage, error) {
	var data map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint, &data); err != nil || data == nil {
		return nil, errors.New("checkpoint to merge is malformed")
	}
	run, err := journal.Get(ctx, runID)
	if err != nil {
		return nil, err
	}
	var durable map[string]json.RawMessage
	if len(run.Checkpoint) != 0 {
		if err = json.Unmarshal(run.Checkpoint, &durable); err != nil || durable == nil {
			return nil, errors.New("latest durable checkpoint is malformed")
		}
	}
	for _, key := range []string{"selection_input", "ranker_threads", "selected_candidate"} {
		if value, ok := durable[key]; ok {
			data[key] = value
		}
	}
	data["resume_phase"], _ = json.Marshal(phase)
	return json.Marshal(data)
}

func sameJSON(left, right json.RawMessage) bool {
	var a, b any
	if json.Unmarshal(left, &a) != nil || json.Unmarshal(right, &b) != nil {
		return false
	}
	encodedA, errA := json.Marshal(a)
	encodedB, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(encodedA, encodedB)
}

func eventID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b)
}
func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
func decodeResume(raw json.RawMessage) (Selection, Prepared, error) {
	var p struct {
		Selection Selection       `json:"selection"`
		Base      string          `json:"base"`
		Policy    string          `json:"policy"`
		Executor  string          `json:"executor_identity"`
		Provider  string          `json:"provider_ref"`
		Workspace string          `json:"workspace"`
		Data      json.RawMessage `json:"prepared_data"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return Selection{}, Prepared{}, err
	}
	if p.Selection.TaskID == "" || !json.Valid(p.Selection.Lease) || !json.Valid(p.Selection.Scope) {
		return Selection{}, Prepared{}, errors.New("checkpoint does not contain a valid selected task and lease")
	}
	return p.Selection, Prepared{Workspace: p.Workspace, Base: p.Base, Policy: p.Policy, ExecutorID: p.Executor, ProviderID: p.Provider, Data: p.Data}, nil
}

func encodePrepared(selection Selection, prepared Prepared) (json.RawMessage, error) {
	return json.Marshal(struct {
		TaskID    string          `json:"task_id"`
		Selection Selection       `json:"selection"`
		Lease     json.RawMessage `json:"lease"`
		Base      string          `json:"base"`
		Policy    string          `json:"policy"`
		Executor  string          `json:"executor_identity"`
		Provider  string          `json:"provider_ref,omitempty"`
		Workspace string          `json:"workspace"`
		Data      json.RawMessage `json:"prepared_data,omitempty"`
	}{selection.TaskID, selection, selection.Lease, prepared.Base, prepared.Policy, prepared.ExecutorID, prepared.ProviderID, prepared.Workspace, prepared.Data})
}
