package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
)

func TestCurrentFailedRunProjectionIsAllowlistedAndReadOnly(t *testing.T) {
	root := t.TempDir()
	const runID = "run_c9847328f7db437587cf3c2759d904ac"
	const source = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const workflow = "https://github.com/Lephiziel/altruforge/actions/runs/60000000000"
	controller := filepath.Join(root, "controller-state", "altruforge")
	workspace := filepath.Join(controller, "workspaces", runID)
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(controller, "runs.sqlite")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := db.CreateWithLimits(ctx, runID, 900*time.Second, 1); err != nil {
		t.Fatal(err)
	}
	states := []store.State{store.Preflighting, store.Selecting, store.Claiming, store.Preparing, store.Implementing, store.Verifying, store.Failed}
	for i, state := range states {
		if _, err := db.Transition(ctx, runID, state, string(rune('a'+i)), "run.state_changed", json.RawMessage(`{"reason":"verification_failed"}`)); err != nil {
			t.Fatal(err)
		}
	}
	checkpoint := json.RawMessage(`{"verification_result":{"passed":false,"data":{"passed":false,"reason":"independent review blocked","candidate_sha":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","changed_paths":["README.md"],"checks":[{"id":"fixture-check","required":true,"exit_code":0,"timed_out":false,"passed":true}],"review":{"blocked":true,"summary":"Later Draft PR identity remains pending. ghp_syntheticcredential thr_private123"}}},"review_checkpoint_state":"session","review_thread_id":"private-thread-reference","private_notes":"private-notes"}`)
	if err := db.SaveCheckpoint(ctx, runID, checkpoint, "checkpoint"); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte(verificationReadmeBase+fixtureMarker+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	r := &report{RunID: runID, Source: source, URL: workflow, State: "failed", Capabilities: map[string]bool{}}
	projectCurrentFailedRun(r, root)
	p := r.VerificationFailure
	if p == nil || p.RunID != runID || p.Source != source || p.Workflow != workflow ||
		p.Reason != "independent_review_blocked" || !p.ReviewBlocked || !p.Readme.ExpectedAppend ||
		!r.Capabilities["failed_verification_read_only_inspection"] {
		t.Fatalf("current failed run was not projected safely: %+v", r)
	}
	encoded, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"ghp_syntheticcredential", "thr_private123", "private-thread-reference", "private-notes"} {
		if strings.Contains(string(encoded), private) {
			t.Fatalf("private checkpoint data exported: %q", private)
		}
	}
	after, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("current failed-run inspection modified controller state")
	}
}

func TestCurrentFailedRunProjectionIgnoresNonFailedOrInvalidIdentity(t *testing.T) {
	for _, r := range []*report{
		{RunID: "run_c9847328f7db437587cf3c2759d904ac", State: "awaiting_review", Capabilities: map[string]bool{}},
		{RunID: "../runs.sqlite", State: "failed", Capabilities: map[string]bool{}},
	} {
		projectCurrentFailedRun(r, t.TempDir())
		if r.VerificationFailure != nil {
			t.Fatalf("unexpected projection for state/id: %+v", r)
		}
	}
}
