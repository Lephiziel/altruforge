package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const previousRunID = "run_597917d0112e4e98bfb26fca4487396f"
const previousSource = "9bd15d51034169c1deecc9b13a12180432ad90a9"
const previousWorkflow = "https://github.com/Lephiziel/altruforge/actions/runs/50576054760"

type previousRun struct {
	RunID           string         `json:"run_id"`
	Source          string         `json:"source_sha"`
	Workflow        string         `json:"workflow_run"`
	State           string         `json:"state"`
	Attempts        int            `json:"attempts"`
	Elapsed         float64        `json:"elapsed_seconds"`
	Limit           float64        `json:"limit_seconds"`
	RankerPhases    map[string]int `json:"ranker_phases"`
	EffectStates    map[string]int `json:"side_effect_states"`
	FailureReason   string         `json:"failure_reason"`
	RequestedPolicy string         `json:"requested_policy_digest,omitempty"`
}

// inspectPreviousRun reads only the known controller's own failed-run store.
// It neither invokes a provider/forge nor exports checkpoint text or thread IDs.
func inspectPreviousRun(r *report) {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		r.Blockers = append(r.Blockers, "previous controller root unavailable")
		return
	}
	base := filepath.Join(root, "Altruforge")
	data, err := os.ReadFile(filepath.Join(base, "acceptance-receipts", "windows-wsl-live-20261220-03.json"))
	var receipt map[string]string
	if err != nil || json.Unmarshal(data, &receipt) != nil || receipt["source_sha"] != previousSource || receipt["workflow_run"] != previousWorkflow {
		r.Blockers = append(r.Blockers, "previous run receipt identity could not be verified")
		return
	}
	path := filepath.Join(base, "acceptance", "50576054760-1", "controller-state", "altruforge", "runs.sqlite")
	prior, err := readPreviousRun(path)
	if err != nil {
		r.Blockers = append(r.Blockers, "previous failed-run diagnostics could not be read")
		return
	}
	r.Previous = prior
	r.Capabilities["previous_run_read_only_inspection"] = true
}

func readPreviousRun(path string) (*previousRun, error) {
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("expected existing regular controller database")
	}
	u := url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(path), "/"), RawQuery: "mode=ro"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p := &previousRun{RunID: previousRunID, Source: previousSource, Workflow: previousWorkflow,
		RankerPhases: map[string]int{}, EffectStates: map[string]int{}}
	var elapsed, limit int64
	var checkpoint []byte
	err = db.QueryRowContext(ctx, `SELECT state, attempts, elapsed_ns, requested_limit_ns, checkpoint_json FROM runs WHERE id=?`, previousRunID).
		Scan(&p.State, &p.Attempts, &elapsed, &limit, &checkpoint)
	if err != nil || p.State != "failed" {
		return nil, errors.New("previous run is missing or not the expected terminal failure")
	}
	p.Elapsed, p.Limit = time.Duration(elapsed).Seconds(), time.Duration(limit).Seconds()
	var saved struct {
		Threads map[string]struct{ Phase string } `json:"ranker_threads"`
	}
	if json.Unmarshal(checkpoint, &saved) != nil {
		return nil, errors.New("invalid checkpoint")
	}
	for _, thread := range saved.Threads {
		phase := thread.Phase
		switch phase {
		case "session", "interrupt_requested", "interrupted", "complete", "completed":
		default:
			phase = "other"
		}
		p.RankerPhases[phase]++
	}
	rows, err := db.QueryContext(ctx, `SELECT kind, status, payload_json FROM side_effects WHERE run_id=?`, previousRunID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var kind, status string
		var payload []byte
		if err = rows.Scan(&kind, &status, &payload); err != nil {
			rows.Close()
			return nil, err
		}
		if kind == "github_task_lease" {
			var claim struct {
				Policy string `json:"policy_digest"`
			}
			if json.Unmarshal(payload, &claim) == nil && regexp.MustCompile(`^sha256:[a-f0-9]{64}$`).MatchString(claim.Policy) {
				p.RequestedPolicy = claim.Policy
			}
		}
		switch kind {
		case "codex_task_ranking", "github_task_lease", "workspace_prepare":
		default:
			kind = "other"
		}
		switch status {
		case "intent", "observed", "complete":
		default:
			status = "other"
		}
		p.EffectStates[kind+":"+status]++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	var raw []byte
	if err = db.QueryRowContext(ctx, `SELECT data_json FROM events WHERE run_id=? AND type='run.state_changed' ORDER BY sequence DESC LIMIT 1`, previousRunID).Scan(&raw); err != nil {
		return nil, err
	}
	var event struct{ Reason string }
	if json.Unmarshal(raw, &event) == nil && event.Reason == "selection_failed" {
		p.FailureReason = event.Reason
	} else {
		p.FailureReason = "other"
	}
	return p, nil
}
