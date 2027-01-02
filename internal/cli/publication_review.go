package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/publish"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/task"
	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func newReviewPublicationCommand() *cobra.Command {
	var jsonMode bool
	cmd := &cobra.Command{Use: "review-publication <run-id>", Short: "Review the exact immutable candidate before publication", Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured review metadata")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		db, err := openRunStore()
		if err != nil {
			return err
		}
		defer db.Close()
		run, err := db.Get(cmd.Context(), args[0])
		if err != nil {
			return exitError{code: 2, err: err}
		}
		evidence, err := evidenceFromRun(run)
		if err != nil {
			return err
		}
		if err = publish.ValidateVerifiedCheckpoint(run, evidence); err != nil {
			return fmt.Errorf("candidate is not eligible for contributor review: %w", err)
		}
		consent, err := publish.ConsentFor(evidence)
		if err != nil {
			return err
		}
		var saved struct {
			Data preparedRuntimeData `json:"prepared_data"`
		}
		_ = json.Unmarshal(run.Checkpoint, &saved)
		diff, err := candidateDiff(cmd.Context(), evidence)
		if err != nil {
			return err
		}
		if jsonMode {
			limits := map[string]any{
				"duration_seconds": int(run.RequestedLimit.Seconds()), "max_attempts": run.MaxAttempts,
				"project_max_active_leases":      saved.Data.Policy.Manifest.Tasks.MaxActiveLeases,
				"project_max_open_pull_requests": saved.Data.Policy.Manifest.Tasks.MaxOpenPullRequests,
				"executor_cpus":                  saved.Data.Policy.Manifest.Execution.CPUs,
				"executor_memory_mb":             saved.Data.Policy.Manifest.Execution.MemoryMB,
			}
			return output(cmd, true, map[string]any{
				"run_id": run.ID, "state": run.State, "target": publish.PublicationTarget(evidence),
				"base": evidence.BaseSHA, "result": evidence.ResultSHA, "policy": evidence.PolicyDigest,
				"limits": limits,
				"checks": evidence.Checks, "warnings": evidence.Limitations, "disclosure": "AI-assisted; no provider endorsement, contributor sign-off, or upstream attestation is implied.",
				"independent_review": evidence.Summary, "consent_digest": consent.Digest, "diff": diff,
			}, "")
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Candidate review — run %s\nTarget: %s (base %s)\nImmutable result: %s\nPolicy: %s\nEffective limits: %s, at most %d attempts; project permits %d active leases and %d open PRs; executor is %.2f CPUs / %d MiB\n",
			run.ID, publish.PublicationTarget(evidence), evidence.BaseSHA, evidence.ResultSHA, evidence.PolicyDigest,
			run.RequestedLimit, run.MaxAttempts, saved.Data.Policy.Manifest.Tasks.MaxActiveLeases,
			saved.Data.Policy.Manifest.Tasks.MaxOpenPullRequests, saved.Data.Policy.Manifest.Execution.CPUs,
			saved.Data.Policy.Manifest.Execution.MemoryMB)
		fmt.Fprintln(cmd.OutOrStdout(), "Checks:")
		for _, check := range evidence.Checks {
			fmt.Fprintf(cmd.OutOrStdout(), "- %s: passed=%t required=%t exit=%s timed_out=%t\n",
				check.ID, check.Passed, check.Required, formatReviewExitCode(check.ExitCode), check.TimedOut)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Independent review: %s\nConfigured check timeouts:\n", evidence.Summary)
		for _, check := range saved.Data.Policy.Manifest.Checks {
			fmt.Fprintf(cmd.OutOrStdout(), "- %s: %ds (required=%t)\n", check.ID, check.TimeoutSeconds, check.Required)
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Warnings:")
		for _, warning := range evidence.Limitations {
			fmt.Fprintf(cmd.OutOrStdout(), "- %s\n", warning)
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Disclosure: AI-assisted. No provider endorsement, contributor sign-off beyond this explicit publication consent, or upstream attestation is implied.")
		fmt.Fprintf(cmd.OutOrStdout(), "\nExact candidate diff:\n%s\nConsent digest: %s\nTo submit this exact candidate, run: altruforge submit-publication %s --approve %s\n", diff, consent.Digest, run.ID, consent.Digest)
		return nil
	}
	return cmd
}

func newSubmitPublicationCommand() *cobra.Command {
	var digest string
	var jsonMode bool
	cmd := &cobra.Command{Use: "submit-publication <run-id>", Short: "Explicitly approve and submit a reviewed candidate", Args: cobra.ExactArgs(1)}
	cmd.Flags().StringVar(&digest, "approve", "", "Consent digest shown by review-publication")
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured publication result")
	_ = cmd.MarkFlagRequired("approve")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return submitReviewedPublication(cmd.Context(), cmd, args[0], digest, jsonMode)
	}
	return cmd
}

func newCancelPublicationCommand() *cobra.Command {
	var jsonMode bool
	cmd := &cobra.Command{Use: "cancel-publication <run-id>", Short: "Cancel a waiting publication without contacting the forge", Args: cobra.ExactArgs(1)}
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured cancellation result")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		db, err := openRunStore()
		if err != nil {
			return err
		}
		defer db.Close()
		run, err := cancelWaitingPublication(cmd.Context(), db, args[0], "contributor_cancelled_publication")
		if err != nil {
			return err
		}
		if jsonMode {
			return output(cmd, true, map[string]any{"run_id": run.ID, "state": run.State, "publication_request_sent": false}, "")
		}
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "Run %s: publication cancelled; no publication request was sent.\n", run.ID)
		return err
	}
	return cmd
}

// cancelWaitingPublication serializes cancellation with submitPublication via
// the same runtime lock, then rereads state and side effects under that lock.
func cancelWaitingPublication(ctx context.Context, db *store.Store, runID, reason string) (store.Run, error) {
	release, _, err := acquireRuntimeLock(runID)
	if err != nil {
		return store.Run{}, fmt.Errorf("acquire publication lock for cancellation: %w", err)
	}
	if release == nil {
		return store.Run{}, exitError{code: 4, err: errRuntimeAlreadyLocked}
	}
	defer release()
	run, err := db.Get(ctx, runID)
	if err != nil {
		return store.Run{}, exitError{code: 2, err: err}
	}
	if run.State != store.AwaitingConsent && run.State != store.Paused {
		return store.Run{}, exitError{code: 2, err: fmt.Errorf("run is not awaiting publication consent: %s", run.State)}
	}
	effects, err := db.SideEffects(ctx, run.ID)
	if err != nil {
		return store.Run{}, fmt.Errorf("inspect publication effects before cancellation: %w", err)
	}
	for _, effect := range effects {
		if effect.Kind == "draft_pr" {
			return store.Run{}, exitError{code: 2, err: errors.New("publication intent exists; reconcile with submit-publication instead of cancelling an uncertain remote effect")}
		}
	}
	data, _ := json.Marshal(map[string]string{"state": "cancelled", "reason": reason})
	return db.Transition(ctx, run.ID, store.Cancelled, "publication-cancel-"+uuid.NewString(), "run.state_changed", data)
}

type publicationSubmitDependencies struct {
	inspect  func(context.Context, string) (selectionInput, error)
	validate func(context.Context, publish.Evidence, selectionInput, preparedRuntimeData, selectedScope) error
	publish  func(context.Context, *store.Store, publish.Evidence) (publish.Result, error)
}

func submitReviewedPublication(ctx context.Context, cmd *cobra.Command, runID, supplied string, jsonMode bool) error {
	return submitReviewedPublicationWith(ctx, cmd, runID, supplied, jsonMode, publicationSubmitDependencies{
		inspect: inspectRunProject,
		validate: func(ctx context.Context, evidence publish.Evidence, project selectionInput, data preparedRuntimeData, scope selectedScope) error {
			authority := publish.GitHubAuthority{}
			issues, err := (task.GitHubSource{Repository: evidence.Repository}).ListIssues(ctx)
			if err != nil {
				return fmt.Errorf("revalidate selected task: %w", err)
			}
			return validateCurrentPublicationContext(ctx, evidence, project, data, scope, issues, authority)
		},
		publish: func(ctx context.Context, db *store.Store, evidence publish.Evidence) (publish.Result, error) {
			publisher := publish.Publisher{Journal: db, Authority: publish.GitHubAuthority{}, Forge: publish.GitHubForge{}}
			return publisher.Publish(ctx, evidence)
		},
	})
}

func submitReviewedPublicationWith(ctx context.Context, cmd *cobra.Command, runID, supplied string, jsonMode bool, deps publicationSubmitDependencies) error {
	release, _, err := acquireRuntimeLock(runID)
	if err != nil {
		return fmt.Errorf("acquire publication lock: %w", err)
	}
	if release == nil {
		return exitError{code: 4, err: errRuntimeAlreadyLocked}
	}
	defer release()
	db, err := openRunStore()
	if err != nil {
		return err
	}
	defer db.Close()
	run, err := db.Get(ctx, runID)
	if err != nil {
		return exitError{code: 2, err: err}
	}
	evidence, err := evidenceFromRun(run)
	if err != nil {
		return err
	}
	// Re-read current project policy and authenticated account before accepting
	// consent. Publisher.Authority performs the independent live lease check.
	if deps.inspect == nil || deps.publish == nil {
		return errors.New("publication submission dependencies are required")
	}
	project, err := deps.inspect(ctx, evidence.Repository)
	if err != nil {
		return fmt.Errorf("revalidate current project policy: %w", err)
	}
	data, scope, err := recoveryCheckpointData(run)
	if err != nil {
		return err
	}
	if deps.validate != nil {
		if err = deps.validate(ctx, evidence, project, data, scope); err != nil {
			return exitError{code: 2, err: fmt.Errorf("approval is stale: %w", err)}
		}
	} else if project.Policy.BaseCommit != evidence.BaseSHA ||
		"sha256:"+project.Policy.PolicyDigest != evidence.PolicyDigest ||
		project.Holder.GitHubUserID != evidence.ActorID ||
		!strings.EqualFold(project.Holder.GitHubLogin, evidence.ActorLogin) {
		return exitError{code: 2, err: errors.New("approval is stale: current base, policy, or authenticated actor changed")}
	}
	consent, err := publish.ConsentFor(evidence)
	if err != nil {
		return err
	}
	if supplied != consent.Digest {
		return exitError{code: 2, err: errors.New("approval digest does not match the reviewed candidate, actor, policy, base, and target")}
	}
	if run.State != store.AwaitingConsent && run.State != store.Paused && run.State != store.Publishing {
		return exitError{code: 2, err: fmt.Errorf("run is not awaiting consent: %s", run.State)}
	}
	var checkpoint map[string]json.RawMessage
	if json.Unmarshal(run.Checkpoint, &checkpoint) != nil || checkpoint == nil {
		return errors.New("run checkpoint is invalid")
	}
	consentRaw, _ := json.Marshal(consent)
	checkpoint["publication_consent"] = consentRaw
	encoded, _ := json.Marshal(checkpoint)
	if err = db.SaveCheckpoint(ctx, run.ID, encoded, "publication-consent-"+uuid.NewString()); err != nil {
		return fmt.Errorf("persist contributor consent: %w", err)
	}
	evidence.ConsentDigest = consent.Digest
	result, err := deps.publish(ctx, db, evidence)
	if err != nil {
		return exitError{code: 5, err: err, details: map[string]any{"run_id": run.ID, "state": result.Run.State}}
	}
	if jsonMode {
		return output(cmd, true, map[string]any{"run_id": run.ID, "state": result.Run.State, "pull_request": result.PR}, "")
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Run %s: %s\nDraft PR: %s\n", run.ID, result.Run.State, result.PR.URL)
	return err
}

func evidenceFromRun(run store.Run) (publish.Evidence, error) {
	if run.Mode != "github" || (run.State != store.AwaitingConsent && run.State != store.Paused && run.State != store.Publishing) {
		return publish.Evidence{}, fmt.Errorf("run must be a GitHub candidate awaiting consent or recovering publication, got mode=%s state=%s", run.Mode, run.State)
	}
	var cp struct {
		Selection    orchestrator.Selection    `json:"selection"`
		Base         string                    `json:"base"`
		Policy       string                    `json:"policy"`
		Executor     string                    `json:"executor_identity"`
		Provider     string                    `json:"provider_ref"`
		Workspace    string                    `json:"workspace"`
		Data         json.RawMessage           `json:"prepared_data"`
		Verification orchestrator.Verification `json:"verification_result"`
	}
	if json.Unmarshal(run.Checkpoint, &cp) != nil || cp.Selection.TaskID == "" || cp.Workspace == "" {
		return publish.Evidence{}, errors.New("run checkpoint lacks selected task and prepared candidate")
	}
	var lease coordinator.Lease
	if json.Unmarshal(cp.Selection.Lease, &lease) != nil {
		return publish.Evidence{}, errors.New("run checkpoint lacks authoritative lease")
	}
	var data preparedRuntimeData
	if json.Unmarshal(cp.Data, &data) != nil {
		return publish.Evidence{}, errors.New("run checkpoint lacks prepared project metadata")
	}
	prepared := orchestrator.Prepared{Workspace: cp.Workspace, Base: cp.Base, Policy: cp.Policy, ExecutorID: cp.Executor, ProviderID: cp.Provider, Data: cp.Data}
	return publicationEvidence(orchestrator.Outcome{
		Run: run, Selection: cp.Selection, Prepared: prepared,
		Verification: cp.Verification,
	})
}

func candidateDiff(ctx context.Context, evidence publish.Evidence) (string, error) {
	if !validObjectID(evidence.BaseSHA) || !validObjectID(evidence.ResultSHA) {
		return "", errors.New("candidate diff requires full commit object IDs")
	}
	baseTree, err := candidateTree(ctx, evidence.Workspace, evidence.BaseSHA)
	if err != nil {
		return "", fmt.Errorf("resolve immutable base tree: %w", err)
	}
	resultTree, err := candidateTree(ctx, evidence.Workspace, evidence.ResultSHA)
	if err != nil {
		return "", fmt.Errorf("resolve immutable result tree: %w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "-C", evidence.Workspace, "diff",
		"--no-ext-diff", "--no-textconv", "--no-renames", "--binary", baseTree, resultTree, "--")
	cmd.Env = isolatedGitEnvironment()
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read immutable candidate diff: %w", err)
	}
	if len(out) > 16<<20 {
		return "", errors.New("candidate diff exceeds the review output limit")
	}
	return string(out), nil
}

func candidateTree(ctx context.Context, workspace, commit string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "--no-replace-objects", "-C", workspace,
		"rev-parse", "--verify", "--end-of-options", commit+"^{tree}")
	cmd.Env = isolatedGitEnvironment()
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	tree := strings.TrimSpace(string(out))
	if !validObjectID(tree) {
		return "", errors.New("Git returned an invalid source tree object ID")
	}
	return tree, nil
}

func validObjectID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	return strings.Trim(value, "0123456789abcdef") == ""
}

func formatReviewExitCode(exitCode *int) string {
	if exitCode == nil {
		return "unobserved"
	}
	return strconv.Itoa(*exitCode)
}

func isolatedGitEnvironment() []string {
	env := make([]string, 0, len(os.Environ())+8)
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if !ok || strings.HasPrefix(strings.ToUpper(key), "GIT_") ||
			strings.EqualFold(key, "PAGER") || strings.EqualFold(key, "GIT_PAGER") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_SYSTEM="+os.DevNull,
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_COUNT=0",
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_NO_LAZY_FETCH=1",
		"GIT_PAGER=cat",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_OPTIONAL_LOCKS=0",
	)
	return env
}
