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

func TestPreviousRunInspectionIsReadOnlyAndExcludesPrivateCheckpointData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Снимок runs.sqlite")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err = db.CreateWithLimits(ctx, previousRunID, 1200*time.Second, 1); err != nil {
		t.Fatal(err)
	}
	for i, state := range []store.State{store.Preflighting, store.Selecting, store.Failed} {
		if _, err = db.Transition(ctx, previousRunID, state, string(rune('a'+i)), "run.state_changed", json.RawMessage(`{"reason":"selection_failed"}`)); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.SaveCheckpoint(ctx, previousRunID, json.RawMessage(`{"ranker_threads":{"private-effect-id":{"thread_id":"private-thread-reference","phase":"interrupt_requested"}},"private_notes":"not-for-publication"}`), "checkpoint"); err != nil {
		t.Fatal(err)
	}
	if err = db.BeginSideEffect(ctx, previousRunID, "private-effect-id", "codex_task_ranking", json.RawMessage(`{"purpose":"task_ranking"}`)); err != nil {
		t.Fatal(err)
	}
	policy := "sha256:" + strings.Repeat("a", 64)
	claim, _ := json.Marshal(map[string]string{"policy_digest": policy})
	if err = db.BeginSideEffect(ctx, previousRunID, "private-claim-id", "github_task_lease", claim); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	p, err := readPreviousRun(path)
	if err != nil {
		t.Fatal(err)
	}
	if p.State != "failed" || p.Limit != 1200 || p.RankerPhases["interrupt_requested"] != 1 ||
		p.EffectStates["codex_task_ranking:intent"] != 1 || p.EffectStates["github_task_lease:intent"] != 1 || p.RequestedPolicy != policy || p.FailureReason != "selection_failed" {
		t.Fatalf("incorrect projected diagnostics: %+v", p)
	}
	encoded, _ := json.Marshal(p)
	for _, private := range []string{"private-effect-id", "private-thread-reference", "not-for-publication"} {
		if strings.Contains(string(encoded), private) {
			t.Fatalf("exported private checkpoint field %q", private)
		}
	}
	after, _ := os.ReadFile(path)
	if sha256.Sum256(before) != sha256.Sum256(after) {
		t.Fatal("read-only diagnostics modified the database")
	}
	missing := filepath.Join(t.TempDir(), "missing.sqlite")
	if _, err = readPreviousRun(missing); err == nil {
		t.Fatal("missing prior store accepted")
	}
	if _, err = os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("diagnostics created a missing database")
	}
}
