package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Lephiziel/altruforge/internal/store"
)

const (
	testRun    = "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testTask   = "github:owner/repo#42"
	testLease  = "lease_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testBase   = "1111111111111111111111111111111111111111"
	testResult = "2222222222222222222222222222222222222222"
	testPolicy = "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	testTree   = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

type testJournal struct {
	mu          sync.Mutex
	run         store.Run
	effects     map[string]string
	transitions int
}

func (j *testJournal) Get(context.Context, string) (store.Run, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.run, nil
}
func (j *testJournal) Transition(_ context.Context, _ string, to store.State, _, _ string, _ json.RawMessage) (store.Run, error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.run.State = to
	j.run.UpdatedAt = time.Now()
	j.transitions++
	return j.run, nil
}
func (j *testJournal) SaveCheckpoint(_ context.Context, _ string, cp json.RawMessage, _ string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.run.Checkpoint = append(json.RawMessage(nil), cp...)
	return nil
}
func (j *testJournal) BeginSideEffect(_ context.Context, _, id, _ string, _ json.RawMessage) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.effects[id] == "" {
		j.effects[id] = "intent"
	}
	return nil
}
func (j *testJournal) SetSideEffectStatus(_ context.Context, _, id, status string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.effects[id] = status
	return nil
}

type testAuthority struct {
	authorize, record int
	err               error
}

func (a *testAuthority) Authorize(context.Context, Evidence) error { a.authorize++; return a.err }
func (a *testAuthority) RecordPublished(context.Context, Evidence, PullRequest) error {
	a.record++
	return a.err
}

type testForge struct {
	mu                     sync.Mutex
	pr                     *PullRequest
	pushes, creates, finds int
	loseResponse           bool
	body                   string
}

func (f *testForge) Find(context.Context, Evidence) (PullRequest, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finds++
	if f.pr == nil {
		return PullRequest{}, false, nil
	}
	return *f.pr, true, nil
}
func (f *testForge) PushResult(_ context.Context, _ Evidence, branch string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if branch != "altruforge/"+testRun {
		return fmt.Errorf("unexpected branch %q", branch)
	}
	f.pushes++
	return nil
}
func (f *testForge) CreateDraft(_ context.Context, _ Evidence, _, body string) (PullRequest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.creates++
	f.body = body
	pr := PullRequest{Number: 8, URL: "https://github.com/owner/repo/pull/8", Draft: true, HeadSHA: testResult, Checks: "pending"}
	f.pr = &pr
	if f.loseResponse {
		return PullRequest{}, errors.New("connection reset after server accepted request")
	}
	return pr, nil
}

func fixture(t *testing.T, state store.State) (Publisher, *testJournal, *testAuthority, *testForge, Evidence) {
	t.Helper()
	exit := 0
	lease, _ := json.Marshal(map[string]any{
		"lease_id": testLease, "task_id": testTask, "run_id": testRun, "generation": 4,
		"holder":   map[string]any{"github_user_id": 123, "github_login": "contributor"},
		"base_sha": testBase, "base_ref": "main", "policy_digest": testPolicy,
	})
	verification := map[string]any{
		"passed": true,
		"data": map[string]any{
			"passed": true, "base_sha": testBase, "policy_sha": testPolicy,
			"candidate_sha": testResult, "candidate_tree_digest": testTree,
			"checks": []Check{{ID: "tests", Required: true, ExitCode: &exit, Passed: true}},
			"review": map[string]any{"blocked": false, "summary": "No blockers."},
		},
	}
	cp, _ := json.Marshal(map[string]any{
		"task_id": testTask, "selection": map[string]any{"lease": json.RawMessage(lease)},
		"base": testBase, "policy": testPolicy,
		"verification_result": verification,
	})
	j := &testJournal{run: store.Run{ID: testRun, State: state, Checkpoint: cp}, effects: map[string]string{}}
	a, f := &testAuthority{}, &testForge{}
	e := Evidence{
		RunID: testRun, TaskID: testTask, LeaseID: testLease, Generation: 4, ActorID: 123,
		ActorLogin: "contributor", Repository: "owner/repo", Fork: "contributor/repo",
		Workspace: "/tmp/workspace", BaseSHA: testBase, BaseRef: "main", PolicyDigest: testPolicy,
		ResultSHA: testResult, ResultTreeDigest: testTree, Checks: []Check{{ID: "tests", Required: true, ExitCode: &exit, Passed: true}},
		Title: "Fix issue", Scope: `{"task_id":"github:owner/repo#42","issue_number":42,"acceptance_criteria":["Parser handles the pilot input.","Preserve the exact result."],"candidate_sha256":"cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc","body":"private issue body","labels":["internal"],"selection_reason":"ranked first"}`, Summary: "Implemented parser fix",
	}
	consent, err := ConsentFor(e)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(cp, &checkpoint); err != nil {
		t.Fatal(err)
	}
	consentRaw, _ := json.Marshal(consent)
	checkpoint["publication_consent"] = consentRaw
	cp, _ = json.Marshal(checkpoint)
	j.run.Checkpoint = cp
	return Publisher{Journal: j, Authority: a, Forge: f}, j, a, f, e
}

func TestPublishLostResponseReconcilesWithoutCreatingDuplicate(t *testing.T) {
	p, j, a, f, e := fixture(t, store.AwaitingConsent)
	f.loseResponse = true
	if _, err := p.Publish(context.Background(), e); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("first publish error = %v", err)
	}
	if j.run.State != store.Publishing || j.effects["draft-pr-"+testRun] != "intent" {
		t.Fatalf("intent/state not durable: state=%s effects=%v", j.run.State, j.effects)
	}
	result, err := p.Publish(context.Background(), e)
	if err != nil {
		t.Fatal(err)
	}
	if result.Run.State != store.AwaitingReview || result.PR.Number != 8 || result.PR.Checks != "pending" {
		t.Fatalf("publication result = %+v", result)
	}
	if f.creates != 1 || f.pushes != 1 || a.record != 1 {
		t.Fatalf("duplicate side effect: creates=%d pushes=%d registrations=%d", f.creates, f.pushes, a.record)
	}
	if !strings.Contains(string(j.run.Checkpoint), `"verification_result"`) ||
		!strings.Contains(string(j.run.Checkpoint), `"publication"`) {
		t.Fatalf("checkpoint did not preserve verified evidence: %s", j.run.Checkpoint)
	}
	if got, err := p.Publish(context.Background(), e); err != nil || got.PR.Number != 8 {
		t.Fatalf("idempotent completed replay = %+v, %v", got, err)
	}
	if f.creates != 1 {
		t.Fatalf("replay created another PR: %d", f.creates)
	}
}

func TestOwnerPublishLostResponseReconcilesWithoutCreatingDuplicate(t *testing.T) {
	p, j, a, f, e := fixture(t, store.AwaitingConsent)
	e = prepareOwnerEvidence(t, j, e)
	if !strings.Contains(PublicationTarget(e), "[same-repository owner route]") {
		t.Fatal("owner route was not explicit in the consent-bound target display")
	}
	f.loseResponse = true
	if _, err := p.Publish(context.Background(), e); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("first owner publish error = %v", err)
	}
	if j.run.State != store.Publishing || j.effects["draft-pr-"+testRun] != "intent" {
		t.Fatalf("owner intent/state not durable: state=%s effects=%v", j.run.State, j.effects)
	}
	if result, retryErr := p.Publish(context.Background(), e); retryErr != nil || result.Run.State != store.AwaitingReview {
		t.Fatalf("owner retry did not reconcile: result=%+v err=%v", result, retryErr)
	}
	if result, retryErr := p.Publish(context.Background(), e); retryErr != nil || result.PR.Number != 8 {
		t.Fatalf("repeated owner submission was not idempotent: result=%+v err=%v", result, retryErr)
	}
	if f.creates != 1 || f.pushes != 1 || a.record != 1 {
		t.Fatalf("owner route duplicated a side effect: creates=%d pushes=%d registrations=%d", f.creates, f.pushes, a.record)
	}
}

func prepareOwnerEvidence(t *testing.T, journal *testJournal, e Evidence) Evidence {
	t.Helper()
	e.ActorLogin = "owner"
	e.Target, e.TargetOwnerID, e.BranchPrefix = "owner", e.ActorID, "altruforge/"
	e.Fork = e.Repository
	var checkpoint map[string]json.RawMessage
	if err := json.Unmarshal(journal.run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	var selection map[string]json.RawMessage
	if err := json.Unmarshal(checkpoint["selection"], &selection); err != nil {
		t.Fatal(err)
	}
	var lease map[string]any
	if err := json.Unmarshal(selection["lease"], &lease); err != nil {
		t.Fatal(err)
	}
	holder := lease["holder"].(map[string]any)
	holder["github_login"] = e.ActorLogin
	selection["lease"], _ = json.Marshal(lease)
	checkpoint["selection"], _ = json.Marshal(selection)
	consent, err := ConsentFor(e)
	if err != nil {
		t.Fatal(err)
	}
	checkpoint["publication_consent"], _ = json.Marshal(consent)
	journal.run.Checkpoint, _ = json.Marshal(checkpoint)
	return e
}

func TestOwnerPublishCrashRecoveryAfterAmbiguousDraftCreation(t *testing.T) {
	ctx := context.Background()
	_, seed, _, forge, e := fixture(t, store.AwaitingConsent)
	e = prepareOwnerEvidence(t, seed, e)
	durable, err := store.Open(filepath.Join(t.TempDir(), "owner-runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	if _, err = durable.CreateWithLimits(ctx, e.RunID, time.Hour, 2); err != nil {
		t.Fatal(err)
	}
	states := []store.State{
		store.Preflighting, store.Selecting, store.Claiming, store.Preparing,
		store.Implementing, store.Verifying, store.AwaitingConsent,
	}
	for i, state := range states {
		if _, err = durable.Transition(ctx, e.RunID, state, fmt.Sprintf("owner-seed-%d", i),
			"run.state_changed", mustJSON(map[string]string{"state": string(state)})); err != nil {
			t.Fatal(err)
		}
		if state == store.Verifying {
			if err = durable.SaveCheckpoint(ctx, e.RunID, seed.run.Checkpoint, "owner-verified-checkpoint"); err != nil {
				t.Fatal(err)
			}
		}
	}
	authority := &testAuthority{}
	forge.loseResponse = true
	publisher := Publisher{Journal: durable, Authority: authority, Forge: forge}
	if _, err = publisher.Publish(ctx, e); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("owner publication did not record ambiguous response: %v", err)
	}
	if count, recoverErr := durable.RecoverInterrupted(ctx, "owner-startup-recovery"); recoverErr != nil || count != 1 {
		t.Fatalf("owner startup recovery count=%d err=%v", count, recoverErr)
	}
	forge.loseResponse = false
	result, err := publisher.Publish(ctx, e)
	if err != nil || result.Run.State != store.AwaitingReview || result.PR.Number != 8 || forge.creates != 1 {
		t.Fatalf("owner crash recovery result=%+v create calls=%d err=%v", result, forge.creates, err)
	}
}

func TestPublishRequiresMatchingPersistedConsent(t *testing.T) {
	p, j, a, forge, e := fixture(t, store.AwaitingConsent)
	e.ResultSHA = strings.Repeat("3", 40)
	if _, err := p.Publish(context.Background(), e); err == nil || !strings.Contains(err.Error(), "checkpoint") {
		t.Fatalf("changed candidate approval was accepted: %v", err)
	}
	var checkpoint map[string]json.RawMessage
	if err := json.Unmarshal(j.run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	delete(checkpoint, "publication_consent")
	j.run.Checkpoint, _ = json.Marshal(checkpoint)
	e.ResultSHA = testResult
	if _, err := p.Publish(context.Background(), e); err == nil || !strings.Contains(err.Error(), "consent") {
		t.Fatalf("missing explicit consent was accepted: %v", err)
	}
	if a.authorize != 0 || forge.pushes != 0 || forge.creates != 0 {
		t.Fatalf("rejected consent caused external effects: authorize=%d pushes=%d creates=%d", a.authorize, forge.pushes, forge.creates)
	}
}

func TestConsentDigestBindsActorBaseResultPolicyAndTarget(t *testing.T) {
	_, _, _, _, evidence := fixture(t, store.AwaitingConsent)
	original, err := ConsentFor(evidence)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(*Evidence){
		"actor":  func(e *Evidence) { e.ActorID++ },
		"base":   func(e *Evidence) { e.BaseSHA = strings.Repeat("3", 40) },
		"result": func(e *Evidence) { e.ResultSHA = strings.Repeat("3", 40) },
		"policy": func(e *Evidence) { e.PolicyDigest = "sha256:" + strings.Repeat("d", 64) },
		"target": func(e *Evidence) { e.Fork = "contributor/other-repo" },
		"route": func(e *Evidence) {
			e.Target = "owner"
			e.TargetOwnerID = e.ActorID
			e.ActorLogin = "owner"
			e.Repository = "owner/repo"
			e.Fork = e.Repository
		},
		"branch prefix": func(e *Evidence) { e.BranchPrefix = "maintainer/" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			changed := evidence
			mutate(&changed)
			consent, consentErr := ConsentFor(changed)
			if consentErr != nil {
				t.Fatal(consentErr)
			}
			if consent.Digest == original.Digest {
				t.Fatal("changed approval identity kept the same digest")
			}
		})
	}
}

func TestRecoveredGenerationRejectsPriorConsentDigest(t *testing.T) {
	p, journal, _, _, evidence := fixture(t, store.AwaitingConsent)
	oldConsent, err := ConsentFor(evidence)
	if err != nil {
		t.Fatal(err)
	}
	recovered := evidence
	recovered.LeaseID = "lease_" + strings.Repeat("b", 32)
	recovered.Generation++
	recovered.ConsentDigest = oldConsent.Digest
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(journal.run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	var selection map[string]json.RawMessage
	if err = json.Unmarshal(checkpoint["selection"], &selection); err != nil {
		t.Fatal(err)
	}
	var lease map[string]any
	if err = json.Unmarshal(selection["lease"], &lease); err != nil {
		t.Fatal(err)
	}
	lease["lease_id"], lease["generation"] = recovered.LeaseID, recovered.Generation
	lease["recovery"] = map[string]any{
		"previous_lease_id": evidence.LeaseID, "previous_generation": evidence.Generation,
		"result_commit": evidence.ResultSHA, "result_tree_digest": evidence.ResultTreeDigest,
		"task_fingerprint": strings.Repeat("c", 64),
	}
	selection["lease"], _ = json.Marshal(lease)
	checkpoint["selection"], _ = json.Marshal(selection)
	journal.run.Checkpoint, _ = json.Marshal(checkpoint)
	if _, err = p.Publish(context.Background(), recovered); err == nil ||
		!strings.Contains(err.Error(), "stale") {
		t.Fatalf("old-generation consent authorized recovered publication: %v", err)
	}
	if journal.run.State != store.AwaitingConsent || len(journal.effects) != 0 {
		t.Fatalf("stale consent created a publication effect: state=%s effects=%v", journal.run.State, journal.effects)
	}
	newConsent, err := ConsentFor(recovered)
	if err != nil {
		t.Fatal(err)
	}
	if newConsent.Digest == oldConsent.Digest {
		t.Fatal("fresh generation did not produce a new consent digest")
	}
}

func TestPublishExpiredLeaseCannotWriteAndKeepsIntent(t *testing.T) {
	p, journal, authority, forge, e := fixture(t, store.AwaitingConsent)
	authority.err = errors.New("lease expired")
	if _, err := p.Publish(context.Background(), e); err == nil || !strings.Contains(err.Error(), "not currently authorized") {
		t.Fatalf("expired lease publication error = %v", err)
	}
	if forge.pushes != 0 || forge.creates != 0 || journal.effects["draft-pr-"+testRun] != "intent" {
		t.Fatalf("expired lease result: pushes=%d creates=%d effects=%v", forge.pushes, forge.creates, journal.effects)
	}
}

func TestPublishRejectsMissingIndependentReview(t *testing.T) {
	p, journal, authority, forge, evidence := fixture(t, store.AwaitingConsent)
	var checkpoint map[string]any
	if err := json.Unmarshal(journal.run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	verification := checkpoint["verification_result"].(map[string]any)
	data := verification["data"].(map[string]any)
	data["review"] = map[string]any{"blocked": false, "summary": ""}
	journal.run.Checkpoint, _ = json.Marshal(checkpoint)
	if _, err := p.Publish(context.Background(), evidence); err == nil || !strings.Contains(err.Error(), "review evidence") {
		t.Fatalf("publication without independent review was accepted: %v", err)
	}
	if authority.authorize != 0 || forge.pushes != 0 || forge.creates != 0 {
		t.Fatalf("missing-review candidate caused external effects: authority=%d pushes=%d creates=%d", authority.authorize, forge.pushes, forge.creates)
	}
}

func TestPublishLostResponseRecoveryCanCompleteAfterStartupPause(t *testing.T) {
	ctx := context.Background()
	_, seed, _, forge, e := fixture(t, store.AwaitingConsent)
	durable, err := store.Open(filepath.Join(t.TempDir(), "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer durable.Close()
	if _, err = durable.CreateWithLimits(ctx, e.RunID, time.Hour, 2); err != nil {
		t.Fatal(err)
	}
	states := []store.State{
		store.Preflighting, store.Selecting, store.Claiming, store.Preparing,
		store.Implementing, store.Verifying, store.AwaitingConsent,
	}
	for i, state := range states {
		if _, err = durable.Transition(ctx, e.RunID, state, fmt.Sprintf("seed-%d", i),
			"run.state_changed", mustJSON(map[string]string{"state": string(state)})); err != nil {
			t.Fatal(err)
		}
		if state == store.Verifying {
			if err = durable.SaveCheckpoint(ctx, e.RunID, seed.run.Checkpoint, "verified-checkpoint"); err != nil {
				t.Fatal(err)
			}
		}
	}
	authority := &testAuthority{}
	forge.loseResponse = true
	publisher := Publisher{Journal: durable, Authority: authority, Forge: forge}
	if _, err = publisher.Publish(ctx, e); err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("first publication result: %v", err)
	}
	if count, recoverErr := durable.RecoverInterrupted(ctx, "startup-recovery"); recoverErr != nil || count != 1 {
		t.Fatalf("startup recovery count=%d err=%v", count, recoverErr)
	}
	forge.loseResponse = false
	result, err := publisher.Publish(ctx, e)
	if err != nil {
		t.Fatalf("publication retry after recovery: %v", err)
	}
	if result.Run.State != store.AwaitingReview || result.PR.Number != 8 || forge.creates != 1 {
		t.Fatalf("recovered publication state=%s PR=%+v create calls=%d", result.Run.State, result.PR, forge.creates)
	}
}

func TestPublishLostResponseDoesNotRecreatePRClosedBeforeRetry(t *testing.T) {
	publisher, journal, _, forge, e := fixture(t, store.AwaitingConsent)
	forge.loseResponse = true
	if _, err := publisher.Publish(context.Background(), e); err == nil {
		t.Fatal("first create should have an ambiguous response")
	}
	forge.pr.State = "closed"
	result, err := publisher.Publish(context.Background(), e)
	if err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("closed original PR was not treated as terminal: %v", err)
	}
	if result.Run.State != store.Blocked || journal.run.State != store.Blocked {
		t.Fatalf("closed publication did not end in a durable blocked outcome: result=%s journal=%s", result.Run.State, journal.run.State)
	}
	if journal.effects["draft-pr-"+testRun] != "observed" {
		t.Fatalf("closed PR observation was not recorded: effects=%v", journal.effects)
	}
	if forge.creates != 1 {
		t.Fatalf("retry recreated a maintainer-closed PR: creates=%d", forge.creates)
	}
}

func TestPublishRejectsStaleAuthorityBeforeAnyGitHubWrite(t *testing.T) {
	p, _, a, f, e := fixture(t, store.AwaitingConsent)
	a.err = errors.New("lease generation 3 is stale")
	if _, err := p.Publish(context.Background(), e); err == nil {
		t.Fatal("stale lease was accepted")
	}
	if f.finds != 0 || f.pushes != 0 || f.creates != 0 {
		t.Fatalf("GitHub touched before lease validation: %+v", f)
	}
}

func TestPublishRejectsChangedVerificationMetadata(t *testing.T) {
	p, _, _, f, e := fixture(t, store.AwaitingConsent)
	e.ResultSHA = strings.Repeat("3", 40)
	if _, err := p.Publish(context.Background(), e); err == nil {
		t.Fatal("changed result SHA was accepted")
	}
	if f.finds != 0 {
		t.Fatal("forge was contacted before verification")
	}
}

func TestDraftDescriptionRendersObservedExitCodeValue(t *testing.T) {
	_, _, _, _, e := fixture(t, store.AwaitingConsent)
	body, err := RenderDescription(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "exit_code=0") || strings.Contains(body, "exit_code=0x") ||
		!strings.Contains(body, "AI assistance") || !strings.Contains(body, e.ResultSHA) ||
		!strings.Contains(body, e.ResultTreeDigest) || !strings.Contains(body, e.PolicyDigest) ||
		!strings.Contains(body, "https://github.com/owner/repo/issues/42") ||
		!strings.Contains(body, "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc") ||
		strings.Contains(body, "private issue body") || strings.Contains(body, "selection_reason") ||
		strings.Contains(body, `"labels"`) {
		t.Fatalf("Draft description omitted or misrendered publication evidence:\n%s", body)
	}
}

func TestDraftDescriptionExpectedMarkdown(t *testing.T) {
	_, _, _, _, e := fixture(t, store.AwaitingConsent)
	body, err := RenderDescription(e)
	if err != nil {
		t.Fatal(err)
	}
	want := `<!-- altruforge-run:` + testRun + ` -->
<!-- altruforge-task:` + testTask + ` -->

## Task
[github:owner/repo#42](https://github.com/owner/repo/issues/42)

## Result
Implemented parser fix

## Scope
### Acceptance criteria
1. Parser handles the pilot input.
2. Preserve the exact result.


Issue snapshot digest: ` + "`sha256:" + strings.Repeat("c", 64) + "`" + `

## Checks
- Check ID: tests; passed=true, exit_code=0, timed_out=false (required=true)

## Limitations
- Upstream CI and human review have not yet been observed.

## Provenance
- AI assistance: this change was prepared with AI assistance; no provider endorsement is implied.
- Base commit: ` + testBase + `
- Immutable result commit: ` + testResult + `
- Result tree digest: ` + testTree + `
- Policy digest: ` + testPolicy + `
- Run: ` + testRun + `
- This PR is a draft; auto-merge is not enabled.
`
	if body != want {
		t.Fatalf("Draft description differs from expected Markdown fixture:\n--- got ---\n%s\n--- want ---\n%s", body, want)
	}
}

func TestPublishSendsRenderedDescriptionToFakeForge(t *testing.T) {
	p, _, _, forge, e := fixture(t, store.AwaitingConsent)
	want, err := RenderDescription(e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Publish(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if forge.body != want {
		t.Fatalf("fake publisher received unexpected description:\n%s", forge.body)
	}
}

func TestDraftDescriptionEscapesUntrustedCriteriaAndBoundsOmissions(t *testing.T) {
	_, _, _, _, e := fixture(t, store.AwaitingConsent)
	var scope map[string]any
	if err := json.Unmarshal([]byte(e.Scope), &scope); err != nil {
		t.Fatal(err)
	}
	criteria := []string{"Café ✅\nsecond line\x00 <script>alert(1)</script> [click](https://evil.example)"}
	for range 15 {
		criteria = append(criteria, strings.Repeat("oversized 🧪 ", 55))
	}
	scope["acceptance_criteria"] = criteria
	encoded, err := json.Marshal(scope)
	if err != nil {
		t.Fatal(err)
	}
	e.Scope = string(encoded)
	body, err := RenderDescription(e)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"<script>", "[click]", "\x00"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("untrusted issue text was active or unnormalized (%q):\n%s", forbidden, body)
		}
	}
	if !strings.Contains(body, "Café ✅") || !strings.Contains(body, "second line") ||
		!strings.Contains(body, "Omitted ") || !strings.Contains(body, "acceptance criteria to keep this description compact") ||
		!strings.Contains(body, "https://github.com/owner/repo/issues/42") {
		t.Fatalf("Unicode, multiline, or omission disclosure missing:\n%s", body)
	}
	if utf8.RuneCountInString(body) > maxDescriptionRunes {
		t.Fatalf("description exceeds %d runes", maxDescriptionRunes)
	}
}

func TestDraftDescriptionBoundsOversizedCompleteEvidence(t *testing.T) {
	_, _, _, _, e := fixture(t, store.AwaitingConsent)
	e.Summary = strings.Repeat("summary 🧪 ", 10000)
	e.Checks = make([]Check, 100)
	for i := range e.Checks {
		e.Checks[i] = Check{ID: strings.Repeat("#", 256), Required: true, Passed: false, TimedOut: i%2 == 0}
	}
	e.Limitations = make([]string, 50)
	for i := range e.Limitations {
		e.Limitations[i] = strings.Repeat("limitation <unsafe> ", 100)
	}
	body, err := RenderDescription(e)
	if err != nil {
		t.Fatal(err)
	}
	if got := utf8.RuneCountInString(body); got > maxDescriptionRunes {
		t.Fatalf("description has %d runes; maximum is %d", got, maxDescriptionRunes)
	}
	if !strings.Contains(body, "passed=false") || !strings.Contains(body, "timed_out=true") ||
		!strings.Contains(body, strings.Repeat("\\#", 256)) {
		t.Fatal("bounded rendering lost full check identities or failures")
	}
}

func TestDraftDescriptionPreservesDistinctLongCheckIDs(t *testing.T) {
	_, _, _, _, e := fixture(t, store.AwaitingConsent)
	prefix := strings.Repeat("a", 24)
	first, second := prefix+"-first-long-check", prefix+"-second-long-check"
	e.Checks = []Check{
		{ID: first, Required: true, Passed: true},
		{ID: second, Required: true, Passed: false},
	}
	body, err := RenderDescription(e)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "Check ID: "+first) || !strings.Contains(body, "Check ID: "+second) {
		t.Fatalf("full distinct check IDs were not preserved:\n%s", body)
	}
	if !strings.Contains(body, "passed=true") || !strings.Contains(body, "passed=false") {
		t.Fatalf("check outcomes were lost:\n%s", body)
	}
}

func TestCompletedPublicationRejectsDifferentTask(t *testing.T) {
	_, j, _, _, e := fixture(t, store.AwaitingConsent)
	checkpoint := map[string]any{
		"task_id": testTask,
		"publication": map[string]any{
			"run_id": testRun, "task_id": testTask,
			"result_sha": testResult, "result_tree_digest": testTree,
			"pull_request": PullRequest{
				Number: 8, URL: "https://github.com/owner/repo/pull/8",
				Draft: true, HeadSHA: testResult,
			},
		},
	}
	j.run.Checkpoint, _ = json.Marshal(checkpoint)
	e.TaskID = "github:owner/repo#43"
	if _, err := completedPR(j.run, e); err == nil {
		t.Fatal("completed publication for another task was returned as this task's result")
	}
}

func TestValidateAcceptsRenamedForkOwnedByActor(t *testing.T) {
	_, _, _, _, e := fixture(t, store.AwaitingConsent)
	e.Fork = "contributor/renamed-repo"
	if err := validate(e); err != nil {
		t.Fatalf("valid contributor-owned renamed fork rejected: %v", err)
	}
}

func TestConcurrentPublishSerializesSameRun(t *testing.T) {
	p, j, _, f, e := fixture(t, store.AwaitingConsent)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() { defer wg.Done(); _, err := p.Publish(context.Background(), e); errs <- err }()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if f.creates != 1 || j.run.State != store.AwaitingReview {
		t.Fatalf("concurrent publication duplicated side effect: creates=%d state=%s", f.creates, j.run.State)
	}
}
