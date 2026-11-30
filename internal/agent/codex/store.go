package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/google/uuid"
)

type RunStore interface {
	Get(context.Context, string) (store.Run, error)
	SaveCheckpoint(context.Context, string, json.RawMessage, string) error
	BeginSideEffect(context.Context, string, string, string, json.RawMessage) error
	SetSideEffectStatus(context.Context, string, string, string) error
	SideEffects(context.Context, string) ([]store.SideEffect, error)
}

// StoreCheckpointWriter stores only an opaque Codex thread reference and a
// lifecycle marker. Credentials and provider session payloads are never read.
type StoreCheckpointWriter struct{ Store RunStore }

func (w StoreCheckpointWriter) BeginSession(ctx context.Context, runID string) error {
	if w.Store == nil {
		return errors.New("run store is required")
	}
	effects, err := w.Store.SideEffects(ctx, runID)
	if err != nil {
		return err
	}
	for _, effect := range effects {
		if effect.ID == "codex-thread-start" && effect.Status != "complete" {
			return errors.New("Codex thread start has an unresolved prior intent; reconcile before retry")
		}
		if effect.ID == "codex-thread-start" && effect.Status == "complete" {
			return errors.New("Codex thread was already started for this run; resume its checkpoint")
		}
	}
	return w.Store.BeginSideEffect(ctx, runID, "codex-thread-start", "codex_thread_start", json.RawMessage(`{}`))
}

func (w StoreCheckpointWriter) CompleteSession(ctx context.Context, runID string) error {
	if w.Store == nil {
		return errors.New("run store is required")
	}
	if err := w.Store.SetSideEffectStatus(ctx, runID, "codex-thread-start", "observed"); err != nil {
		return err
	}
	return w.Store.SetSideEffectStatus(ctx, runID, "codex-thread-start", "complete")
}

func (w StoreCheckpointWriter) Save(ctx context.Context, runID string, session Session, phase string) error {
	if w.Store == nil || runID == "" || !threadIDPattern.MatchString(session.ThreadID) {
		return errors.New("invalid Codex checkpoint request")
	}
	run, err := w.Store.Get(ctx, runID)
	if err != nil {
		return fmt.Errorf("load run checkpoint: %w", err)
	}
	data := map[string]json.RawMessage{}
	if len(run.Checkpoint) != 0 && string(run.Checkpoint) != "null" {
		if err = json.Unmarshal(run.Checkpoint, &data); err != nil {
			return errors.New("existing run checkpoint is not a JSON object")
		}
	}
	thread, _ := json.Marshal(session.ThreadID)
	state, _ := json.Marshal(phase)
	data["codex_thread_id"] = thread
	data["codex_checkpoint_state"] = state
	checkpoint, err := json.Marshal(data)
	if err != nil {
		return errors.New("encode Codex checkpoint")
	}
	return w.Store.SaveCheckpoint(ctx, runID, checkpoint, "codex-"+uuid.NewString())
}

func SessionFromRun(run store.Run) (Session, error) {
	var checkpoint map[string]json.RawMessage
	if err := json.Unmarshal(run.Checkpoint, &checkpoint); err != nil {
		return Session{}, errors.New("run has no valid Codex checkpoint")
	}
	var id string
	if json.Unmarshal(checkpoint["codex_thread_id"], &id) != nil || !threadIDPattern.MatchString(id) {
		return Session{}, errors.New("run has no valid Codex thread reference")
	}
	return Session{ThreadID: id}, nil
}
