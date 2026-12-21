package main

import (
 "bytes"
 "context"
 "crypto/sha256"
 "database/sql"
 "encoding/hex"
 "encoding/json"
 "errors"
 "io"
 "net/url"
 "os"
 "path/filepath"
 "regexp"
 "strings"
 "time"
 "unicode/utf8"
)

const verificationFailureRunID = "run_b9847328f7db437587cf3c2759d904ac"
const verificationFailureSource = "4bfdbe0d649d084b7b0b81a1bb6198cc3b2035d9"
const verificationFailureWorkflow = "https://github.com/Lephiziel/altruforge/actions/runs/50580709030"
const verificationReadmeBase = "# Altruforge MVP-12 publication integration fixture\n\nThis public repository is a dedicated test target for Draft PR publication and idempotent reconciliation. Only README.md is an allowed change path.\n"

type verificationCheckProjection struct {
 ID string `json:"id"`
 Required bool `json:"required"`
 ExitCode *int `json:"exit_code"`
 TimedOut bool `json:"timed_out"`
 Passed bool `json:"passed"`
}

type readmeProjection struct {
 Available bool `json:"available"`
 Bytes int `json:"bytes"`
 SHA256 string `json:"sha256,omitempty"`
 ValidUTF8 bool `json:"valid_utf8"`
 UTF8BOM bool `json:"utf8_bom"`
 MarkerLines int `json:"marker_lines"`
 OriginalPrefix bool `json:"original_prefix_preserved"`
 NormalizedOriginalPrefix bool `json:"lf_normalized_original_prefix_preserved"`
 ExpectedAppend bool `json:"lf_normalized_expected_append"`
}

type verificationFailureProjection struct {
 RunID string `json:"run_id"`
 Source string `json:"source_sha"`
 Workflow string `json:"workflow_run"`
 State string `json:"state"`
 Attempts int `json:"attempts"`
 Elapsed float64 `json:"elapsed_seconds"`
 Limit float64 `json:"limit_seconds"`
 FailureReason string `json:"failure_reason"`
 ResultRecorded bool `json:"verification_result_recorded"`
 Passed bool `json:"verification_passed"`
 Reason string `json:"verification_reason"`
 CandidateSHA string `json:"candidate_sha,omitempty"`
 ChangedPathCount int `json:"changed_path_count"`
 OnlyReadme bool `json:"changed_paths_only_readme"`
 Checks []verificationCheckProjection `json:"checks"`
 ReviewBlocked bool `json:"review_blocked"`
 ReviewEvidence bool `json:"review_evidence_present"`
 ReviewSummary string `json:"review_summary,omitempty"`
 ReviewPhase string `json:"review_phase"`
 Readme readmeProjection `json:"readme"`
}

func inspectVerificationFailure(r *report) {
 root := os.Getenv("LOCALAPPDATA")
 if !filepath.IsAbs(root) {
  r.Blockers = append(r.Blockers, "failed verification controller root unavailable")
  return
 }
 base := filepath.Join(root, "Altruforge")
 data, err := os.ReadFile(filepath.Join(base, "acceptance-receipts", "windows-wsl-live-20261220-05.json"))
 var receipt map[string]string
 if err != nil || json.Unmarshal(data, &receipt) != nil || receipt["source_sha"] != verificationFailureSource || receipt["workflow_run"] != verificationFailureWorkflow {
  r.Blockers = append(r.Blockers, "failed verification receipt identity could not be verified")
  return
 }
 controller := filepath.Join(base, "acceptance", "50580709030-1", "controller-state", "altruforge")
 p, err := readVerificationFailure(filepath.Join(controller, "runs.sqlite"),
  filepath.Join(controller, "workspaces", verificationFailureRunID))
 if err != nil {
  r.Blockers = append(r.Blockers, "failed verification diagnostics could not be read")
  return
 }
 r.VerificationFailure = p
 r.Capabilities["failed_verification_read_only_inspection"] = true
}

// projectCurrentFailedRun exposes only the allowlisted verification projection
// for the run that just failed. It never writes to the store or exports raw
// checkpoint, provider conversation, account, or workspace content.
func projectCurrentFailedRun(r *report, private string) {
 if r == nil || r.State != "failed" ||
  !regexp.MustCompile(`^run_[a-f0-9]{32}$`).MatchString(r.RunID) ||
  !filepath.IsAbs(private) {
  return
 }
 controller := filepath.Join(private, "controller-state", "altruforge")
 p, err := readVerificationFailureFor(
  filepath.Join(controller, "runs.sqlite"),
  filepath.Join(controller, "workspaces", r.RunID),
  r.RunID, r.Source, r.URL,
 )
 if err != nil {
  return
 }
 r.VerificationFailure = p
 r.Capabilities["failed_verification_read_only_inspection"] = true
}

func readVerificationFailure(path, workspace string) (*verificationFailureProjection, error) {
 return readVerificationFailureFor(path, workspace, verificationFailureRunID, verificationFailureSource, verificationFailureWorkflow)
}

func readVerificationFailureFor(path, workspace, runID, source, workflow string) (*verificationFailureProjection, error) {
 if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
  return nil, errors.New("expected existing regular controller database")
 }
 u := url.URL{Scheme:"file", Path:"/"+strings.TrimPrefix(filepath.ToSlash(path), "/"), RawQuery:"mode=ro"}
 db, err := sql.Open("sqlite", u.String())
 if err != nil { return nil, err }
 defer db.Close()
 ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
 defer cancel()
 p := &verificationFailureProjection{RunID: runID, Source: source, Workflow: workflow, Checks: []verificationCheckProjection{}}
 var elapsed, limit int64
 var raw []byte
 err = db.QueryRowContext(ctx, `SELECT state, attempts, elapsed_ns, requested_limit_ns, checkpoint_json FROM runs WHERE id=? AND length(checkpoint_json)<=1048576`, runID).
  Scan(&p.State, &p.Attempts, &elapsed, &limit, &raw)
 if err != nil || p.State != "failed" || p.Attempts != 1 {
  return nil, errors.New("expected exact terminal one-attempt verification failure")
 }
 p.Elapsed, p.Limit = time.Duration(elapsed).Seconds(), time.Duration(limit).Seconds()
 var saved struct {
  Result *struct {
   Passed bool `json:"passed"`
   Data struct {
    Passed bool `json:"passed"`
    Reason string `json:"reason"`
    CandidateSHA string `json:"candidate_sha"`
    Paths []string `json:"changed_paths"`
    Checks []verificationCheckProjection `json:"checks"`
    Review struct { Blocked bool; Summary string } `json:"review"`
   } `json:"data"`
  } `json:"verification_result"`
  ReviewPhase string `json:"review_checkpoint_state"`
 }
 if json.Unmarshal(raw, &saved) != nil { return nil, errors.New("invalid failed checkpoint") }
 if saved.Result != nil {
  v := saved.Result.Data
  p.ResultRecorded, p.Passed = true, saved.Result.Passed && v.Passed
  p.Reason = projectedVerificationReason(v.Reason)
  if regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(v.CandidateSHA) { p.CandidateSHA = v.CandidateSHA }
  p.ChangedPathCount, p.OnlyReadme = len(v.Paths), len(v.Paths)==1 && v.Paths[0]=="README.md"
  for _, check := range v.Checks {
   if check.ID != "fixture-check" { check.ID = "other" }
   p.Checks = append(p.Checks, check)
  }
  p.ReviewBlocked, p.ReviewEvidence = v.Review.Blocked, strings.TrimSpace(v.Review.Summary)!=""
  if len(v.Review.Summary)<=4096 {
   p.ReviewSummary = redact(v.Review.Summary)
   p.ReviewSummary = regexp.MustCompile(`(?i)(?:thr_|thread_|turn_)[a-z0-9_-]+|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`).ReplaceAllString(p.ReviewSummary,"[PROVIDER_REFERENCE]")
  }
 }
 switch saved.ReviewPhase {
 case "", "session", "interrupt_requested", "interrupted":
  p.ReviewPhase = saved.ReviewPhase
 default:
  p.ReviewPhase = "other"
 }
 var eventRaw []byte
 if err = db.QueryRowContext(ctx, `SELECT data_json FROM events WHERE run_id=? AND type='run.state_changed' ORDER BY sequence DESC LIMIT 1`, runID).Scan(&eventRaw); err != nil { return nil, err }
 var event struct{ Reason string }
 if json.Unmarshal(eventRaw, &event) == nil && (event.Reason=="verification_failed" || event.Reason=="verification_checkpoint_failed") {
  p.FailureReason = event.Reason
 } else { p.FailureReason = "other" }
 p.Readme = projectReadme(workspace)
 return p, nil
}

func projectedVerificationReason(reason string) string {
 switch reason {
 case "": return "no_reason_recorded"
 case "changed path violates pinned policy or modifies verifier configuration": return "scope_violation"
 case "check modified the source snapshot": return "source_changed_during_check"
 case "required check failed or lacked evidence": return "required_check_failed"
 case "workspace changed after checks": return "workspace_changed_after_checks"
 case "independent review blocked": return "independent_review_blocked"
 case "independent review returned no evidence": return "review_no_evidence"
 default: return "unclassified_reason"
 }
}

func projectReadme(workspace string) readmeProjection {
 p := readmeProjection{}
 info, err := os.Lstat(workspace)
 if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return p }
 info, err = os.Lstat(filepath.Join(workspace, "README.md"))
 if err != nil || !info.Mode().IsRegular() { return p }
 root, err := os.OpenRoot(workspace)
 if err != nil { return p }
 defer root.Close()
 f, err := root.Open("README.md")
 if err != nil { return p }
 defer f.Close()
 data, err := io.ReadAll(io.LimitReader(f, (64<<10)+1))
 if err != nil || len(data)>64<<10 { return p }
 digest := sha256.Sum256(data)
 p.Available, p.Bytes, p.SHA256 = true, len(data), hex.EncodeToString(digest[:])
 p.ValidUTF8, p.UTF8BOM = utf8.Valid(data), bytes.HasPrefix(data, []byte{0xef,0xbb,0xbf})
 for _, line := range strings.Split(string(data), "\n") {
  if strings.TrimSuffix(line,"\r")==fixtureMarker { p.MarkerLines++ }
 }
 p.OriginalPrefix = bytes.HasPrefix(data, []byte(verificationReadmeBase))
 normalized := strings.ReplaceAll(string(data), "\r\n", "\n")
 p.NormalizedOriginalPrefix = strings.HasPrefix(normalized, verificationReadmeBase)
 p.ExpectedAppend = normalized==verificationReadmeBase+fixtureMarker+"\n" || normalized==verificationReadmeBase+"\n"+fixtureMarker+"\n"
 return p
}
