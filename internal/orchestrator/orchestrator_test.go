package orchestrator

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
)

type selectorFunc func(context.Context, SelectionRequest) (Selection, error)

func (f selectorFunc) Select(ctx context.Context, r SelectionRequest) (Selection, error) {
	return f(ctx, r)
}

type prepFunc func(context.Context, Selection, json.RawMessage, func(Prepared) error) (Prepared, error)

func (f prepFunc) Prepare(ctx context.Context, s Selection, c json.RawMessage, persist func(Prepared) error) (Prepared, error) {
	return f(ctx, s, c, persist)
}

type agentFunc func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error)

func (f agentFunc) Implement(ctx context.Context, id string, s Selection, p Prepared, d time.Duration) (AgentResult, error) {
	return f(ctx, id, s, p, d)
}

type verifyFunc func(context.Context, Prepared, time.Duration) (Verification, error)

func (f verifyFunc) Verify(ctx context.Context, p Prepared, d time.Duration) (Verification, error) {
	return f(ctx, p, d)
}

type resumeFunc func(context.Context, store.Run, Prepared) error

func (f resumeFunc) ValidateResume(ctx context.Context, r store.Run, p Prepared) error {
	return f(ctx, r, p)
}

type testQuotaError struct{}

func (testQuotaError) Error() string      { return "quota exceeded during task ranking" }
func (testQuotaError) IsQuotaError() bool { return true }

func newHarness(t *testing.T, id string) (*Orchestrator, *store.Store, Config) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	selection := Selection{TaskID: "github:org/repo#7", Title: "Fix issue", Lease: json.RawMessage(`{"generation":1}`), Scope: json.RawMessage(`{"criteria":["test"]}`)}
	selector := selectorFunc(func(ctx context.Context, _ SelectionRequest) (Selection, error) {
		_, err := db.Transition(ctx, id, store.Claiming, "selection-claim", "run.state_changed", json.RawMessage(`{"state":"claiming"}`))
		return selection, err
	})
	o := &Orchestrator{Journal: db, Selector: selector, Preparer: prepFunc(func(ctx context.Context, selection Selection, _ json.RawMessage, persist func(Prepared) error) (Prepared, error) {
		prepared := Prepared{Workspace: "/tmp/work", Base: "abc123", Policy: "sha256:policy", ExecutorID: "image@sha256:digest", Data: json.RawMessage(`{}`)}
		if err := persist(prepared); err != nil {
			return Prepared{}, err
		}
		return prepared, nil
	}), Agent: agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
		return AgentResult{ProviderID: "thread-1", Checkpoint: json.RawMessage(`{"turn":"t1"}`)}, nil
	}), Verifier: verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
		return Verification{Passed: true, Data: json.RawMessage(`{"checks":[]}`)}, nil
	})}
	return o, db, Config{RunID: id, ProjectTime: time.Minute, UserTime: 2 * time.Minute, ProjectTries: 1, UserTries: 2}
}

func TestStartCompletesBoundedFlowAndPersistsHandoffCheckpoint(t *testing.T) {
	ctx := context.Background()
	const id = "run_0123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	var progress []ProgressEvent
	cfg.Progress = func(event ProgressEvent) { progress = append(progress, event) }
	out, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if out.Run.State != store.Paused || out.Reason != "verification_complete_publication_pending" || out.Selection.TaskID != "github:org/repo#7" || !out.Verification.Passed {
		t.Fatalf("unexpected outcome: %+v", out)
	}
	if out.Run.RequestedLimit != time.Minute || out.Run.MaxAttempts != 1 || out.Run.Attempts != 1 {
		t.Fatalf("effective limits/attempt count wrong: %+v", out.Run)
	}
	wantStages := []string{
		"task.selection.started", "task.selection.selected", "workspace.prepared",
		"implementation.started", "verification.started", "verification.passed",
	}
	if len(progress) != len(wantStages) {
		t.Fatalf("progress events=%+v, want stages %v", progress, wantStages)
	}
	for i, stage := range wantStages {
		if progress[i].Stage != stage || progress[i].RunID != id {
			t.Fatalf("progress[%d]=%+v, want stage %q and run %s", i, progress[i], stage, id)
		}
	}
	if progress[1].TaskID != out.Selection.TaskID || progress[1].Title != out.Selection.Title {
		t.Fatalf("selected-task progress lacks task identity: %+v", progress[1])
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(out.Run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if len(checkpoint["selection"]) == 0 || len(checkpoint["agent_checkpoint"]) == 0 || len(checkpoint["executor_identity"]) == 0 {
		t.Fatalf("incomplete durable checkpoint: %s", out.Run.Checkpoint)
	}
	if len(checkpoint["verification_result"]) == 0 {
		t.Fatalf("verification result not persisted: %s", out.Run.Checkpoint)
	}
	events, err := db.Events(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	last := int64(0)
	for _, e := range events {
		if e.Sequence <= last {
			t.Fatalf("event order regressed: %+v", events)
		}
		last = e.Sequence
	}
	if _, err = o.Start(ctx, cfg); err == nil {
		t.Fatal("existing run resumed implicitly")
	}
}

func TestLocalRunQuotaPauseRestartAndCandidateReadyNeverClaimsOrPublishes(t *testing.T) {
	ctx := context.Background()
	const id = "run_1123456789abcdef0123456789abcdef"
	dbPath := filepath.Join(t.TempDir(), "local-recovery.sqlite")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.CreateLocalWithLimits(ctx, id, time.Minute, 2); err != nil {
		t.Fatal(err)
	}
	selection := Selection{TaskID: "local:AF-06", Title: "Fixture task", Lease: json.RawMessage(`{"local":true}`), Scope: json.RawMessage(`{"acceptance_criteria":["fixture"]}`)}
	o := &Orchestrator{
		Journal:  db,
		Selector: selectorFunc(func(context.Context, SelectionRequest) (Selection, error) { return selection, nil }),
		Preparer: prepFunc(func(_ context.Context, selected Selection, _ json.RawMessage, persist func(Prepared) error) (Prepared, error) {
			prepared := Prepared{Workspace: "/tmp/local-fixture", Base: strings.Repeat("a", 40), Policy: "sha256:" + strings.Repeat("b", 64), ExecutorID: "image@sha256:" + strings.Repeat("c", 64), Data: json.RawMessage(`{"local":true}`)}
			return prepared, persist(prepared)
		}),
		Agent: agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
			return AgentResult{}, testQuotaError{}
		}),
		Verifier: verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
			return Verification{Passed: true, Data: json.RawMessage(`{"candidate":"fixture"}`)}, nil
		}),
	}
	cfg := Config{RunID: id, ProjectTime: time.Minute, UserTime: time.Minute, ProjectTries: 2, UserTries: 2, Local: true}
	out, err := o.Start(ctx, cfg)
	if !errors.Is(err, testQuotaError{}) || out.Run.State != store.Paused || out.Run.Mode != "local" {
		t.Fatalf("quota outcome=%+v err=%v", out, err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	o.Journal = db
	o.Validator = resumeFunc(func(context.Context, store.Run, Prepared) error { return nil })
	o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
		return AgentResult{Checkpoint: json.RawMessage(`{"fixture":"resumed"}`)}, nil
	})
	cfg.Resume, cfg.CrashGap = true, time.Second
	out, err = o.Start(ctx, cfg)
	if err != nil || out.Run.State != store.Verifying || out.Reason != "local_candidate_verified" {
		t.Fatalf("recovered local candidate=%+v err=%v", out, err)
	}
	if out.Run.Attempts != 2 || out.Run.Mode != "local" {
		t.Fatalf("recovered local run lost durable attempt/mode: %+v", out.Run)
	}
	events, err := db.Events(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if strings.Contains(string(event.Data), `"state":"claiming"`) || strings.Contains(string(event.Data), `"state":"publishing"`) {
			t.Fatalf("local run performed a claim/publication transition: %+v", event)
		}
	}
}

func TestLocalRunExpiryFailsClosedOnResume(t *testing.T) {
	ctx := context.Background()
	const id = "run_2123456789abcdef0123456789abcdef"
	db, err := store.Open(filepath.Join(t.TempDir(), "local-expiry.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.CreateLocalWithLimits(ctx, id, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Transition(ctx, id, store.Paused, "fixture-pause", "run.state_changed", json.RawMessage(`{"reason":"fixture"}`)); err != nil {
		t.Fatal(err)
	}
	if err = db.RecordElapsed(ctx, id, time.Minute); err != nil {
		t.Fatal(err)
	}
	o := &Orchestrator{
		Journal: db,
		Selector: selectorFunc(func(context.Context, SelectionRequest) (Selection, error) {
			t.Fatal("expired local run selected work")
			return Selection{}, nil
		}),
		Preparer: prepFunc(func(context.Context, Selection, json.RawMessage, func(Prepared) error) (Prepared, error) {
			t.Fatal("expired local run prepared a workspace")
			return Prepared{}, nil
		}),
		Agent: agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
			t.Fatal("expired local run invoked the agent")
			return AgentResult{}, nil
		}),
		Verifier: verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
			t.Fatal("expired local run invoked verification")
			return Verification{}, nil
		}),
	}
	out, err := o.Start(ctx, Config{
		RunID: id, ProjectTime: time.Minute, UserTime: time.Minute,
		ProjectTries: 1, UserTries: 1, Resume: true, Local: true, CrashGap: time.Second,
	})
	if err == nil || out.Run.State != store.Failed || out.Reason != "time_budget_exhausted" {
		t.Fatalf("expired local run outcome=%+v err=%v", out, err)
	}
}

func TestLocalRunStopPersistsCancellationWithoutVerification(t *testing.T) {
	const id = "run_3123456789abcdef0123456789abcdef"
	ctx, cancel := context.WithCancel(context.Background())
	db, err := store.Open(filepath.Join(t.TempDir(), "local-stop.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	o := &Orchestrator{
		Journal: db,
		Selector: selectorFunc(func(context.Context, SelectionRequest) (Selection, error) {
			return Selection{TaskID: "local:stop", Title: "Stop fixture", Lease: json.RawMessage(`{"local":true}`), Scope: json.RawMessage(`{"fixture":true}`)}, nil
		}),
		Preparer: prepFunc(func(_ context.Context, _ Selection, _ json.RawMessage, persist func(Prepared) error) (Prepared, error) {
			prepared := Prepared{Workspace: "/tmp/local-stop", Base: strings.Repeat("a", 40), Policy: "sha256:" + strings.Repeat("b", 64), ExecutorID: "image@sha256:" + strings.Repeat("c", 64), Data: json.RawMessage(`{}`)}
			return prepared, persist(prepared)
		}),
		Agent: agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
			cancel()
			return AgentResult{}, context.Canceled
		}),
		Verifier: verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
			t.Fatal("stopped local run invoked verification")
			return Verification{}, nil
		}),
	}
	out, err := o.Start(ctx, Config{RunID: id, ProjectTime: time.Minute, UserTime: time.Minute, ProjectTries: 1, UserTries: 1, Local: true})
	if !errors.Is(err, context.Canceled) || out.Run.State != store.Cancelled || out.Run.Mode != "local" {
		t.Fatalf("stop outcome=%+v err=%v", out, err)
	}
}

func TestPassingLocalReviewStopsAtPublicationHandoff(t *testing.T) {
	ctx := context.Background()
	const id = "run_3123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	var stages []string
	o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
		stages = append(stages, "implementation")
		return AgentResult{ProviderID: "thread-1", Checkpoint: json.RawMessage(`{"turn":"t1"}`)}, nil
	})
	o.Verifier = verifyFunc(func(ctx context.Context, _ Prepared, _ time.Duration) (Verification, error) {
		stages = append(stages, "local_checks_and_independent_review")
		run, err := db.Get(ctx, id)
		if err != nil {
			return Verification{}, err
		}
		if run.State != store.Verifying {
			t.Fatalf("local review ran in %s, want verifying", run.State)
		}
		return Verification{Passed: true, Data: json.RawMessage(`{"checks":[{"id":"fixture-check","passed":true}],"review":{"blocked":false,"summary":"Local candidate accepted; publication requirements remain pending."}}`)}, nil
	})

	out, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := len(stages), 2; got != want || stages[0] != "implementation" || stages[1] != "local_checks_and_independent_review" {
		t.Fatalf("stage order = %v, want implementation then local review", stages)
	}
	if out.Run.State != store.Paused || out.Reason != "verification_complete_publication_pending" ||
		!out.Verification.Passed || !strings.Contains(string(out.Verification.Data), "publication requirements remain pending") {
		t.Fatalf("local review incorrectly claimed publication or skipped handoff: %+v", out)
	}
}

func TestAgentCheckpointMergePreservesIncrementalCodexThread(t *testing.T) {
	ctx := context.Background()
	const id = "run_1123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	o.Agent = agentFunc(func(ctx context.Context, runID string, _ Selection, _ Prepared, _ time.Duration) (AgentResult, error) {
		run, err := db.Get(ctx, runID)
		if err != nil {
			return AgentResult{}, err
		}
		var checkpoint map[string]json.RawMessage
		if err = json.Unmarshal(run.Checkpoint, &checkpoint); err != nil {
			return AgentResult{}, err
		}
		checkpoint["codex_thread_id"] = json.RawMessage(`"thr_implementation_1"`)
		encoded, err := json.Marshal(checkpoint)
		if err != nil {
			return AgentResult{}, err
		}
		if err = db.SaveCheckpoint(ctx, runID, encoded, "codex-thread-checkpoint"); err != nil {
			return AgentResult{}, err
		}
		return AgentResult{ProviderID: "thr_implementation_1", Checkpoint: json.RawMessage(`{"turn":"finished"}`)}, nil
	})
	out, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(out.Run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if string(checkpoint["codex_thread_id"]) != `"thr_implementation_1"` {
		t.Fatalf("incremental Codex thread reference was overwritten: %s", out.Run.Checkpoint)
	}
}

func TestVerifiedPublicationResumeDoesNotConsumeAnotherImplementationAttempt(t *testing.T) {
	ctx := context.Background()
	const id = "run_2123456789abcdef0123456789abcdef"
	o, _, cfg := newHarness(t, id)
	initial, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Run.Attempts != 1 || initial.Run.State != store.Paused {
		t.Fatalf("unexpected initial handoff checkpoint: %+v", initial.Run)
	}
	implementations := 0
	o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
		implementations++
		return AgentResult{}, errors.New("publication retry must not re-run the agent")
	})
	o.Validator = resumeFunc(func(context.Context, store.Run, Prepared) error { return nil })
	cfg.Resume = true
	cfg.CrashGap = time.Second
	resumed, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if implementations != 0 || resumed.Run.State != store.Paused || resumed.Run.Attempts != 1 ||
		!resumed.Verification.Passed || resumed.Prepared.Workspace != initial.Prepared.Workspace {
		t.Fatalf("verified resume re-ran implementation or lost handoff data: implementations=%d outcome=%+v", implementations, resumed)
	}
}

func TestNoWorkIsDurablyTerminal(t *testing.T) {
	ctx := context.Background()
	const id = "run_0123456789abcdef0123456789abcdee"
	o, _, cfg := newHarness(t, id)
	o.Selector = selectorFunc(func(context.Context, SelectionRequest) (Selection, error) { return Selection{NoWork: true}, nil })
	var progress []ProgressEvent
	cfg.Progress = func(event ProgressEvent) { progress = append(progress, event) }
	out, e := o.Start(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if out.Run.State != store.NoWork || out.Reason != "no_work" || out.Run.Attempts != 0 {
		t.Fatalf("invalid no-work outcome: %+v", out)
	}
	if len(progress) != 2 || progress[0].Stage != "task.selection.started" || progress[1].Stage != "task.selection.no_work" {
		t.Fatalf("no-work progress did not expose selection and final result: %+v", progress)
	}
}

func TestQuotaDuringSelectionPausesInsteadOfFailingRun(t *testing.T) {
	ctx := context.Background()
	const id = "run_4123456789abcdef0123456789abcdef"
	o, _, cfg := newHarness(t, id)
	o.Selector = selectorFunc(func(context.Context, SelectionRequest) (Selection, error) {
		return Selection{}, testQuotaError{}
	})
	out, err := o.Start(ctx, cfg)
	if err == nil || out.Run.State != store.Paused {
		t.Fatalf("ranking quota should produce paused run: outcome=%+v err=%v", out, err)
	}
}

func TestAuthenticationAndCapabilityMarkersBlockRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"authentication", testAuthenticationError{}},
		{"capability", testCapabilityError{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const id = "run_7123456789abcdef0123456789abcdef"
			o, _, cfg := newHarness(t, id)
			o.Selector = selectorFunc(func(context.Context, SelectionRequest) (Selection, error) {
				return Selection{}, tc.err
			})
			out, err := o.Start(context.Background(), cfg)
			if err == nil || out.Run.State != store.Blocked {
				t.Fatalf("provider %s failure should block the run: outcome=%+v err=%v", tc.name, out, err)
			}
		})
	}
}

type testAuthenticationError struct{}

func (testAuthenticationError) Error() string               { return "authentication required" }
func (testAuthenticationError) IsAuthenticationError() bool { return true }

type testCapabilityError struct{}

func (testCapabilityError) Error() string           { return "capability unavailable" }
func (testCapabilityError) IsCapabilityError() bool { return true }

func TestSelectionQuotaPauseResumesFromTrustedPreselectionCheckpoint(t *testing.T) {
	ctx := context.Background()
	const id = "run_5123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	cfg.SelectionInput = json.RawMessage(`{"repository":"org/repo"}`)
	o.Selector = selectorFunc(func(context.Context, SelectionRequest) (Selection, error) {
		return Selection{}, testQuotaError{}
	})
	first, err := o.Start(ctx, cfg)
	if err == nil || first.Run.State != store.Paused || first.Run.Attempts != 0 {
		t.Fatalf("selection quota was not paused before implementation: outcome=%+v err=%v", first, err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(first.Run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if string(checkpoint["selection_input"]) != string(cfg.SelectionInput) ||
		checkpointPhase(first.Run.Checkpoint) != "selection" {
		t.Fatalf("trusted selection resume data missing: %s", first.Run.Checkpoint)
	}
	o.Selector = selectorFunc(func(ctx context.Context, _ SelectionRequest) (Selection, error) {
		_, transitionErr := db.Transition(ctx, id, store.Claiming, "selection-resume-claim", "run.state_changed", json.RawMessage(`{"state":"claiming"}`))
		return Selection{TaskID: "github:org/repo#7", Lease: json.RawMessage(`{"generation":1}`), Scope: json.RawMessage(`{"criteria":["test"]}`)}, transitionErr
	})
	cfg.Resume, cfg.CrashGap = true, time.Second
	resumed, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Run.State != store.Paused || resumed.Run.Attempts != 1 || !resumed.Verification.Passed {
		t.Fatalf("selection-phase resume did not continue into a normal run: %+v", resumed)
	}
}

func TestReviewerQuotaResumeRetriesVerificationWithoutImplementation(t *testing.T) {
	ctx := context.Background()
	const id = "run_6123456789abcdef0123456789abcdef"
	o, _, cfg := newHarness(t, id)
	implementations, verifications := 0, 0
	o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
		implementations++
		return AgentResult{ProviderID: "thread-1"}, nil
	})
	o.Verifier = verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
		verifications++
		if verifications == 1 {
			return Verification{}, testQuotaError{}
		}
		return Verification{Passed: true, Data: json.RawMessage(`{"checks":[]}`)}, nil
	})
	first, err := o.Start(ctx, cfg)
	if err == nil || first.Run.State != store.Paused || checkpointPhase(first.Run.Checkpoint) != "verification" {
		t.Fatalf("review quota did not persist a verification resume phase: outcome=%+v err=%v", first, err)
	}
	o.Validator = resumeFunc(func(context.Context, store.Run, Prepared) error { return nil })
	cfg.Resume, cfg.CrashGap = true, time.Second
	resumed, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if implementations != 1 || verifications != 2 || resumed.Run.Attempts != 1 ||
		resumed.Run.State != store.Paused || !resumed.Verification.Passed {
		t.Fatalf("verification resume repeated implementation or failed: impl=%d verify=%d outcome=%+v",
			implementations, verifications, resumed)
	}
}

func TestResumeKeepsSameTaskAndRevalidatesBeforeImplementation(t *testing.T) {
	ctx := context.Background()
	const id = "run_1123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	cfg.ProjectTries = 2
	first, err := o.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(first.Run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	delete(checkpoint, "verification_result")
	incomplete, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.SaveCheckpoint(ctx, id, incomplete, "remove-verification-for-recovery-test"); err != nil {
		t.Fatal(err)
	}
	selectorCalls := 0
	o.Selector = selectorFunc(func(context.Context, SelectionRequest) (Selection, error) {
		selectorCalls++
		return Selection{}, errors.New("must not select a different task")
	})
	validated := false
	o.Validator = resumeFunc(func(_ context.Context, r store.Run, p Prepared) error {
		validated = true
		if r.State != store.Paused || p.Base != "abc123" || p.ExecutorID == "" {
			t.Fatalf("resume validation got run=%+v prepared=%+v", r, p)
		}
		return nil
	})
	if first.Run.Attempts != 1 {
		t.Fatalf("unexpected initial attempts: %d", first.Run.Attempts)
	}
	out, err := o.Start(ctx, Config{RunID: id, ProjectTime: time.Minute, UserTime: 2 * time.Minute, ProjectTries: 2, UserTries: 2, Resume: true, CrashGap: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if !validated || selectorCalls != 0 || out.Selection.TaskID != first.Selection.TaskID || out.Run.Attempts != 2 {
		t.Fatalf("resume failed revalidation/selected another task: validated=%v selection calls=%d outcome=%+v", validated, selectorCalls, out)
	}
}

func TestAuthFailureStopsAsBlocked(t *testing.T) {
	ctx := context.Background()
	const id = "run_2123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
		return AgentResult{}, ErrAuthentication
	})
	out, err := o.Start(ctx, cfg)
	if !errors.Is(err, ErrAuthentication) || out.Run.State != store.Blocked {
		t.Fatalf("auth failure not preserved as blocked: outcome=%+v err=%v", out, err)
	}
	if out.Run.Attempts != 1 {
		t.Fatalf("failed attempt not counted: %+v", out.Run)
	}
	if _, err = o.Start(ctx, cfg); err == nil {
		t.Fatal("blocked run must not be resumed implicitly")
	}
	if _, err = db.Get(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func TestResumeRejectsChangedExecutionIdentityBeforeAgent(t *testing.T) {
	ctx := context.Background()
	const id = "run_3123456789abcdef0123456789abcdef"
	o, _, cfg := newHarness(t, id)
	if _, err := o.Start(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	o.Validator = resumeFunc(func(context.Context, store.Run, Prepared) error { return ErrStaleResume })
	agentCalled := false
	o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
		agentCalled = true
		return AgentResult{}, nil
	})
	out, err := o.Start(ctx, Config{RunID: id, ProjectTime: time.Minute, UserTime: 2 * time.Minute, ProjectTries: 1, UserTries: 2, Resume: true, CrashGap: time.Second})
	if !errors.Is(err, ErrStaleResume) || out.Run.State != store.Blocked || agentCalled {
		t.Fatalf("stale identity was not blocked before work: %+v %v called=%v", out, err, agentCalled)
	}
}

func TestCrashRecoveryReopensSameTaskAndContinuesExplicitly(t *testing.T) {
	ctx := context.Background()
	const id = "run_5123456789abcdef0123456789abcdef"
	db, err := store.Open(filepath.Join(t.TempDir(), "recover.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.CreateWithLimits(ctx, id, time.Minute, 2); err != nil {
		t.Fatal(err)
	}
	for i, state := range []store.State{store.Preflighting, store.Selecting, store.Claiming, store.Preparing, store.Implementing} {
		data, _ := json.Marshal(map[string]string{"state": string(state)})
		if _, err = db.Transition(ctx, id, state, "crash-state-"+string(rune('a'+i)), "run.state_changed", data); err != nil {
			t.Fatal(err)
		}
	}
	selection := Selection{TaskID: "github:org/repo#7", Title: "Fix issue", Lease: json.RawMessage(`{"generation":4}`), Scope: json.RawMessage(`{"criteria":["test"]}`)}
	prepared := Prepared{Workspace: "/tmp/work", Base: "base-sha", Policy: "policy-digest", ExecutorID: "pinned-image", ProviderID: "thread-reference", Data: json.RawMessage(`{}`)}
	checkpoint, err := encodePrepared(selection, prepared)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.SaveCheckpoint(ctx, id, checkpoint, "crash-checkpoint"); err != nil {
		t.Fatal(err)
	}
	o := &Orchestrator{Journal: db}
	count, err := o.RecoverInterrupted(ctx, "startup-recovery-1")
	if err != nil || count != 1 {
		t.Fatalf("recovery count=%d err=%v", count, err)
	}
	selectorCalls, agentCalls := 0, 0
	o.Selector = selectorFunc(func(context.Context, SelectionRequest) (Selection, error) {
		selectorCalls++
		return Selection{}, errors.New("must retain original task")
	})
	o.Preparer = prepFunc(func(context.Context, Selection, json.RawMessage, func(Prepared) error) (Prepared, error) {
		return Prepared{}, errors.New("must restore saved preparation")
	})
	o.Validator = resumeFunc(func(_ context.Context, run store.Run, got Prepared) error {
		if run.State != store.Paused || got.ExecutorID != prepared.ExecutorID || got.ProviderID != prepared.ProviderID {
			t.Fatalf("recovered identities differ: %+v %+v", run, got)
		}
		return nil
	})
	o.Agent = agentFunc(func(_ context.Context, _ string, got Selection, _ Prepared, _ time.Duration) (AgentResult, error) {
		agentCalls++
		if got.TaskID != selection.TaskID || string(got.Lease) != string(selection.Lease) {
			t.Fatalf("resume changed selected task/lease: %+v", got)
		}
		return AgentResult{}, nil
	})
	o.Verifier = verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
		return Verification{Passed: true}, nil
	})
	out, err := o.Start(ctx, Config{RunID: id, ProjectTime: time.Minute, UserTime: time.Minute, ProjectTries: 2, UserTries: 2, Resume: true, CrashGap: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if out.Run.State != store.Paused || selectorCalls != 0 || agentCalls != 1 || out.Selection.TaskID != selection.TaskID {
		t.Fatalf("recovery did not resume pinned task: %+v selector=%d agent=%d", out, selectorCalls, agentCalls)
	}
}

func TestFailedVerificationNeverReportsSuccessfulHandoff(t *testing.T) {
	ctx := context.Background()
	const id = "run_4123456789abcdef0123456789abcdef"
	o, _, cfg := newHarness(t, id)
	o.Verifier = verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
		return Verification{Passed: false, Data: json.RawMessage(`{"diagnostic":"missing required test"}`)}, nil
	})
	out, err := o.Start(ctx, cfg)
	if err == nil || out.Run.State != store.Failed || out.Reason != "verification_failed" || string(out.Verification.Data) != `{"diagnostic":"missing required test"}` {
		t.Fatalf("failed verification outcome wrong: %+v %v", out, err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(out.Run.Checkpoint, &checkpoint); err != nil || len(checkpoint["verification_result"]) == 0 {
		t.Fatalf("failed verification result not durable: %s err=%v", out.Run.Checkpoint, err)
	}
}

func TestTimeBudgetExhaustionStopsBoundedAgent(t *testing.T) {
	ctx := context.Background()
	const id = "run_6123456789abcdef0123456789abcdef"
	o, _, cfg := newHarness(t, id)
	// SQLite admission and state transitions can exceed a one-second budget on
	// loaded Windows/macOS CI runners. Leave enough time to reach the agent
	// callback, which then must stop on the actual budget deadline.
	cfg.ProjectTime = 5 * time.Second
	cfg.UserTime = 5 * time.Second
	o.Agent = agentFunc(func(ctx context.Context, _ string, _ Selection, _ Prepared, _ time.Duration) (AgentResult, error) {
		<-ctx.Done()
		return AgentResult{}, ctx.Err()
	})
	out, err := o.Start(ctx, cfg)
	if !errors.Is(err, context.DeadlineExceeded) || out.Run.State != store.Failed || out.Reason != "time_budget_exhausted" {
		t.Fatalf("time budget was not enforced: outcome=%+v err=%v", out, err)
	}
}

func TestCancellationPersistsCancelledOutcome(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	const id = "run_7123456789abcdef0123456789abcdef"
	o, _, cfg := newHarness(t, id)
	o.Agent = agentFunc(func(ctx context.Context, _ string, _ Selection, _ Prepared, _ time.Duration) (AgentResult, error) {
		cancel()
		<-ctx.Done()
		return AgentResult{}, ctx.Err()
	})
	out, err := o.Start(parent, cfg)
	if !errors.Is(err, context.Canceled) || out.Run.State != store.Cancelled {
		t.Fatalf("cancellation was not persisted: outcome=%+v err=%v", out, err)
	}
}

func TestVerifierCancellationRacePersistsCancelledState(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	const id = "run_8123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	o.Verifier = verifyFunc(func(context.Context, Prepared, time.Duration) (Verification, error) {
		cancel()
		return Verification{Passed: true, Data: json.RawMessage(`{"diagnostic":"completed-at-cancel"}`)}, nil
	})
	out, err := o.Start(parent, cfg)
	if !errors.Is(err, context.Canceled) || out.Run.State != store.Cancelled || !out.Verification.Passed {
		t.Fatalf("verification cancellation race was misclassified: outcome=%+v err=%v", out, err)
	}
	stored, err := db.Get(context.Background(), id)
	if err != nil || stored.State != store.Cancelled {
		t.Fatalf("cancelled outcome was not durable: run=%+v err=%v", stored, err)
	}
}

func TestVerifierDeadlineRacePersistsFailedState(t *testing.T) {
	const id = "run_9123456789abcdef0123456789abcdef"
	o, db, cfg := newHarness(t, id)
	// Admission persists several SQLite transitions before verification. A
	// one-second budget can expire before this test reaches its intended race
	// on a loaded Windows race build. Still await the real deadline in Verify.
	cfg.ProjectTime, cfg.UserTime = 5*time.Second, 5*time.Second
	o.Verifier = verifyFunc(func(ctx context.Context, _ Prepared, _ time.Duration) (Verification, error) {
		<-ctx.Done()
		return Verification{Passed: true, Data: json.RawMessage(`{"diagnostic":"finished-after-deadline"}`)}, nil
	})
	out, err := o.Start(context.Background(), cfg)
	if !errors.Is(err, context.DeadlineExceeded) || out.Run.State != store.Failed || out.Reason != "time_budget_exhausted" || !out.Verification.Passed {
		t.Fatalf("verification deadline race was misclassified: outcome=%+v err=%v", out, err)
	}
	stored, err := db.Get(context.Background(), id)
	if err != nil || stored.State != store.Failed {
		t.Fatalf("deadline outcome was not durable: run=%+v err=%v", stored, err)
	}
}

func TestAgentRecoveryFieldsPersistWithoutCheckpointAndOnError(t *testing.T) {
	t.Run("provider reference only", func(t *testing.T) {
		const id = "run_a123456789abcdef0123456789abcdef"
		o, _, cfg := newHarness(t, id)
		o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
			return AgentResult{ProviderID: "provider-thread-only"}, nil
		})
		out, err := o.Start(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		var checkpoint map[string]json.RawMessage
		if err = json.Unmarshal(out.Run.Checkpoint, &checkpoint); err != nil {
			t.Fatal(err)
		}
		var provider string
		if err = json.Unmarshal(checkpoint["provider_ref"], &provider); err != nil || provider != "provider-thread-only" {
			t.Fatalf("provider reference lost: %q err=%v checkpoint=%s", provider, err, out.Run.Checkpoint)
		}
	})
	t.Run("partial recovery on adapter error", func(t *testing.T) {
		const id = "run_b123456789abcdef0123456789abcdef"
		o, _, cfg := newHarness(t, id)
		o.Agent = agentFunc(func(context.Context, string, Selection, Prepared, time.Duration) (AgentResult, error) {
			return AgentResult{ProviderID: "provider-after-timeout", Checkpoint: json.RawMessage(`{"turn":"recoverable"}`)}, context.DeadlineExceeded
		})
		out, err := o.Start(context.Background(), cfg)
		if !errors.Is(err, context.DeadlineExceeded) || out.Run.State != store.Paused {
			t.Fatalf("adapter timeout outcome=%+v err=%v", out, err)
		}
		var checkpoint map[string]json.RawMessage
		if err = json.Unmarshal(out.Run.Checkpoint, &checkpoint); err != nil {
			t.Fatal(err)
		}
		var provider string
		var agentCheckpoint map[string]string
		if json.Unmarshal(checkpoint["provider_ref"], &provider) != nil || provider != "provider-after-timeout" || json.Unmarshal(checkpoint["agent_checkpoint"], &agentCheckpoint) != nil || agentCheckpoint["turn"] != "recoverable" {
			t.Fatalf("partial recovery result lost: %s", out.Run.Checkpoint)
		}
	})
}

func TestAdapterReturnCancellationIsPersistedBeforeJournalRead(t *testing.T) {
	cases := []struct {
		name     string
		id       string
		phase    string
		deadline bool
	}{
		{name: "preparer caller cancellation", id: "run_c123456789abcdef0123456789abcdef", phase: "preparer"},
		{name: "preparer run deadline", id: "run_d123456789abcdef0123456789abcdef", phase: "preparer", deadline: true},
		{name: "agent caller cancellation", id: "run_e123456789abcdef0123456789abcdef", phase: "agent"},
		{name: "agent run deadline", id: "run_f123456789abcdef0123456789abcdef", phase: "agent", deadline: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			o, db, cfg := newHarness(t, tc.id)
			if tc.deadline {
				// Leave room for Windows CI's durable setup/selection work so the
				// deadline is observed by the adapter, not before it is invoked.
				// The adapter still blocks on ctx.Done, preserving the cancellation
				// and durable-outcome assertions below.
				cfg.ProjectTime, cfg.UserTime = 10*time.Second, 10*time.Second
			}
			waitForStop := func(ctx context.Context) {
				if tc.deadline {
					<-ctx.Done()
				} else {
					cancel()
				}
			}
			prepared := Prepared{Workspace: "/tmp/work", Base: "base", Policy: "policy", ExecutorID: "pinned", Data: json.RawMessage(`{}`)}
			if tc.phase == "preparer" {
				o.Preparer = prepFunc(func(ctx context.Context, _ Selection, _ json.RawMessage, persist func(Prepared) error) (Prepared, error) {
					if err := persist(prepared); err != nil {
						return Prepared{}, err
					}
					waitForStop(ctx)
					return prepared, nil
				})
			} else {
				o.Agent = agentFunc(func(ctx context.Context, _ string, _ Selection, _ Prepared, _ time.Duration) (AgentResult, error) {
					waitForStop(ctx)
					return AgentResult{ProviderID: "thread-after-stop", Checkpoint: json.RawMessage(`{"partial":true}`)}, nil
				})
			}
			out, err := o.Start(parent, cfg)
			expectedState, expectedErr := store.Cancelled, error(context.Canceled)
			if tc.deadline {
				expectedState, expectedErr = store.Failed, context.DeadlineExceeded
			}
			if !errors.Is(err, expectedErr) || out.Run.State != expectedState {
				t.Fatalf("adapter race left incorrect outcome: state=%s reason=%s err=%v", out.Run.State, out.Reason, err)
			}
			stored, getErr := db.Get(context.Background(), tc.id)
			if getErr != nil || stored.State != expectedState {
				t.Fatalf("adapter race left incorrect durable state: state=%s err=%v", stored.State, getErr)
			}
		})
	}
}
