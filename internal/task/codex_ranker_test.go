package task

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/agent/codex"
	"github.com/Lephiziel/altruforge/internal/store"
)

func TestRankerCheckpointStoresOpaqueThreadWithoutSessionKey(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	const runID = "run_0123456789abcdef0123456789abcdef"
	if _, err = db.CreateWithLimits(ctx, runID, time.Minute, 1); err != nil {
		t.Fatal(err)
	}
	if err = db.SaveCheckpoint(ctx, runID, json.RawMessage(`{"prepared_data":{}}`), "prepared"); err != nil {
		t.Fatal(err)
	}
	writer := rankCheckpointWriter{Store: db, RunID: runID, EffectID: "codex-rank-test"}
	if err = writer.BeginSession(ctx, runID); err != nil {
		t.Fatal(err)
	}
	if err = writer.Save(ctx, runID, codex.Session{ThreadID: "thr_ranker_1"}, "session"); err != nil {
		t.Fatalf("ranker thread checkpoint rejected by safe store: %v", err)
	}
	run, err := db.Get(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint map[string]json.RawMessage
	if err = json.Unmarshal(run.Checkpoint, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if len(checkpoint["ranker_threads"]) == 0 || len(checkpoint["ranker_sessions"]) != 0 {
		t.Fatalf("unexpected ranker checkpoint shape: %s", run.Checkpoint)
	}
}

func TestRankerPreservesQuotaClassification(t *testing.T) {
	err := preserveRankError(codex.ErrQuota)
	if !errors.Is(err, codex.ErrQuota) {
		t.Fatalf("quota cause lost: %v", err)
	}
	var marked interface{ IsQuotaError() bool }
	if !errors.As(err, &marked) || !marked.IsQuotaError() {
		t.Fatalf("quota marker missing: %v", err)
	}
}

func TestRankerPreservesAuthenticationAndCapabilityClassification(t *testing.T) {
	for _, test := range []struct {
		err  error
		mark func(error) bool
	}{
		{codex.ErrAuthentication, func(err error) bool {
			var marker interface{ IsAuthenticationError() bool }
			return errors.As(err, &marker) && marker.IsAuthenticationError()
		}},
		{codex.ErrUnsupported, func(err error) bool {
			var marker interface{ IsCapabilityError() bool }
			return errors.As(err, &marker) && marker.IsCapabilityError()
		}},
	} {
		if got := preserveRankError(test.err); !test.mark(got) {
			t.Errorf("ranker error %v lost provider classification: %v", test.err, got)
		}
	}
}
