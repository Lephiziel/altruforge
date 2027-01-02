package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/orchestrator"
	"github.com/Lephiziel/altruforge/internal/publish"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/task"
	"github.com/Lephiziel/altruforge/internal/verify"
	"github.com/spf13/cobra"
)

type publicationRecoveryAuthority interface {
	RecoverPublication(context.Context, publish.Evidence, string, string) (coordinator.Lease, error)
	Authorize(context.Context, publish.Evidence) error
	BaseIsAncestor(context.Context, string, string, string) error
}

type publicationRecoveryForge interface {
	Find(context.Context, publish.Evidence) (publish.PullRequest, bool, error)
	PublicationBranchState(context.Context, publish.Evidence) (bool, string, error)
}

type publicationRecoveryDependencies struct {
	inspect    func(context.Context, string) (selectionInput, error)
	issues     func(context.Context, string) ([]task.Candidate, error)
	authority  publicationRecoveryAuthority
	forge      publicationRecoveryForge
	afterGrant func() error
}

type publicationRecoveryIntent struct {
	EffectID         string            `json:"effect_id"`
	RequestID        string            `json:"request_id"`
	PreviousLease    coordinator.Lease `json:"previous_lease"`
	TaskFingerprint  string            `json:"task_fingerprint"`
	ResultSHA        string            `json:"result_sha"`
	ResultTreeDigest string            `json:"result_tree_digest"`
}

func newRecoverPublicationCommand() *cobra.Command {
	var jsonMode bool
	cmd := &cobra.Command{
		Use:   "recover-publication <run-id>",
		Short: "Request fresh publication authority for the same verified candidate",
		Long:  "Explicitly ask the trusted coordinator to replace an expired generation for the same immutable, already-verified candidate. This does not resume execution, select work, invoke a model, or submit publication.",
		Args:  cobra.ExactArgs(1),
	}
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured recovery result")
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		db, err := openRunStore()
		if err != nil {
			return err
		}
		defer db.Close()
		return recoverPublicationWith(cmd.Context(), cmd, db, args[0], jsonMode, publicationRecoveryDependencies{
			inspect: inspectRunProject,
			issues: func(ctx context.Context, repository string) ([]task.Candidate, error) {
				return (task.GitHubSource{Repository: repository}).ListIssues(ctx)
			},
			authority: publish.GitHubAuthority{},
			forge:     publish.GitHubForge{},
		})
	}
	return cmd
}

func recoverPublicationWith(ctx context.Context, cmd *cobra.Command, db *store.Store, runID string, jsonMode bool, deps publicationRecoveryDependencies) error {
	release, _, err := acquireRuntimeLock(runID)
	if err != nil {
		return fmt.Errorf("acquire publication-recovery lock: %w", err)
	}
	if release == nil {
		return exitError{code: 4, err: errRuntimeAlreadyLocked}
	}
	defer release()
	if deps.inspect == nil || deps.issues == nil || deps.authority == nil || deps.forge == nil {
		return errors.New("publication-recovery dependencies are required")
	}
	run, err := db.Get(ctx, runID)
	if err != nil {
		return exitError{code: 2, err: err}
	}
	if run.Mode != "github" || run.State != store.AwaitingConsent {
		return exitError{code: 2, err: fmt.Errorf("publication recovery requires a GitHub run awaiting consent, got mode=%s state=%s", run.Mode, run.State)}
	}
	evidence, err := evidenceFromRun(run)
	if err != nil {
		return err
	}
	if err = publish.ValidateVerifiedCheckpoint(run, evidence); err != nil {
		return fmt.Errorf("verified candidate validation failed: %w", err)
	}
	data, scope, err := recoveryCheckpointData(run)
	if err != nil {
		return err
	}
	verified, err := (verify.GitWorkspace{Dir: evidence.Workspace, Base: evidence.BaseSHA}).Snapshot(ctx)
	if err != nil || verified.CandidateSHA != evidence.ResultSHA || verified.TreeDigest != evidence.ResultTreeDigest {
		return errors.New("immutable candidate commit or tree no longer matches persisted verification evidence")
	}

	project, err := deps.inspect(ctx, evidence.Repository)
	if err != nil {
		return fmt.Errorf("revalidate current project identity and policy: %w", err)
	}
	issues, err := deps.issues(ctx, evidence.Repository)
	if err != nil {
		return fmt.Errorf("revalidate selected task: %w", err)
	}
	if err = validateCurrentPublicationContext(ctx, evidence, project, data, scope, issues, deps.authority); err != nil {
		return err
	}
	taskFingerprint := coordinator.TaskFingerprint(scope.Title, scope.Body)

	effects, err := db.SideEffects(ctx, run.ID)
	if err != nil {
		return fmt.Errorf("inspect persisted publication effects: %w", err)
	}
	var pending *store.SideEffect
	for i := range effects {
		effect := effects[i]
		switch effect.Kind {
		case "draft_pr":
			return errors.New("publication effect exists or may be ambiguous; authority recovery is refused")
		case "publication_authority_recovery":
			if effect.Status != "complete" {
				if pending != nil {
					return errors.New("multiple incomplete authority-recovery effects exist; refusing ambiguous adoption")
				}
				pending = &effect
			}
		}
	}

	if pending != nil {
		intent, decodeErr := decodeRecoveryIntent(*pending)
		if decodeErr != nil {
			return decodeErr
		}
		if intent.ResultSHA != evidence.ResultSHA || intent.ResultTreeDigest != evidence.ResultTreeDigest ||
			intent.TaskFingerprint != taskFingerprint {
			return errors.New("pending authority-recovery intent does not match the immutable candidate and task")
		}
		if adopted, ok := adoptedRecoveryLease(run, intent); ok {
			evidence = evidenceForLease(evidence, adopted)
			if err = ensureNoPublicationEffect(ctx, deps.forge, evidence); err != nil {
				return err
			}
			if err = db.SetSideEffectStatus(ctx, run.ID, intent.EffectID, "complete"); err != nil {
				return fmt.Errorf("complete durable recovered-authority adoption: %w", err)
			}
			// The checkpoint proves this historical generation was adopted. Its
			// journal is complete even if its short authority window has since
			// expired; only a live Authorize result may produce consent output.
			if err = deps.authority.Authorize(ctx, evidence); err == nil {
				return writeRecoveryResult(cmd, jsonMode, run, evidence, intent.PreviousLease.Generation)
			}
			run, err = db.Get(ctx, run.ID)
			if err != nil {
				return err
			}
		}
		if pending != nil && !sameLeaseIdentityFromEvidence(intent.PreviousLease, evidence) &&
			!recoveryLeaseWasAdopted(run, intent) {
			return errors.New("pending recovery request does not match the checkpoint's current old lease")
		}
		if pending != nil && recoveryLeaseWasAdopted(run, intent) {
			// evidence already identifies the adopted generation. Continue from
			// it with a new stable request identity instead of replaying the
			// expired request forever.
			return beginAuthorityRecovery(ctx, cmd, db, run, evidence, taskFingerprint, deps, jsonMode, 3)
		}
		if pending != nil {
			if err = ensureNoPublicationEffect(ctx, deps.forge, evidence); err != nil {
				return err
			}
			return finishAuthorityRecovery(ctx, cmd, db, run, evidence, intent, deps, jsonMode, 3)
		}
	}

	return beginAuthorityRecovery(ctx, cmd, db, run, evidence, taskFingerprint, deps, jsonMode, 3)
}

func beginAuthorityRecovery(ctx context.Context, cmd *cobra.Command, db *store.Store, run store.Run, evidence publish.Evidence, taskFingerprint string, deps publicationRecoveryDependencies, jsonMode bool, remaining int) error {
	if err := ensureNoPublicationEffect(ctx, deps.forge, evidence); err != nil {
		return err
	}
	token := recoveryRequestToken(evidence, taskFingerprint)
	intent := publicationRecoveryIntent{
		EffectID:  "publication-authority-" + evidence.LeaseID + "-" + fmt.Sprint(evidence.Generation),
		RequestID: "recovery-" + token, PreviousLease: leaseFromEvidence(run), TaskFingerprint: taskFingerprint,
		ResultSHA: evidence.ResultSHA, ResultTreeDigest: evidence.ResultTreeDigest,
	}
	payload, err := json.Marshal(intent)
	if err != nil {
		return err
	}
	if err = db.BeginSideEffect(ctx, run.ID, intent.EffectID, "publication_authority_recovery", payload); err != nil {
		return fmt.Errorf("persist authority-recovery intent before coordinator request: %w", err)
	}
	return finishAuthorityRecovery(ctx, cmd, db, run, evidence, intent, deps, jsonMode, remaining)
}

func finishAuthorityRecovery(ctx context.Context, cmd *cobra.Command, db *store.Store, run store.Run, evidence publish.Evidence, intent publicationRecoveryIntent, deps publicationRecoveryDependencies, jsonMode bool, remaining int) error {
	lease, err := deps.authority.RecoverPublication(ctx, evidence, intent.TaskFingerprint, strings.TrimPrefix(intent.RequestID, "recovery-"))
	if err != nil {
		return exitError{code: 5, err: fmt.Errorf("trusted coordinator authority recovery unresolved: %w", err)}
	}
	if !recoveredLeaseMatches(lease, evidence, intent) {
		return errors.New("trusted coordinator returned authority for a different candidate")
	}
	if err = ensureNoPublicationEffect(ctx, deps.forge, evidenceForLease(evidence, lease)); err != nil {
		return fmt.Errorf("publication state changed while authority recovery was pending: %w", err)
	}
	if err = db.SetSideEffectStatus(ctx, run.ID, intent.EffectID, "observed"); err != nil {
		return fmt.Errorf("persist observed authority grant for crash recovery: %w", err)
	}
	if deps.afterGrant != nil {
		if err = deps.afterGrant(); err != nil {
			return fmt.Errorf("authority grant observed; local adoption remains recoverable: %w", err)
		}
	}
	checkpoint, err := checkpointWithRecoveredLease(run.Checkpoint, lease)
	if err != nil {
		return err
	}
	if err = db.SaveCheckpoint(ctx, run.ID, checkpoint, "authority-adopt-"+strings.TrimPrefix(intent.RequestID, "recovery-")); err != nil {
		return fmt.Errorf("persist fresh authority adoption: %w", err)
	}
	if err = db.SetSideEffectStatus(ctx, run.ID, intent.EffectID, "complete"); err != nil {
		return fmt.Errorf("complete authority adoption journal: %w", err)
	}
	updated, err := db.Get(ctx, run.ID)
	if err != nil {
		return err
	}
	newEvidence, err := evidenceFromRun(updated)
	if err != nil {
		return err
	}
	if err = deps.authority.Authorize(ctx, newEvidence); err == nil {
		return writeRecoveryResult(cmd, jsonMode, updated, newEvidence, intent.PreviousLease.Generation)
	}
	if remaining <= 1 {
		return exitError{code: 5, err: errors.New("recovery grant was durably adopted but expired or became unavailable before consent; rerun recover-publication to request the next fenced generation")}
	}
	return beginAuthorityRecovery(ctx, cmd, db, updated, newEvidence, intent.TaskFingerprint, deps, jsonMode, remaining-1)
}

func writeRecoveryResult(cmd *cobra.Command, jsonMode bool, run store.Run, evidence publish.Evidence, previousGeneration uint64) error {
	consent, err := publish.ConsentFor(evidence)
	if err != nil {
		return err
	}
	result := map[string]any{
		"schema_version": "0.1", "run_id": run.ID, "state": run.State, "result": evidence.ResultSHA,
		"result_tree_digest": evidence.ResultTreeDigest, "base": evidence.BaseSHA,
		"policy": evidence.PolicyDigest, "previous_generation": previousGeneration,
		"lease_id": evidence.LeaseID, "generation": evidence.Generation,
		"consent_digest": consent.Digest, "consent_required": true,
		"authority_window_seconds":  coordinator.PublicationRecoveryLeaseSeconds,
		"execution_elapsed_seconds": run.Elapsed.Seconds(), "attempts": run.Attempts,
		"next": "review-publication",
	}
	if jsonMode {
		return output(cmd, true, result, "")
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "Run %s: fresh publication authority adopted for generation %d (prior generation %d fenced).\nCandidate: %s (%s)\nAuthority window: %ds; execution elapsed remains %.9fs; attempts %d/%d.\nReview the candidate and new consent digest with: altruforge review-publication %s\nNo publication was submitted.\n",
		run.ID, evidence.Generation, previousGeneration, evidence.ResultSHA, evidence.ResultTreeDigest,
		coordinator.PublicationRecoveryLeaseSeconds, run.Elapsed.Seconds(), run.Attempts, run.MaxAttempts, run.ID)
	return err
}

func recoveryCheckpointData(run store.Run) (preparedRuntimeData, selectedScope, error) {
	var cp struct {
		Data      preparedRuntimeData    `json:"prepared_data"`
		Selection orchestrator.Selection `json:"selection"`
	}
	if json.Unmarshal(run.Checkpoint, &cp) != nil || cp.Data.RunID != run.ID {
		return preparedRuntimeData{}, selectedScope{}, errors.New("run checkpoint lacks prepared publication metadata")
	}
	var scope selectedScope
	if json.Unmarshal(cp.Selection.Scope, &scope) != nil || scope.IssueNumber < 1 || scope.Title == "" {
		return preparedRuntimeData{}, selectedScope{}, errors.New("run checkpoint lacks the original selected task identity")
	}
	return cp.Data, scope, nil
}

func taskByNumber(issues []task.Candidate, number int) (task.Candidate, bool) {
	for _, issue := range issues {
		if issue.Number == number {
			return issue, true
		}
	}
	return task.Candidate{}, false
}

func validateCurrentPublicationContext(ctx context.Context, evidence publish.Evidence, project selectionInput, data preparedRuntimeData, scope selectedScope, issues []task.Candidate, authority publicationRecoveryAuthority) error {
	if project.Repository != evidence.Repository || project.Holder.GitHubUserID != evidence.ActorID ||
		!strings.EqualFold(project.Holder.GitHubLogin, evidence.ActorLogin) {
		return errors.New("authenticated actor or repository identity changed since candidate verification")
	}
	if !reflect.DeepEqual(project.Policy.Manifest, data.Policy.Manifest) ||
		!reflect.DeepEqual(project.Policy.Instructions, data.Policy.Instructions) ||
		project.Policy.Manifest.Project.DefaultBranch != evidence.BaseRef ||
		"sha256:"+project.Policy.PolicyDigest != evidence.PolicyDigest {
		return errors.New("current project policy sources or publication base branch differ from the verified candidate")
	}
	if project.Policy.BaseCommit != evidence.BaseSHA && evidence.Recovery == nil {
		return errors.New("current project base changed since candidate verification; only recovered authority may retain an ancestral pinned base")
	}
	if evidence.Recovery != nil &&
		(evidence.Recovery.PreviousGeneration+1 != evidence.Generation ||
			evidence.Recovery.ResultCommit != evidence.ResultSHA ||
			evidence.Recovery.ResultTreeDigest != evidence.ResultTreeDigest ||
			evidence.Recovery.TaskFingerprint != coordinator.TaskFingerprint(scope.Title, scope.Body)) {
		return errors.New("recovered authority does not bind this generation, candidate, and selected task")
	}
	if err := authority.BaseIsAncestor(ctx, evidence.Repository, evidence.BaseSHA, project.Policy.BaseCommit); err != nil {
		return fmt.Errorf("revalidate immutable candidate base: %w", err)
	}
	snapshot, err := (verify.GitWorkspace{Dir: evidence.Workspace, Base: evidence.BaseSHA}).Snapshot(ctx)
	if err != nil || snapshot.CandidateSHA != evidence.ResultSHA || snapshot.TreeDigest != evidence.ResultTreeDigest {
		return errors.New("immutable candidate commit or tree no longer matches persisted verification evidence")
	}
	currentTask, found := taskByNumber(issues, scope.IssueNumber)
	if !found || currentTask.State != "open" || currentTask.Title != scope.Title || currentTask.Body != scope.Body {
		return errors.New("selected issue is closed, unavailable, or its title/body changed since verification")
	}
	return nil
}

func ensureNoPublicationEffect(ctx context.Context, forge publicationRecoveryForge, evidence publish.Evidence) error {
	pr, found, err := forge.Find(ctx, evidence)
	if err != nil {
		return fmt.Errorf("cannot establish publication PR state: %w", err)
	}
	if found {
		return fmt.Errorf("matching publication PR #%d already exists; refusing authority recovery", pr.Number)
	}
	exists, head, err := forge.PublicationBranchState(ctx, evidence)
	if err != nil {
		return fmt.Errorf("cannot establish publication branch state: %w", err)
	}
	if exists {
		return fmt.Errorf("publication branch already exists at %s; refusing ambiguous authority recovery", head)
	}
	return nil
}

func recoveryRequestToken(evidence publish.Evidence, taskFingerprint string) string {
	raw, _ := json.Marshal(struct {
		RunID      string `json:"run_id"`
		LeaseID    string `json:"lease_id"`
		Generation uint64 `json:"generation"`
		ActorID    int64  `json:"actor_id"`
		Base       string `json:"base"`
		Policy     string `json:"policy"`
		Result     string `json:"result"`
		Tree       string `json:"tree"`
		Task       string `json:"task"`
	}{evidence.RunID, evidence.LeaseID, evidence.Generation, evidence.ActorID,
		evidence.BaseSHA, evidence.PolicyDigest, evidence.ResultSHA, evidence.ResultTreeDigest, taskFingerprint})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func decodeRecoveryIntent(effect store.SideEffect) (publicationRecoveryIntent, error) {
	if effect.Kind != "publication_authority_recovery" || effect.ID == "" ||
		(effect.Status != "intent" && effect.Status != "observed") {
		return publicationRecoveryIntent{}, errors.New("authority-recovery journal record is invalid")
	}
	var intent publicationRecoveryIntent
	if json.Unmarshal(effect.Payload, &intent) != nil || intent.EffectID != effect.ID ||
		intent.RequestID == "" || intent.PreviousLease.LeaseID == "" ||
		intent.PreviousLease.Generation == 0 || intent.ResultSHA == "" || intent.ResultTreeDigest == "" ||
		intent.TaskFingerprint == "" {
		return publicationRecoveryIntent{}, errors.New("authority-recovery intent lacks a stable request identity")
	}
	return intent, nil
}

func adoptedRecoveryLease(run store.Run, intent publicationRecoveryIntent) (coordinator.Lease, bool) {
	var cp struct {
		Selection struct {
			Lease json.RawMessage `json:"lease"`
		} `json:"selection"`
	}
	if json.Unmarshal(run.Checkpoint, &cp) != nil {
		return coordinator.Lease{}, false
	}
	var lease coordinator.Lease
	if json.Unmarshal(cp.Selection.Lease, &lease) != nil || lease.Recovery == nil {
		return coordinator.Lease{}, false
	}
	r := lease.Recovery
	return lease, r.PreviousLeaseID == intent.PreviousLease.LeaseID &&
		r.PreviousGeneration == intent.PreviousLease.Generation &&
		r.ResultCommit == intent.ResultSHA && r.ResultTreeDigest == intent.ResultTreeDigest &&
		r.TaskFingerprint == intent.TaskFingerprint
}

func recoveryLeaseWasAdopted(run store.Run, intent publicationRecoveryIntent) bool {
	_, adopted := adoptedRecoveryLease(run, intent)
	return adopted
}

func sameLeaseIdentityFromEvidence(lease coordinator.Lease, evidence publish.Evidence) bool {
	return lease.LeaseID == evidence.LeaseID && lease.Generation == evidence.Generation &&
		lease.TaskID == evidence.TaskID && lease.RunID == evidence.RunID &&
		lease.Holder.GitHubUserID == evidence.ActorID && lease.BaseSHA == evidence.BaseSHA &&
		lease.BaseRef == evidence.BaseRef && lease.PolicyDigest == evidence.PolicyDigest
}

func recoveredLeaseMatches(lease coordinator.Lease, evidence publish.Evidence, intent publicationRecoveryIntent) bool {
	if lease.Generation != evidence.Generation+1 || lease.TaskID != evidence.TaskID ||
		lease.RunID != evidence.RunID || lease.Holder.GitHubUserID != evidence.ActorID ||
		!strings.EqualFold(lease.Holder.GitHubLogin, evidence.ActorLogin) ||
		lease.BaseSHA != evidence.BaseSHA || lease.BaseRef != evidence.BaseRef ||
		lease.PolicyDigest != evidence.PolicyDigest || lease.LeaseID == evidence.LeaseID ||
		!lease.ExpiresAt.After(lease.IssuedAt) ||
		lease.ExpiresAt.Sub(lease.IssuedAt) > time.Duration(coordinator.PublicationRecoveryLeaseSeconds)*time.Second {
		return false
	}
	binding := lease.Recovery
	return binding != nil && binding.PreviousLeaseID == evidence.LeaseID &&
		binding.PreviousGeneration == evidence.Generation &&
		binding.ResultCommit == evidence.ResultSHA && binding.ResultTreeDigest == evidence.ResultTreeDigest &&
		binding.TaskFingerprint == intent.TaskFingerprint
}

func checkpointWithRecoveredLease(raw json.RawMessage, lease coordinator.Lease) (json.RawMessage, error) {
	var cp map[string]json.RawMessage
	if json.Unmarshal(raw, &cp) != nil || cp == nil {
		return nil, errors.New("run checkpoint is invalid during authority adoption")
	}
	var selection map[string]json.RawMessage
	if json.Unmarshal(cp["selection"], &selection) != nil || selection == nil {
		return nil, errors.New("run checkpoint lacks selection during authority adoption")
	}
	encodedLease, err := json.Marshal(lease)
	if err != nil {
		return nil, err
	}
	selection["lease"], err = json.Marshal(json.RawMessage(encodedLease))
	if err != nil {
		return nil, err
	}
	cp["selection"], err = json.Marshal(selection)
	if err != nil {
		return nil, err
	}
	delete(cp, "publication_consent")
	return json.Marshal(cp)
}

func evidenceForLease(e publish.Evidence, lease coordinator.Lease) publish.Evidence {
	e.LeaseID, e.Generation = lease.LeaseID, lease.Generation
	e.Recovery = lease.Recovery
	return e
}

func leaseFromEvidence(run store.Run) coordinator.Lease {
	var cp struct {
		Selection struct {
			Lease json.RawMessage `json:"lease"`
		} `json:"selection"`
	}
	_ = json.Unmarshal(run.Checkpoint, &cp)
	var lease coordinator.Lease
	_ = json.Unmarshal(cp.Selection.Lease, &lease)
	return lease
}
