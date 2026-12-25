package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/publish"
	"github.com/Lephiziel/altruforge/internal/store"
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
			fmt.Fprintf(cmd.OutOrStdout(), "- %s: passed=%t required=%t exit=%v timed_out=%t\n", check.ID, check.Passed, check.Required, check.ExitCode, check.TimedOut)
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
		run, err := db.Get(cmd.Context(), args[0])
		if err != nil {
			return exitError{code: 2, err: err}
		}
		if run.State != store.AwaitingConsent && run.State != store.Paused {
			return exitError{code: 2, err: fmt.Errorf("run is not awaiting publication consent: %s", run.State)}
		}
		effects, err := db.SideEffects(cmd.Context(), run.ID)
		if err != nil {
			return fmt.Errorf("inspect publication effects before cancellation: %w", err)
		}
		for _, effect := range effects {
			if effect.Kind == "draft_pr" {
				return exitError{code: 2, err: errors.New("publication intent exists; reconcile with submit-publication instead of cancelling an uncertain remote effect")}
			}
		}
		run, err = db.Transition(cmd.Context(), run.ID, store.Cancelled, "publication-cancel-"+uuid.NewString(), "run.state_changed",
			json.RawMessage(`{"state":"cancelled","reason":"contributor_cancelled_publication"}`))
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

func submitReviewedPublication(ctx context.Context, cmd *cobra.Command, runID, supplied string, jsonMode bool) error {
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
	project, err := inspectRunProject(ctx, evidence.Repository)
	if err != nil {
		return fmt.Errorf("revalidate current project policy: %w", err)
	}
	if project.Policy.BaseCommit != evidence.BaseSHA ||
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
	publisher := publish.Publisher{Journal: db, Authority: publish.GitHubAuthority{}, Forge: publish.GitHubForge{}}
	result, err := publisher.Publish(ctx, evidence)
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
	cmd := exec.CommandContext(ctx, "git", "-C", evidence.Workspace, "diff", "--no-ext-diff", "--binary", evidence.BaseSHA, evidence.ResultSHA, "--")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("read immutable candidate diff: %w", err)
	}
	if len(out) > 16<<20 {
		return "", errors.New("candidate diff exceeds the review output limit")
	}
	return string(out), nil
}
