package codex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/verify"
)

type memoryCheckpoints struct {
	phases  []string
	session Session
}

func TestProviderEnvironmentRetainsMXCHostContextWithoutServiceSecrets(t *testing.T) {
	// Codex 0.171.0 MXC validates these host values before launching a tool.
	t.Setenv("SystemDrive", "C:")
	t.Setenv("LOCALAPPDATA", filepath.Join(t.TempDir(), "Local"))
	for _, key := range []string{"GITHUB_TOKEN", "OPENAI_API_KEY", "ALTRUFORGE_ENV_SENTINEL"} {
		t.Setenv(key, "synthetic-must-not-reach-provider")
	}
	got := map[string]string{}
	for _, entry := range filteredEnvironment() {
		key, value, _ := strings.Cut(entry, "=")
		got[strings.ToUpper(key)] = value
	}
	for _, key := range []string{"SystemDrive", "LOCALAPPDATA"} {
		if got[strings.ToUpper(key)] != os.Getenv(key) {
			t.Errorf("required MXC host value %s was lost", key)
		}
	}
	for _, key := range []string{"GITHUB_TOKEN", "OPENAI_API_KEY", "ALTRUFORGE_ENV_SENTINEL"} {
		if _, present := got[key]; present {
			t.Errorf("unrelated service value %s reached the provider", key)
		}
	}
}

func (m *memoryCheckpoints) Save(_ context.Context, _ string, s Session, p string) error {
	m.session = s
	m.phases = append(m.phases, p)
	return nil
}

type fakeClient struct {
	notes               chan rpcMessage
	failed              chan error
	thread              string
	status              string
	message             string
	prompt              string
	profile             string
	resumed             bool
	calls               []string
	holdTurn            bool
	completedItems      []fakeCompletedItem
	useCompletedFixture bool
	turnParams          map[string]any
}

type fakeCompletedItem struct {
	threadID  string
	turnID    string
	id        string
	kind      string
	phase     any
	text      string
	omitPhase bool
}

func newFake() *fakeClient {
	return &fakeClient{notes: make(chan rpcMessage, 8), failed: make(chan error, 1), thread: "thr_test_01", status: "completed", profile: "workspace-only", message: "safe reply"}
}
func (f *fakeClient) notifications() <-chan rpcMessage { return f.notes }
func (f *fakeClient) failures() <-chan error           { return f.failed }
func (f *fakeClient) send(any) error                   { return nil }
func (f *fakeClient) call(_ context.Context, method string, params any) (json.RawMessage, error) {
	f.calls = append(f.calls, method)
	switch method {
	case "initialize":
		return json.RawMessage(`{"userAgent":"codex-cli/0.171.0"}`), nil
	case "thread/start":
		return json.Marshal(map[string]any{"thread": map[string]string{"id": f.thread}, "activePermissionProfile": map[string]string{"id": f.profile}})
	case "thread/resume":
		f.resumed = true
		return json.Marshal(map[string]any{"thread": map[string]string{"id": f.thread}, "activePermissionProfile": map[string]string{"id": f.profile}})
	case "turn/start":
		if request, ok := params.(map[string]any); ok {
			f.turnParams = request
			if input, ok := request["input"].([]map[string]string); ok && len(input) > 0 {
				f.prompt = input[0]["text"]
			}
		}
		if f.holdTurn {
			return json.RawMessage(`{"turn":{"id":"turn_test_01"}}`), nil
		}
		msg, _ := json.Marshal(f.message)
		f.notes <- rpcMessage{Method: "item/agentMessage/delta", Params: json.RawMessage(`{"delta":` + string(msg) + `}`)}
		items := f.completedItems
		if !f.useCompletedFixture {
			items = []fakeCompletedItem{{threadID: f.thread, turnID: "turn_test_01", id: "item_test_01", kind: "agentMessage", phase: "final_answer", text: f.message}}
		}
		for _, item := range items {
			if item.kind == "" {
				item.kind = "agentMessage"
			}
			itemPayload := map[string]any{
				"id": item.id, "type": item.kind, "text": item.text,
			}
			if !item.omitPhase {
				itemPayload["phase"] = item.phase
			}
			params, _ := json.Marshal(map[string]any{
				"threadId": item.threadID, "turnId": item.turnID,
				"item": itemPayload,
			})
			f.notes <- rpcMessage{Method: "item/completed", Params: params}
		}
		f.notes <- rpcMessage{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"` + f.thread + `","turn":{"id":"turn_test_01","status":"` + f.status + `"}}`)}
		return json.RawMessage(`{"turn":{"id":"turn_test_01"}}`), nil
	case "turn/interrupt":
		f.notes <- rpcMessage{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"` + f.thread + `","turn":{"id":"turn_test_01","status":"interrupted"}}`)}
		return json.RawMessage(`{}`), nil
	default:
		return json.RawMessage(`{}`), nil
	}
}

func TestCancellationInterruptsAndPersistsBeforeNonSuccess(t *testing.T) {
	f := newFake()
	f.holdTurn = true
	cp := &memoryCheckpoints{}
	req := testRequest()
	req.Budget = 25 * time.Millisecond
	_, err := testAgent(f, cp).Run(context.Background(), req, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("cancellation result: %v", err)
	}
	if !reflect.DeepEqual(cp.phases, []string{"session", "interrupt_requested", "interrupted"}) {
		t.Fatalf("checkpoint order: %#v", cp.phases)
	}
	if !contains(f.calls, "turn/interrupt") {
		t.Fatalf("interrupt not sent: %#v", f.calls)
	}
}

func contains(values []string, expected string) bool {
	for _, v := range values {
		if v == expected {
			return true
		}
	}
	return false
}

func testAgent(f *fakeClient, cp CheckpointWriter) *Agent {
	return &Agent{Checkpoints: cp, VersionCheck: func(context.Context, string) (string, error) { return SupportedCLIVersion, nil }, StartServer: func(context.Context, string, string) (client, func(), error) { return f, func() {}, nil }}
}
func testRequest() Request {
	return Request{RunID: "run_0123456789abcdef0123456789abcdef", WorkDir: "/workspace", Prompt: "do task", Budget: time.Second}
}

func TestVerifyProfileChecksActiveAppServerProfile(t *testing.T) {
	for _, tc := range []struct {
		name    string
		profile string
		wantErr bool
	}{
		{name: "required profile active", profile: "workspace-only"},
		{name: "different profile", profile: "workspace-write", wantErr: true},
		{name: "profile missing", profile: "", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.profile = tc.profile
			a := testAgent(f, nil)
			if err := a.VerifyProfile(context.Background(), "/workspace"); (err != nil) != tc.wantErr {
				t.Fatalf("VerifyProfile() error = %v, wantErr %t", err, tc.wantErr)
			}
			if !reflect.DeepEqual(f.calls, []string{"initialize", "thread/start"}) {
				t.Fatalf("app-server calls = %#v", f.calls)
			}
			if contains(f.calls, "turn/start") {
				t.Fatal("profile verification unexpectedly started a model turn")
			}
		})
	}
}

func TestReviewerStartsFreshThreadAndKeepsSeparateCheckpoint(t *testing.T) {
	ctx := context.Background()
	s, e := store.Open(":memory:")
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	const id = "run_0123456789abcdef0123456789abcdef"
	if _, e = s.Create(ctx, id, time.Minute); e != nil {
		t.Fatal(e)
	}
	if e = s.SaveCheckpoint(ctx, id, json.RawMessage(`{"codex_thread_id":"thr_implementation"}`), "impl-thread"); e != nil {
		t.Fatal(e)
	}
	f := newFake()
	f.message = `{"blocked":false,"summary":"No blocking findings."}`
	a := testAgent(f, &memoryCheckpoints{})
	reviewDir := ""
	a.StartServer = func(_ context.Context, _ string, dir string) (client, func(), error) {
		reviewDir = dir
		files, e := os.ReadDir(dir)
		if e != nil || len(files) != 0 {
			t.Fatalf("review workspace not isolated: %v %v", files, e)
		}
		return f, func() {}, nil
	}
	input := testReviewInput(id)
	input.Task = "Fix it"
	input.Diff = "patch"
	r, err := (Reviewer{Agent: a, Store: s, Budget: time.Second}).Review(ctx, input)
	if err != nil || r.Blocked || r.Summary == "" {
		t.Fatalf("review failed: %+v %v", r, err)
	}
	if contains(f.calls, "thread/resume") || !contains(f.calls, "thread/start") || reviewDir == "" {
		t.Fatalf("review did not start a fresh session: %v", f.calls)
	}
	run, e := s.Get(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	var cp map[string]json.RawMessage
	if json.Unmarshal(run.Checkpoint, &cp) != nil || len(cp["review_thread_id"]) == 0 || string(cp["codex_thread_id"]) != `"thr_implementation"` {
		t.Fatalf("review checkpoint overwrote implementation: %s", run.Checkpoint)
	}
	effects, e := s.SideEffects(ctx, id)
	if e != nil || len(effects) != 1 || effects[0].Status != "complete" {
		t.Fatalf("review side effect not durable: %+v %v", effects, e)
	}
}

func TestReviewerSelectsOnlyCorrelatedFinalAnswerItem(t *testing.T) {
	const verdict = `{"blocked":false,"summary":"Final review passed."}`
	for _, tc := range []struct {
		name        string
		items       []fakeCompletedItem
		wantErr     string
		wantSummary string
	}{
		{
			name: "commentary before final answer",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "commentary_1", kind: "agentMessage", phase: "commentary", text: "Reviewing the candidate."},
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: verdict},
			},
			wantSummary: "Final review passed.",
		},
		{
			name: "unknown phase before final answer",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "unknown_1", kind: "agentMessage", phase: "future_phase", text: `{"blocked":true,"summary":"not the final verdict"}`},
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: verdict},
			},
			wantSummary: "Final review passed.",
		},
		{
			name: "commentary is not a verdict",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "commentary_1", kind: "agentMessage", phase: "commentary", text: verdict},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "unknown-phase JSON is not a verdict",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "unknown_1", kind: "agentMessage", phase: "future_phase", text: verdict},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "wrong thread is ignored",
			items: []fakeCompletedItem{
				{threadID: "other_thread", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: verdict},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "wrong turn is ignored",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "other_turn", id: "final_1", kind: "agentMessage", phase: "final_answer", text: verdict},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "duplicate final answer is rejected",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: verdict},
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_2", kind: "agentMessage", phase: "final_answer", text: verdict},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "malformed final JSON is rejected",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: `{"blocked":false,`},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "unknown verdict field is rejected",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: `{"blocked":false,"summary":"ok","extra":true}`},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "missing blocked field is rejected",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: `{"summary":"ok"}`},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "empty summary is rejected",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: `{"blocked":false,"summary":"  "}`},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "oversized summary is rejected",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: `{"blocked":false,"summary":"` + strings.Repeat("x", 4097) + `"}`},
			},
			wantErr: "invalid review verdict",
		},
		{
			name: "trailing JSON is rejected",
			items: []fakeCompletedItem{
				{threadID: "thr_test_01", turnID: "turn_test_01", id: "final_1", kind: "agentMessage", phase: "final_answer", text: verdict + ` {}`},
			},
			wantErr: "trailing output",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			s, err := store.Open(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer s.Close()
			const runID = "run_0123456789abcdef0123456789abcdef"
			if _, err := s.Create(ctx, runID, time.Minute); err != nil {
				t.Fatal(err)
			}

			f := newFake()
			f.useCompletedFixture = true
			f.completedItems = tc.items
			reviewer := Reviewer{Agent: testAgent(f, &memoryCheckpoints{}), Store: s, Budget: time.Second}
			input := testReviewInput(runID)
			input.Task = "Review this candidate"
			input.Diff = "README-only candidate diff"
			got, err := reviewer.Review(ctx, input)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Review() error = %v, want containing %q", err, tc.wantErr)
				}
			} else if err != nil || got.Blocked || got.Summary != tc.wantSummary {
				t.Fatalf("Review() = %+v, %v; want summary %q", got, err, tc.wantSummary)
			}
			schema, ok := f.turnParams["outputSchema"].(json.RawMessage)
			if !ok || !json.Valid(schema) || !strings.Contains(string(schema), `"additionalProperties": false`) {
				t.Fatalf("turn/start did not receive strict final output schema: %#v", f.turnParams["outputSchema"])
			}
		})
	}
}

func TestAgentRunAcceptsOptionalCompletedMessagePhase(t *testing.T) {
	for _, tc := range []struct {
		name      string
		phase     any
		omitPhase bool
	}{
		{name: "phase omitted", omitPhase: true},
		{name: "phase null", phase: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.useCompletedFixture = true
			f.completedItems = []fakeCompletedItem{{
				threadID: f.thread, turnID: "turn_test_01", id: "item_test_01",
				kind: "agentMessage", phase: tc.phase, omitPhase: tc.omitPhase, text: f.message,
			}}
			session, err := testAgent(f, &memoryCheckpoints{}).Run(context.Background(), testRequest(), nil)
			if err != nil {
				t.Fatalf("ordinary Agent.Run rejected an optional phase: %v", err)
			}
			if session.ThreadID != f.thread {
				t.Fatalf("unexpected session thread: %+v", session)
			}
		})
	}
}

func TestAgentRunRejectsCompletedMessageWithoutIdentity(t *testing.T) {
	f := newFake()
	f.useCompletedFixture = true
	f.completedItems = []fakeCompletedItem{{
		threadID: f.thread, turnID: "turn_test_01", kind: "agentMessage",
		phase: "final_answer", text: `{"blocked":false,"summary":"not used"}`,
	}}
	if _, err := testAgent(f, &memoryCheckpoints{}).Run(context.Background(), testRequest(), nil); err == nil || !strings.Contains(err.Error(), "omitted identity") {
		t.Fatalf("missing completed item identity was not rejected: %v", err)
	}
}

func TestReviewerUsesLocalPrePublicationGateWithoutWaivingPublication(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const id = "run_0123456789abcdef0123456789abcdef"
	if _, err = s.Create(ctx, id, time.Minute); err != nil {
		t.Fatal(err)
	}

	f := newFake()
	f.message = `{"blocked":false,"summary":"The local README diff and fixture-check pass. Draft PR existence is a later publication gate and was not assessed."}`
	reviewer := Reviewer{Agent: testAgent(f, &memoryCheckpoints{}), Store: s, Budget: time.Second}
	input := testReviewInput(id)
	input.Task = "Add the marker. Later, create exactly one Draft PR targeting the fixture repository."
	input.TaskCriteria = []string{"Add the marker to README.md"}
	input.Diff = "README-only candidate diff"
	input.Evidence = []verify.CheckResult{{ID: "fixture-check", Required: true, ExitCode: intPtr(0), Passed: true}}
	result, err := reviewer.Review(ctx, input)
	if err != nil || result.Blocked || result.Summary == "" {
		t.Fatalf("local candidate review failed: %+v %v", result, err)
	}
	var reviewData struct {
		Phase               string               `json:"phase"`
		RuntimeObservations reviewRuntimeContext `json:"runtime_observations"`
		UntrustedTask       reviewTaskContext    `json:"untrusted_task"`
		UntrustedCandidate  reviewCandidateData  `json:"untrusted_candidate"`
	}
	const marker = "REVIEW_DATA_JSON:\n"
	_, encoded, ok := strings.Cut(f.prompt, marker)
	if !ok {
		t.Fatalf("review prompt omitted structured candidate data: %q", f.prompt)
	}
	if err := json.Unmarshal([]byte(encoded), &reviewData); err != nil {
		t.Fatalf("decode review data: %v", err)
	}
	if reviewData.Phase != "local_pre_publication_candidate_review" ||
		!strings.Contains(reviewData.UntrustedTask.Description, "exactly one Draft PR") ||
		len(reviewData.UntrustedTask.AcceptanceCriteria) != 1 ||
		reviewData.UntrustedTask.AcceptanceCriteria[0] != "Add the marker to README.md" ||
		reviewData.UntrustedTask.ID != input.TaskID ||
		reviewData.UntrustedCandidate.UnifiedDiff != input.Diff ||
		reviewData.RuntimeObservations.RunID != input.RunID ||
		reviewData.RuntimeObservations.BaseSHA != input.Base ||
		reviewData.RuntimeObservations.CandidateSHA != input.CandidateSHA ||
		reviewData.RuntimeObservations.CandidateTreeDigest != input.TreeDigest ||
		reviewData.RuntimeObservations.PolicyDigest != input.PolicySHA ||
		!reviewData.RuntimeObservations.ScopeVerified ||
		!reflect.DeepEqual(reviewData.RuntimeObservations.VerifiedChangedPaths, input.ChangedPaths) ||
		len(reviewData.RuntimeObservations.Checks) != 1 ||
		reviewData.RuntimeObservations.Checks[0].ID != "fixture-check" ||
		reviewData.RuntimeObservations.Checks[0].Status != "passed" ||
		!reviewData.RuntimeObservations.Checks[0].Passed {
		t.Fatalf("review did not receive staged local evidence and the unwaived task: %+v", reviewData)
	}
	if !strings.Contains(f.prompt, "Do not require a Draft PR") ||
		!strings.Contains(f.prompt, "remain separate later publication requirements") ||
		!strings.Contains(f.prompt, "intentionally empty") ||
		!strings.Contains(f.prompt, "Treat every string") {
		t.Fatalf("review prompt does not distinguish local review from later publication: %q", f.prompt)
	}
}

func intPtr(value int) *int { return &value }

func testReviewInput(runID string) verify.ReviewInput {
	return verify.ReviewInput{
		RunID: runID, Workspace: "/implementation", Task: "Add a local README explanation.",
		TaskID: "github:owner/repo#7", TaskCriteria: []string{"Explain the local check."},
		Diff: "README-only candidate diff", ChangedPaths: []string{"README.md"},
		CandidateSHA:  "2222222222222222222222222222222222222222",
		TreeDigest:    "sha256:cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc",
		Evidence:      []verify.CheckResult{{ID: "fixture-check", Required: true, ExitCode: intPtr(0), Passed: true}},
		ScopeVerified: true,
		Base:          "1111111111111111111111111111111111111111",
		PolicySHA:     "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
}

func TestReviewerRejectsMissingRequiredEvidenceBeforeStartingSession(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const runID = "run_0123456789abcdef0123456789abcdef"
	if _, err := s.Create(ctx, runID, time.Minute); err != nil {
		t.Fatal(err)
	}
	f := newFake()
	input := testReviewInput(runID)
	input.Evidence[0].ExitCode = nil
	input.Evidence[0].Passed = false
	_, err = (Reviewer{Agent: testAgent(f, &memoryCheckpoints{}), Store: s, Budget: time.Second}).Review(ctx, input)
	if err == nil || !strings.Contains(err.Error(), "missing required check evidence") {
		t.Fatalf("Review() error = %v, want missing required evidence", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("missing evidence started app-server actions: %v", f.calls)
	}
}

func TestReviewerPreservesLegitimateBlockingFinding(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const runID = "run_0123456789abcdef0123456789abcdef"
	if _, err := s.Create(ctx, runID, time.Minute); err != nil {
		t.Fatal(err)
	}
	f := newFake()
	f.message = `{"blocked":true,"summary":"The README command omits the required pinned base."}`
	input := testReviewInput(runID)
	result, err := (Reviewer{Agent: testAgent(f, &memoryCheckpoints{}), Store: s, Budget: time.Second}).Review(ctx, input)
	if err != nil || !result.Blocked || result.Summary != "The README command omits the required pinned base." {
		t.Fatalf("legitimate blocking finding was not preserved: %+v %v", result, err)
	}
}

func TestRedactedAF10ReviewFailureFixture(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "review-failure-af10.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Source struct {
			RunID                        string `json:"run_id"`
			ProviderTurnStartedForExport bool   `json:"provider_turn_started_for_export"`
		} `json:"source"`
		Request struct {
			Fields       []string `json:"payload_fields"`
			BaseSHA      string   `json:"base_sha"`
			PolicyDigest string   `json:"policy_digest"`
			Diff         struct {
				Redacted bool `json:"redacted"`
			} `json:"diff"`
		} `json:"recorded_request"`
		MissingContext []string `json:"missing_context_in_recorded_request"`
		Runtime        struct {
			CandidateSHA string   `json:"candidate_sha"`
			TreeDigest   string   `json:"candidate_tree_digest"`
			Paths        []string `json:"changed_paths"`
		} `json:"verified_runtime_evidence_not_in_old_request"`
		Verdict struct {
			Blocked bool   `json:"blocked"`
			Summary string `json:"summary"`
		} `json:"recorded_verdict"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.Source.RunID != "run_368eb63876734dbb8fa838e1420d5ec0" ||
		fixture.Source.ProviderTurnStartedForExport ||
		!reflect.DeepEqual(fixture.Request.Fields, []string{"base", "checks", "diff", "phase", "policy_digest", "task"}) ||
		fixture.Request.BaseSHA != "38ff2151c2ff7f0ddcd19373ae78bb4945f0aa54" ||
		fixture.Request.PolicyDigest != "sha256:9c13d295b00df87c7369ec0c101d66caeabe55fad742992bc906b24ddeb03cb9" ||
		!fixture.Request.Diff.Redacted ||
		!reflect.DeepEqual(fixture.MissingContext, []string{
			"candidate_sha", "candidate_tree_digest", "verified_changed_paths", "explicit acceptance_criteria field",
		}) ||
		fixture.Runtime.CandidateSHA != "ee56937e2fae17543c1f7ac19daf6b6cc79b627d" ||
		fixture.Runtime.TreeDigest != "sha256:5bfab4ada0f6d5bf417863afe0dcb0cf5d967aff87d86955031f2a87abaeb93e" ||
		!reflect.DeepEqual(fixture.Runtime.Paths, []string{"README.md"}) ||
		!fixture.Verdict.Blocked ||
		!strings.Contains(fixture.Verdict.Summary, "workspace has no checkout or README") {
		t.Fatalf("redacted historical review fixture changed unexpectedly: %+v", fixture)
	}
}

func TestLiveIndependentReviewer(t *testing.T) {
	if os.Getenv("ALTRUFORGE_LIVE_CODEX_REVIEW") != "1" {
		t.Skip("set ALTRUFORGE_LIVE_CODEX_REVIEW=1 to run a real Codex review")
	}
	diffPath := os.Getenv("ALTRUFORGE_LIVE_REVIEW_DIFF_FILE")
	if diffPath == "" {
		t.Fatal("ALTRUFORGE_LIVE_REVIEW_DIFF_FILE is required")
	}
	diff, err := os.ReadFile(diffPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	s, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	const runID = "run_1123456789abcdef0123456789abcdef"
	if _, err := s.Create(ctx, runID, 30*time.Minute); err != nil {
		t.Fatal(err)
	}
	input := testReviewInput(runID)
	input.Workspace = "/implementation-workspace-not-exposed"
	input.Task = "Independently review the MVP-11 pull request diff for correctness, security and acceptance criteria."
	input.Diff = string(diff)
	agent := &Agent{Binary: os.Getenv("ALTRUFORGE_CODEX_BINARY")}
	review, err := (Reviewer{Agent: agent, Store: s, Budget: 20 * time.Minute}).Review(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("independent review blocked=%t summary=%q", review.Blocked, review.Summary)
}

func TestAgentContractFixture(t *testing.T) {
	fixture, err := os.ReadFile(filepath.Join("testdata", "v2-turn.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, line := range bytesLines(fixture) {
		var m rpcMessage
		if json.Unmarshal(line, &m) != nil {
			t.Fatalf("invalid fixture line %d", lines+1)
		}
		lines++
	}
	if lines != 8 {
		t.Fatalf("fixture has %d protocol messages", lines)
	}
	f := newFake()
	cp := &memoryCheckpoints{}
	var events []Event
	session, err := testAgent(f, cp).Run(context.Background(), testRequest(), func(e Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if session.ThreadID != f.thread || cp.session != session || !reflect.DeepEqual(cp.phases, []string{"session"}) {
		t.Fatalf("session/checkpoint mismatch: %#v %#v", session, cp)
	}
	want := []Event{
		{Kind: Message, Text: "safe reply"},
		{Kind: MessageCompleted, Text: "safe reply", ThreadID: "thr_test_01", TurnID: "turn_test_01", ItemID: "item_test_01", Phase: "final_answer"},
		{Kind: Finished},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("unexpected user events: %#v", events)
	}
}

func bytesLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				out = append(out, b[start:i])
			}
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

func TestResumeUsesSafeThreadReference(t *testing.T) {
	f := newFake()
	cp := &memoryCheckpoints{}
	req := testRequest()
	req.Resume = &Session{ThreadID: f.thread}
	if _, err := testAgent(f, cp).Run(context.Background(), req, nil); err != nil {
		t.Fatal(err)
	}
	if !f.resumed {
		t.Fatal("thread/resume was not called")
	}
}

func TestAgentFailsClosedOnProfileOrTerminalFailure(t *testing.T) {
	f := newFake()
	f.profile = ":workspace"
	if _, err := testAgent(f, &memoryCheckpoints{}).Run(context.Background(), testRequest(), nil); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("wrong profile result: %v", err)
	}
	f = newFake()
	f.status = "failed"
	if _, err := testAgent(f, &memoryCheckpoints{}).Run(context.Background(), testRequest(), nil); err == nil {
		t.Fatal("failed turn reported success")
	}
}

func TestAgentFailsClosedOnMalformedCompletionAndProcessDeath(t *testing.T) {
	f := newFake()
	f.holdTurn = true
	f.notes = make(chan rpcMessage, 1)
	f.notes <- rpcMessage{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"wrong","turn":{"id":"turn_test_01","status":"completed"}}`)}
	if _, err := testAgent(f, &memoryCheckpoints{}).Run(context.Background(), testRequest(), nil); err == nil {
		t.Fatal("mismatched completion reported success")
	}
	f = newFake()
	f.holdTurn = true
	f.failed <- io.EOF
	if _, err := testAgent(f, &memoryCheckpoints{}).Run(context.Background(), testRequest(), nil); !errors.Is(err, ErrProcess) {
		t.Fatalf("process death result: %v", err)
	}
}

type nopWriteCloser struct{}

func (nopWriteCloser) Write(p []byte) (int, error) { return len(p), nil }
func (nopWriteCloser) Close() error                { return nil }

type stringReadCloser struct{ *strings.Reader }

func (stringReadCloser) Close() error { return nil }

func TestWireRejectsMalformedAndTruncatedJSONLines(t *testing.T) {
	for _, input := range []string{"{bad}\n", "{\"id\":1"} {
		w := newWire(nopWriteCloser{}, stringReadCloser{strings.NewReader(input)})
		select {
		case err := <-w.failures():
			if err == nil {
				t.Fatal("expected protocol failure")
			}
		case <-time.After(time.Second):
			t.Fatalf("stream parser hung for %q", input)
		}
	}
}

func TestWireCallCancellationUnblocksBlockedWrite(t *testing.T) {
	reader, writer := io.Pipe()
	defer reader.Close()
	w := newWire(writer, stringReadCloser{strings.NewReader("")})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := w.call(ctx, "large-request", map[string]string{"payload": strings.Repeat("x", 256<<10)})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("blocked call returned %v, want deadline exceeded", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("blocked write outlived cancellation: %s", elapsed)
	}
	// Closing the writer must release the in-flight io.Pipe.Write goroutine.
	if err := writer.Close(); err != nil {
		t.Fatalf("close writer after cancellation: %v", err)
	}
}

func TestAgentRejectsUnsupportedVersionBeforeStarting(t *testing.T) {
	for _, version := range []string{"0.172.0", "0.178.0", "unknown", ""} {
		t.Run(version, func(t *testing.T) {
			started := false
			a := &Agent{Checkpoints: &memoryCheckpoints{}, VersionCheck: func(context.Context, string) (string, error) { return version, nil }, StartServer: func(context.Context, string, string) (client, func(), error) { started = true; return nil, nil, nil }}
			if _, err := a.Run(context.Background(), testRequest(), nil); !errors.Is(err, ErrUnsupported) || started {
				t.Fatalf("version gate failed: started=%t err=%v", started, err)
			}
		})
	}
}

func TestExactCodexCompatibilityAllowlist(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    bool
	}{
		{SupportedCLIVersion, true},
		{"0.178.0", false},
		{"0.171", false},
		{"0.171.1", false},
		{"unknown", false},
		{"", false},
	} {
		if got := IsSupportedCLIVersion(tc.version); got != tc.want {
			t.Errorf("IsSupportedCLIVersion(%q) = %t, want %t", tc.version, got, tc.want)
		}
	}
}

func TestErrorClassificationDoesNotLeakProviderText(t *testing.T) {
	for _, tc := range []struct {
		message string
		want    error
	}{
		{"please login", ErrAuthentication},
		{"authentication required", ErrAuthentication},
		{"quota exceeded", ErrQuota},
		{"usage limit reached", ErrQuota},
		{"private payload", nil},
		{"rate window closed", nil},
	} {
		err := classifyError(&rpcError{Code: 401, Message: tc.message, Data: json.RawMessage(`{"secret":"never expose"}`)})
		if tc.want != nil && !errors.Is(err, tc.want) {
			t.Fatalf("%q: %v", tc.message, err)
		}
		if containsSecret(err.Error()) {
			t.Fatalf("provider detail leaked: %v", err)
		}
	}
}
func containsSecret(s string) bool { return s == "private payload" || s == "never expose" }

func TestStoreCheckpointRoundTripContainsOnlySafeReference(t *testing.T) {
	s, err := store.Open(filepath.Join(t.TempDir(), "run.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	id := "run_0123456789abcdef0123456789abcdef"
	if _, err = s.Create(ctx, id, time.Minute); err != nil {
		t.Fatal(err)
	}
	w := StoreCheckpointWriter{Store: s}
	if err = w.Save(ctx, id, Session{ThreadID: "thr_safe_01"}, "session"); err != nil {
		t.Fatal(err)
	}
	run, err := s.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	got, err := SessionFromRun(run)
	if err != nil || got.ThreadID != "thr_safe_01" {
		t.Fatalf("round trip: %#v %v", got, err)
	}
	if string(run.Checkpoint) == "" || containsSecret(string(run.Checkpoint)) {
		t.Fatalf("unexpected checkpoint content: %s", run.Checkpoint)
	}
}

// Set ALTRUFORGE_CODEX_LIVE=1 explicitly to spend one real provider turn.
func TestLiveAppServerSmoke(t *testing.T) {
	if os.Getenv("ALTRUFORGE_CODEX_LIVE") != "1" {
		t.Skip("budgeted live-provider test is opt-in")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("initialize temporary workspace: %v: %s", err, out)
	}
	cp := &memoryCheckpoints{}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	_, err := (&Agent{Checkpoints: cp}).Run(ctx, Request{RunID: "run_0123456789abcdef0123456789abcdef", WorkDir: dir, Prompt: "Reply exactly MVP06_APPSERVER_OK. Do not call tools or inspect files.", Budget: 40 * time.Second}, nil)
	if err != nil {
		t.Fatalf("live app-server smoke failed: %v", err)
	}
}
