package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/agent/codex"
	"github.com/Lephiziel/altruforge/internal/executor"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/task"
	"github.com/Lephiziel/altruforge/internal/workspace"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

var localRunIDPattern = regexp.MustCompile(`^run_[0-9a-f]{32}$`)

func newLocalRunCommand() *cobra.Command {
	var title, body string
	var duration time.Duration
	var attempts int
	var authorized, allowModel, invalidateExisting, jsonMode bool
	cmd := &cobra.Command{
		Use:   "run-local <repository-path> <task-id>",
		Short: "Run one explicitly authorized task locally and stop at a reviewable candidate",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runLocalCandidate(cmd, args[0], args[1], title, body, duration, attempts, authorized, allowModel, invalidateExisting, jsonMode)
		},
	}
	cmd.Flags().StringVar(&title, "title", "", "Task title (defaults to the task ID)")
	cmd.Flags().StringVar(&body, "task", "", "Task description treated as untrusted input")
	cmd.Flags().DurationVar(&duration, "max-duration", 30*time.Minute, "Maximum local run duration")
	cmd.Flags().IntVar(&attempts, "max-attempts", 1, "Maximum local implementation attempts")
	cmd.Flags().BoolVar(&authorized, "authorize-local", false, "Confirm authorization to run this task in the selected local repository")
	cmd.Flags().BoolVar(&allowModel, "allow-model-use", false, "Explicitly allow the configured Codex account to be used")
	cmd.Flags().BoolVar(&invalidateExisting, "invalidate-existing", false, "Explicitly invalidate the prior local candidate before starting a replacement")
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured candidate metadata")
	return cmd
}

type localRuntimeSelector struct {
	taskID, title, body, repository string
}

type localSelectionInput struct {
	Repository   string `json:"repository"`
	TaskID       string `json:"task_id"`
	Title        string `json:"title"`
	Body         string `json:"body"`
	BaseCommit   string `json:"base_commit"`
	PolicyDigest string `json:"policy_digest"`
}

func validLocalSelection(repository string, selection orchestrator.Selection) bool {
	var scope selectedScope
	if json.Unmarshal(selection.Scope, &scope) != nil || scope.TaskID == "" || scope.TaskID != selection.TaskID ||
		scope.Title == "" || len(scope.Criteria) == 0 {
		return false
	}
	candidate := task.Candidate{Title: scope.Title, Body: scope.Body}
	return scope.CandidateSHA256 == task.SnapshotCandidate(repository, candidate).CandidateSHA256
}

func (s localRuntimeSelector) Select(context.Context, orchestrator.SelectionRequest) (orchestrator.Selection, error) {
	candidate := task.Candidate{Title: s.title, Body: s.body}
	digest := task.SnapshotCandidate(s.repository, candidate).CandidateSHA256
	scope, err := json.Marshal(selectedScope{
		TaskID: s.taskID, Title: s.title, Body: s.body, Criteria: []string{s.title}, CandidateSHA256: digest,
	})
	if err != nil {
		return orchestrator.Selection{}, err
	}
	return orchestrator.Selection{TaskID: s.taskID, Title: s.title, Lease: json.RawMessage(`{"local":true}`), Scope: scope}, nil
}

type localRuntimePreparer struct {
	Executor   executor.Executor
	Request    workspace.LocalRequest
	RunID      string
	Policy     manifest.Effective
	Repository string
}

func (p localRuntimePreparer) Prepare(ctx context.Context, selected orchestrator.Selection, _ json.RawMessage, persist func(orchestrator.Prepared) error) (orchestrator.Prepared, error) {
	result := workspace.LocalResult{Path: p.Request.Destination, Repository: p.Repository, BaseCommit: p.Policy.BaseCommit}
	if !validLocalSelection(result.Repository, selected) {
		return orchestrator.Prepared{}, errors.New("selected local task identity is invalid")
	}
	var prepared orchestrator.Prepared
	_, err := p.Executor.Prepare(ctx, p.Policy.Manifest.Execution, func(_ context.Context, resolved executor.Identity) error {
		data, encodeErr := json.Marshal(preparedRuntimeData{
			RunID: p.RunID, Repository: result.Repository, Policy: p.Policy,
			Execution: toRuntimeExecutorIdentity(resolved), Scope: mustScope(selected.Scope),
		})
		if encodeErr != nil {
			return encodeErr
		}
		prepared = orchestrator.Prepared{
			Workspace: result.Path, Base: result.BaseCommit, Policy: "sha256:" + p.Policy.PolicyDigest,
			ExecutorID: resolved.ImageDigest, Data: data,
		}
		return persist(prepared)
	})
	if err != nil {
		return orchestrator.Prepared{}, err
	}
	return prepared, nil
}

func mustScope(raw json.RawMessage) selectedScope {
	var scope selectedScope
	_ = json.Unmarshal(raw, &scope)
	return scope
}

func mustRawJSON(value any) json.RawMessage {
	encoded, err := json.Marshal(value)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return encoded
}

type localRuntimeResumeValidator struct {
	Policy     manifest.Effective
	Repository string
	Executor   executor.Executor
}

func (v localRuntimeResumeValidator) ValidateResume(ctx context.Context, run store.Run, prepared orchestrator.Prepared) error {
	var data preparedRuntimeData
	if err := json.Unmarshal(prepared.Data, &data); err != nil {
		return errors.New("saved local run metadata is invalid")
	}
	if run.Mode != "local" || data.RunID != run.ID || data.Repository != v.Repository ||
		data.Policy.PolicyDigest != v.Policy.PolicyDigest || prepared.Base != v.Policy.BaseCommit ||
		prepared.Policy != "sha256:"+v.Policy.PolicyDigest {
		return orchestrator.ErrStaleResume
	}
	var selected struct {
		Selection orchestrator.Selection `json:"selection"`
	}
	if json.Unmarshal(run.Checkpoint, &selected) != nil || !validLocalSelection(v.Repository, selected.Selection) {
		return errors.New("saved local task identity is invalid")
	}
	identity, err := v.Executor.Resolve(ctx, data.Policy.Manifest.Execution)
	if err != nil {
		return fmt.Errorf("revalidate local executor: %w", err)
	}
	if data.executorIdentity() != identity || prepared.ExecutorID != identity.ImageDigest {
		return errors.New("saved local executor identity changed")
	}
	remotes, err := exec.CommandContext(ctx, "git", "-C", prepared.Workspace, "remote").Output()
	if err != nil || strings.TrimSpace(string(remotes)) != "" {
		return errors.New("local candidate workspace unexpectedly has a remote")
	}
	head, err := exec.CommandContext(ctx, "git", "-C", prepared.Workspace, "rev-parse", "HEAD").Output()
	if err != nil {
		return errors.New("local candidate workspace has no readable revision")
	}
	if _, err = exec.CommandContext(ctx, "git", "-C", prepared.Workspace, "merge-base", "--is-ancestor", prepared.Base, strings.TrimSpace(string(head))).Output(); err != nil {
		return errors.New("local candidate workspace no longer descends from its pinned base")
	}
	return nil
}

func resumeLocalCandidate(cmd *cobra.Command, runID, repoPath string, jsonMode bool) error {
	if !localRunIDPattern.MatchString(runID) {
		return exitError{code: 2, err: errors.New("invalid local run ID")}
	}
	release, _, err := acquireRuntimeLock(runID)
	if err != nil {
		return fmt.Errorf("acquire local runtime lock: %w", err)
	}
	if release == nil {
		return exitError{code: 4, err: errRuntimeAlreadyLocked}
	}
	defer release()
	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()
	if stopPath, pathErr := stopRequestPath(runID); pathErr == nil {
		_ = os.Remove(stopPath)
	}
	go watchStopRequest(ctx, runID, cancel)
	if err = checkSupportedCodex(ctx); err != nil {
		return exitError{code: 4, err: err}
	}
	login := exec.CommandContext(ctx, "codex", "login", "status")
	login.Stdout, login.Stderr = os.Stderr, os.Stderr
	if err = login.Run(); err != nil {
		return exitError{code: 4, err: errors.Join(orchestrator.ErrAuthentication, errors.New("Codex account is not authenticated"))}
	}
	db, err := openRunStore()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := db.Get(ctx, runID)
	if err != nil || run.Mode != "local" {
		return exitError{code: 2, err: errors.New("local run was not found")}
	}
	if _, err = db.RecoverInterrupted(ctx, "local-resume-"+uuid.NewString()); err != nil {
		return fmt.Errorf("recover interrupted runs: %w", err)
	}
	run, err = db.Get(ctx, runID)
	if err != nil {
		return err
	}
	var saved struct {
		Selection      orchestrator.Selection `json:"selection"`
		Base           string                 `json:"base"`
		Policy         string                 `json:"policy"`
		Executor       string                 `json:"executor_identity"`
		Workspace      string                 `json:"workspace"`
		Data           json.RawMessage        `json:"prepared_data"`
		SelectionInput json.RawMessage        `json:"selection_input"`
	}
	if err = json.Unmarshal(run.Checkpoint, &saved); err != nil {
		return exitError{code: 2, err: errors.New("local run checkpoint is incomplete")}
	}
	if run.State == store.CandidateReady {
		var checkpoint struct {
			Candidate struct {
				Invalidated bool `json:"invalidated"`
			} `json:"local_candidate"`
		}
		if json.Unmarshal(run.Checkpoint, &checkpoint) == nil && checkpoint.Candidate.Invalidated {
			return exitError{code: 2, err: errors.New("local candidate was explicitly invalidated and cannot be reused")}
		}
		if jsonMode {
			return output(cmd, true, map[string]any{"schema_version": "0.1", "run_id": runID, "state": run.State, "reused": true, "publication_authorized": false}, "")
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Local candidate %s already exists; reusing the persisted result.\n", runID)
		return err
	}
	if run.State != store.Paused {
		return exitError{code: 2, err: fmt.Errorf("local run %s is %s, not resumable", runID, run.State)}
	}
	var savedData preparedRuntimeData
	var selectionInput localSelectionInput
	if len(saved.Data) > 0 {
		if err = json.Unmarshal(saved.Data, &savedData); err != nil || saved.Selection.TaskID == "" || saved.Workspace == "" {
			return exitError{code: 2, err: errors.New("saved local policy or selected task is invalid")}
		}
		selectionInput = localSelectionInput{
			Repository: savedData.Repository, TaskID: saved.Selection.TaskID, Title: saved.Selection.Title,
			Body: savedData.Scope.Body, BaseCommit: saved.Base, PolicyDigest: savedData.Policy.PolicyDigest,
		}
	} else if len(saved.SelectionInput) > 0 {
		if err = json.Unmarshal(saved.SelectionInput, &selectionInput); err != nil ||
			selectionInput.Repository == "" || selectionInput.TaskID == "" || selectionInput.BaseCommit == "" || selectionInput.PolicyDigest == "" {
			return exitError{code: 2, err: errors.New("local selection recovery data is invalid")}
		}
	} else {
		_ = invalidateLocalRun(ctx, db, runID, "local_recovery_checkpoint_missing")
		return exitError{code: 2, err: errors.New("local run checkpoint has no recoverable task identity")}
	}
	current, err := workspace.InspectLocal(ctx, repoPath)
	if err != nil {
		_ = invalidateLocalRun(ctx, db, runID, "repository_identity_unavailable")
		return exitError{code: 4, err: err}
	}
	if !localRecoveryIdentityMatches(current, selectionInput.Repository, selectionInput.BaseCommit, selectionInput.PolicyDigest, selectionInput.PolicyDigest) {
		_ = invalidateLocalRun(ctx, db, runID, "repository_base_or_identity_changed")
		return exitError{code: 2, err: orchestrator.ErrStaleResume}
	}
	manifestBytes, err := exec.CommandContext(ctx, "git", "-C", repoPath, "show", current.BaseCommit+":.altruforge/project.yaml").Output()
	if err != nil {
		_ = invalidateLocalRun(ctx, db, runID, "reviewed_policy_unavailable")
		return exitError{code: 4, err: errors.New("pinned local project manifest is unavailable")}
	}
	policy, err := loadLocalPinnedPolicy(ctx, repoPath, current.BaseCommit, manifestBytes, manifest.ContributorLimits{
		MaxDurationSeconds: int(run.RequestedLimit / time.Second), MaxAttempts: run.MaxAttempts,
	})
	if err != nil {
		_ = invalidateLocalRun(ctx, db, runID, "reviewed_policy_invalid")
		return exitError{code: 4, err: err}
	}
	if !localRecoveryIdentityMatches(current, selectionInput.Repository, selectionInput.BaseCommit, policy.PolicyDigest, selectionInput.PolicyDigest) {
		_ = invalidateLocalRun(ctx, db, runID, "reviewed_policy_changed")
		return exitError{code: 2, err: orchestrator.ErrStaleResume}
	}
	dockerPath, err := exec.LookPath("docker")
	if err != nil {
		return exitError{code: 4, err: errors.New("Docker CLI is required")}
	}
	docker := executor.Executor{Docker: dockerPath, RunID: runID}
	if err = docker.CheckCapabilities(ctx); err != nil {
		return exitError{code: 4, err: fmt.Errorf("Docker executor preflight: %w", err)}
	}
	agent := &codex.Agent{Binary: "codex", Checkpoints: codex.StoreCheckpointWriter{Store: db}}
	configDir, err := userConfigDir()
	if err != nil {
		return err
	}
	workspacePath := localResumeWorkspacePath(saved.Workspace, configDir, runID)
	if err = validateLocalWorkspaceSnapshot(ctx, workspacePath, selectionInput.BaseCommit); err != nil {
		_ = invalidateLocalRun(ctx, db, runID, "local_workspace_snapshot_changed")
		return exitError{code: 2, err: err}
	}
	o := &orchestrator.Orchestrator{
		Journal: db,
		Selector: localRuntimeSelector{
			taskID: selectionInput.TaskID, title: selectionInput.Title, body: selectionInput.Body, repository: current.Repository,
		},
		Preparer:  localRuntimePreparer{RunID: runID, Request: workspace.LocalRequest{Destination: workspacePath}, Policy: *policy, Repository: current.Repository},
		Agent:     runtimeAgent{Store: db, Agent: agent},
		Verifier:  runtimeVerifier{Store: db, Executor: docker, Agent: agent},
		Validator: localRuntimeResumeValidator{Policy: *policy, Repository: current.Repository, Executor: docker},
	}
	outcome, runErr := o.Start(ctx, orchestrator.Config{
		RunID: runID, ProjectTime: run.RequestedLimit, UserTime: run.RequestedLimit,
		ProjectTries: run.MaxAttempts, UserTries: run.MaxAttempts, Resume: true, Local: true,
		CrashGap: 5 * time.Second, SelectionInput: mustRawJSON(selectionInput),
	})
	if runErr != nil || !outcome.Verification.Passed {
		if runErr == nil {
			runErr = fmt.Errorf("local resume ended in state %s", outcome.Run.State)
		}
		return exitError{code: runtimeExitCode(outcome.Run, runErr), err: runErr, details: map[string]any{"run_id": runID, "state": outcome.Run.State}}
	}
	return finishResumedLocalCandidate(cmd, db, outcome, workspacePath, current.Repository, selectionInput.TaskID, jsonMode)
}

func validateLocalWorkspaceSnapshot(ctx context.Context, path, base string) error {
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return errors.New("saved local workspace is unavailable")
	}
	remotes, err := exec.CommandContext(ctx, "git", "-C", path, "remote").Output()
	if err != nil || strings.TrimSpace(string(remotes)) != "" {
		return errors.New("saved local workspace has a remote")
	}
	if _, err = exec.CommandContext(ctx, "git", "-C", path, "merge-base", "--is-ancestor", base, "HEAD").Output(); err != nil {
		return errors.New("saved local workspace no longer descends from the pinned base")
	}
	return nil
}

func localResumeWorkspacePath(savedWorkspace, configDir, runID string) string {
	if savedWorkspace != "" {
		return savedWorkspace
	}
	return filepath.Join(configDir, "altruforge", "workspaces", runID)
}

func loadLocalPinnedPolicy(ctx context.Context, repoPath, base string, manifestBytes []byte, limits manifest.ContributorLimits) (*manifest.Effective, error) {
	var decoded manifest.Manifest
	if err := yaml.Unmarshal(manifestBytes, &decoded); err != nil {
		return nil, fmt.Errorf("decode pinned local project manifest: %w", err)
	}
	files := make(map[string]string, len(decoded.Instructions))
	for _, path := range decoded.Instructions {
		content, err := exec.CommandContext(ctx, "git", "-C", repoPath, "show", base+":"+path).Output()
		if err != nil {
			return nil, fmt.Errorf("read pinned instruction %q: %w", path, err)
		}
		files[path] = string(content)
	}
	return manifest.LoadFiles(strings.NewReader(string(manifestBytes)), base, limits, files)
}

func writeLocalCandidateDiff(ctx context.Context, workspacePath, base string, verification orchestrator.Verification) (string, error) {
	identity, err := decodeLocalVerification(verification)
	if err != nil {
		return "", err
	}
	head, err := exec.CommandContext(ctx, "git", "-C", workspacePath, "rev-parse", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(head)) != identity.CandidateSHA {
		return "", errors.New("workspace HEAD differs from the verified candidate identity")
	}
	diff, err := exec.CommandContext(ctx, "git", "-C", workspacePath, "diff", "--no-ext-diff", "--binary", base, identity.CandidateSHA).Output()
	if err != nil {
		return "", err
	}
	path := filepath.Join(workspacePath, ".altruforge-candidate.diff")
	if err = os.WriteFile(path, diff, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func finishResumedLocalCandidate(cmd *cobra.Command, db *store.Store, outcome orchestrator.Outcome, workspacePath, repository, taskID string, jsonMode bool) error {
	diffPath, err := writeLocalCandidateDiff(cmd.Context(), workspacePath, outcome.Prepared.Base, outcome.Verification)
	if err != nil {
		_ = invalidateLocalRun(cmd.Context(), db, outcome.Run.ID, "verified_candidate_identity_changed")
		return exitError{code: 5, err: fmt.Errorf("inspect resumed candidate diff: %w", err)}
	}
	return outputLocalCandidate(cmd, db, outcome, repository, taskID, diffPath, jsonMode)
}

func localRecoveryIdentityMatches(current workspace.LocalResult, savedRepository, savedBase, currentPolicy, savedPolicy string) bool {
	return current.Repository == savedRepository && current.BaseCommit == savedBase &&
		currentPolicy != "" && currentPolicy == savedPolicy
}

func invalidateLocalRun(ctx context.Context, db *store.Store, runID, reason string) error {
	data, _ := json.Marshal(map[string]string{"state": string(store.Blocked), "reason": reason})
	_, err := db.Transition(ctx, runID, store.Blocked, "local-identity-invalidated", "run.state_changed", data)
	return err
}

func invalidateExistingLocalRun(ctx context.Context, db *store.Store, run store.Run) error {
	var checkpoint map[string]json.RawMessage
	if json.Unmarshal(run.Checkpoint, &checkpoint) != nil || checkpoint == nil {
		checkpoint = map[string]json.RawMessage{}
	}
	var candidate map[string]any
	if raw := checkpoint["local_candidate"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &candidate); err != nil {
			return errors.New("existing local candidate metadata is invalid")
		}
	}
	if candidate == nil {
		candidate = map[string]any{}
	}
	candidate["invalidated"] = true
	candidate["invalidation_reason"] = "explicit_retry"
	encodedCandidate, _ := json.Marshal(candidate)
	checkpoint["local_candidate"] = encodedCandidate
	encoded, _ := json.Marshal(checkpoint)
	if err := db.SaveCheckpoint(ctx, run.ID, encoded, "local-candidate-invalidated"); err != nil {
		return err
	}
	if run.State != store.CandidateReady && run.State != store.Failed && run.State != store.Blocked &&
		run.State != store.Cancelled && run.State != store.NoWork {
		data, _ := json.Marshal(map[string]string{"state": string(store.Blocked), "reason": "local_candidate_invalidated"})
		if _, err := db.Transition(ctx, run.ID, store.Blocked, "local-run-invalidated", "run.state_changed", data); err != nil {
			return err
		}
	}
	return nil
}

func outputLocalCandidate(cmd *cobra.Command, db *store.Store, outcome orchestrator.Outcome, repository, taskID, diffPath string, jsonMode bool) error {
	verification, err := decodeLocalVerification(outcome.Verification)
	if err != nil {
		return exitError{code: 5, err: errors.New("verification omitted immutable candidate identity")}
	}
	var checkpoint map[string]json.RawMessage
	if err := json.Unmarshal(outcome.Run.Checkpoint, &checkpoint); err != nil || checkpoint == nil {
		checkpoint = map[string]json.RawMessage{}
	}
	candidate, _ := json.Marshal(map[string]any{
		"candidate_id":                 "git:" + verification.CandidateSHA,
		"tree_digest":                  verification.TreeDigest,
		"repository":                   repository,
		"task_id":                      taskID,
		"base_commit":                  outcome.Prepared.Base,
		"policy_digest":                outcome.Prepared.Policy,
		"effective_time_limit_seconds": int(outcome.Run.RequestedLimit / time.Second),
		"effective_max_attempts":       outcome.Run.MaxAttempts,
		"executor_image":               outcome.Prepared.ExecutorID,
		"check_evidence":               json.RawMessage(outcome.Verification.Data),
		"review_status":                "independent_review_passed",
		"diff_path":                    diffPath,
		"publication_authorized":       false,
	})
	checkpoint["local_candidate"] = candidate
	encoded, _ := json.Marshal(checkpoint)
	if err := db.SaveCheckpoint(cmd.Context(), outcome.Run.ID, encoded, "local-candidate-ready"); err != nil {
		return exitError{code: 5, err: fmt.Errorf("persist local candidate identity and evidence: %w", err)}
	}
	if outcome.Run.State != store.CandidateReady {
		data, _ := json.Marshal(map[string]string{"state": string(store.CandidateReady), "reason": "local_candidate_ready"})
		run, err := db.Transition(cmd.Context(), outcome.Run.ID, store.CandidateReady, "local-candidate-state", "run.state_changed", data)
		if err != nil {
			return exitError{code: 5, err: fmt.Errorf("persist candidate_ready state after candidate evidence: %w", err)}
		}
		outcome.Run = run
	}
	report := map[string]any{
		"schema_version": "0.1", "run_id": outcome.Run.ID, "mode": "local", "state": outcome.Run.State,
		"repository": repository, "task_id": taskID, "base_commit": outcome.Prepared.Base,
		"policy_digest": outcome.Prepared.Policy, "effective_time_limit_seconds": int(outcome.Run.RequestedLimit / time.Second),
		"effective_max_attempts": outcome.Run.MaxAttempts, "executor_image": outcome.Prepared.ExecutorID,
		"candidate_id": "git:" + verification.CandidateSHA, "review_status": "independent_review_passed",
		"verification": outcome.Verification.Data, "diff_path": diffPath, "publication_authorized": false,
	}
	if jsonMode {
		return output(cmd, true, report, "")
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Local candidate %s is ready for review.\nDiff: %s\nPublication authorized: no\n", outcome.Run.ID, diffPath)
	return err
}

type localVerificationIdentity struct {
	CandidateSHA string `json:"candidate_sha"`
	TreeDigest   string `json:"candidate_tree_digest"`
	Review       struct {
		Blocked bool `json:"blocked"`
	} `json:"review"`
}

func decodeLocalVerification(result orchestrator.Verification) (localVerificationIdentity, error) {
	var identity localVerificationIdentity
	if !result.Passed || json.Unmarshal(result.Data, &identity) != nil ||
		!regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`).MatchString(identity.CandidateSHA) ||
		!regexp.MustCompile(`^sha256:[0-9a-f]{64}$`).MatchString(identity.TreeDigest) || identity.Review.Blocked {
		return localVerificationIdentity{}, errors.New("local verification or independent review did not pass")
	}
	return identity, nil
}

func runLocalCandidate(cmd *cobra.Command, repoPath, taskID, title, body string, requested time.Duration, attempts int, authorized, allowModel, invalidateExisting, jsonMode bool) error {
	if !authorized {
		return exitError{code: 4, err: errors.New("pass --authorize-local to authorize the selected local run")}
	}
	if !allowModel {
		return exitError{code: 4, err: errors.New("pass --allow-model-use to explicitly authorize Codex usage")}
	}
	if strings.TrimSpace(taskID) == "" || len(taskID) > 2048 || strings.ContainsAny(taskID, "\x00\r\n") ||
		strings.TrimSpace(body) == "" ||
		requested < time.Second || requested%time.Second != 0 || attempts < 1 {
		return exitError{code: 2, err: errors.New("task ID, task description, and positive whole-second run limits are required")}
	}
	if title == "" {
		title = taskID
	}
	runID := newRunID()
	release, _, err := acquireRuntimeLock(runID)
	if err != nil {
		return fmt.Errorf("acquire local runtime lock: %w", err)
	}
	if release == nil {
		return exitError{code: 4, err: errRuntimeAlreadyLocked}
	}
	defer release()
	ctx, cancel := context.WithCancel(cmd.Context())
	defer cancel()
	if stopPath, pathErr := stopRequestPath(runID); pathErr == nil {
		_ = os.Remove(stopPath)
	}
	go watchStopRequest(ctx, runID, cancel)
	if err = checkSupportedCodex(ctx); err != nil {
		return exitError{code: 4, err: err}
	}
	login := exec.CommandContext(ctx, "codex", "login", "status")
	login.Stdout, login.Stderr = os.Stderr, os.Stderr
	if err = login.Run(); err != nil {
		return exitError{code: 4, err: errors.Join(orchestrator.ErrAuthentication, errors.New("Codex account is not authenticated"))}
	}
	db, err := openRunStore()
	if err != nil {
		return err
	}
	defer db.Close()
	existingRuns, err := db.List(ctx)
	if err != nil {
		return err
	}
	var priorLocalRuns []store.Run
	for _, existing := range existingRuns {
		if existing.Mode == "local" {
			if !invalidateExisting {
				return exitError{code: 2, err: fmt.Errorf("local run %s already exists in state %s; resume it or pass --invalidate-existing before replacement", existing.ID, existing.State)}
			}
			priorLocalRuns = append(priorLocalRuns, existing)
		}
	}
	dockerPath, err := exec.LookPath("docker")
	if err != nil {
		return exitError{code: 4, err: errors.New("Docker CLI is required")}
	}
	docker := executor.Executor{Docker: dockerPath, RunID: runID}
	if err = docker.CheckCapabilities(ctx); err != nil {
		return exitError{code: 4, err: fmt.Errorf("Docker executor preflight: %w", err)}
	}

	configDir, err := userConfigDir()
	if err != nil {
		return err
	}
	destination := filepath.Join(configDir, "altruforge", "workspaces", runID)
	localReq := workspace.LocalRequest{Repository: repoPath, TaskID: taskID, Destination: destination, Authorized: true}
	identity, err := workspace.InspectLocal(ctx, repoPath)
	if err != nil {
		return exitError{code: 4, err: err}
	}
	manifestBytes, err := exec.CommandContext(ctx, "git", "-C", repoPath, "show", identity.BaseCommit+":.altruforge/project.yaml").Output()
	if err != nil {
		return exitError{code: 4, err: errors.New("local pinned base has no project manifest")}
	}
	policy, err := loadLocalPinnedPolicy(ctx, repoPath, identity.BaseCommit, manifestBytes, manifest.ContributorLimits{
		MaxDurationSeconds: int(requested / time.Second), MaxAttempts: attempts,
	})
	if err != nil {
		return exitError{code: 4, err: fmt.Errorf("load reviewed local policy: %w", err)}
	}
	if !strings.EqualFold(policy.Manifest.Project.Repository, identity.Repository) {
		return exitError{code: 4, err: errors.New("manifest repository identity does not match the unambiguous local origin")}
	}
	if !policy.CanStartContribution() {
		return exitError{code: 4, err: errors.New("local project policy is not enabled")}
	}
	_, err = db.CreateLocalWithLimits(ctx, runID, time.Duration(policy.Manifest.Limits.MaxDurationSeconds)*time.Second, policy.Manifest.Limits.MaxAttempts)
	if err != nil {
		return err
	}
	for _, prior := range priorLocalRuns {
		if err = invalidateExistingLocalRun(ctx, db, prior); err != nil {
			_ = invalidateLocalRun(ctx, db, runID, "prior_candidate_invalidation_failed")
			return fmt.Errorf("invalidate prior local candidate: %w", err)
		}
	}
	localSnapshot, err := workspace.PrepareLocal(ctx, localReq)
	if err != nil {
		_ = invalidateLocalRun(ctx, db, runID, "local_workspace_preparation_failed")
		return exitError{code: 4, err: err, details: map[string]any{"run_id": runID, "state": store.Blocked}}
	}
	if localSnapshot.BaseCommit != identity.BaseCommit || localSnapshot.Repository != identity.Repository {
		_ = invalidateLocalRun(ctx, db, runID, "local_repository_changed_during_preparation")
		return exitError{code: 4, err: orchestrator.ErrStaleResume, details: map[string]any{"run_id": runID, "state": store.Blocked}}
	}
	localReq.Destination = localSnapshot.Path
	agent := &codex.Agent{Binary: "codex", Checkpoints: codex.StoreCheckpointWriter{Store: db}}
	selectionInput := mustRawJSON(localSelectionInput{
		Repository: localSnapshot.Repository, TaskID: taskID, Title: title, Body: body,
		BaseCommit: localSnapshot.BaseCommit, PolicyDigest: policy.PolicyDigest,
	})
	preparer := localRuntimePreparer{
		Executor: docker, Request: localReq, RunID: runID, Policy: *policy,
		Repository: localSnapshot.Repository,
	}
	selector := localRuntimeSelector{taskID: taskID, title: title, body: body, repository: localSnapshot.Repository}
	o := &orchestrator.Orchestrator{
		Journal: db, Selector: selector, Preparer: preparer,
		Agent:    runtimeAgent{Store: db, Agent: agent},
		Verifier: runtimeVerifier{Store: db, Executor: docker, Agent: agent},
	}
	outcome, runErr := o.Start(ctx, orchestrator.Config{
		RunID: runID, ProjectTime: time.Duration(policy.Manifest.Limits.MaxDurationSeconds) * time.Second,
		UserTime: requested, ProjectTries: policy.Manifest.Limits.MaxAttempts, UserTries: attempts,
		Local: true, SelectionInput: selectionInput,
		Progress: func(event orchestrator.ProgressEvent) { writeRunProgress(cmd.ErrOrStderr(), event) },
	})
	if runErr != nil || !outcome.Verification.Passed {
		if runErr == nil {
			runErr = fmt.Errorf("local run ended in state %s", outcome.Run.State)
		}
		return exitError{code: runtimeExitCode(outcome.Run, runErr), err: runErr, details: map[string]any{"run_id": runID, "state": outcome.Run.State}}
	}
	diffPath, err := writeLocalCandidateDiff(ctx, localSnapshot.Path, outcome.Prepared.Base, outcome.Verification)
	if err != nil {
		_ = invalidateLocalRun(ctx, db, runID, "verified_candidate_identity_changed")
		return exitError{code: 5, err: fmt.Errorf("persist inspectable local diff: %w", err), details: map[string]any{"run_id": runID}}
	}
	return outputLocalCandidate(cmd, db, outcome, localSnapshot.Repository, taskID, diffPath, jsonMode)
}
