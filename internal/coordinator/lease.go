// Package coordinator implements project-authoritative, fenced task leases.
package coordinator

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

const SchemaVersion = "0.1"

var (
	taskIDPattern    = regexp.MustCompile(`^github:[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+#[1-9][0-9]*$`)
	runIDPattern     = regexp.MustCompile(`^run_[0-9a-f]{32}$`)
	leaseIDPattern   = regexp.MustCompile(`^lease_[0-9a-f]{32}$`)
	shaPattern       = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	digestPattern    = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	digestHexPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Holder is identified by GitHub's immutable numeric account ID as well as its login.
type Holder struct {
	GitHubLogin  string `json:"github_login"`
	GitHubUserID int64  `json:"github_user_id"`
}

// Lease is a grant issued by the coordinator, never by a local client clock.
type Lease struct {
	SchemaVersion string           `json:"schema_version"`
	LeaseID       string           `json:"lease_id"`
	TaskID        string           `json:"task_id"`
	RunID         string           `json:"run_id"`
	Holder        Holder           `json:"holder"`
	Generation    uint64           `json:"generation"`
	IssuedAt      time.Time        `json:"issued_at"`
	ExpiresAt     time.Time        `json:"expires_at"`
	BaseSHA       string           `json:"base_sha"`
	BaseRef       string           `json:"base_ref"`
	PolicyDigest  string           `json:"policy_digest"`
	StateCommit   string           `json:"state_commit"`
	Recovery      *RecoveryBinding `json:"recovery,omitempty"`
}

// RecoveryBinding restricts a fresh generation to publication of one already
// verified result. It never authorizes selection, implementation, or review.
type RecoveryBinding struct {
	PreviousLeaseID    string `json:"previous_lease_id"`
	PreviousGeneration uint64 `json:"previous_generation"`
	ResultCommit       string `json:"result_commit"`
	ResultTreeDigest   string `json:"result_tree_digest"`
	TaskFingerprint    string `json:"task_fingerprint"`
}

// Request carries identity supplied by the trusted event handler. RequestID must
// remain stable when a caller retries the same logical operation.
type Request struct {
	RequestID         string `json:"request_id"`
	Action            string `json:"action"`
	TaskID            string `json:"task_id"`
	RunID             string `json:"run_id,omitempty"`
	Holder            Holder `json:"holder"`
	BaseSHA           string `json:"base_sha,omitempty"`
	BaseRef           string `json:"base_ref,omitempty"`
	Policy            string `json:"policy_digest,omitempty"`
	LeaseID           string `json:"lease_id,omitempty"`
	Generation        uint64 `json:"generation,omitempty"`
	DurationSeconds   int64  `json:"duration_seconds,omitempty"`
	PullRequestNumber int    `json:"pull_request_number,omitempty"`
	ResultCommit      string `json:"result_commit,omitempty"`
	ResultTreeDigest  string `json:"result_tree_digest,omitempty"`
	TaskFingerprint   string `json:"task_fingerprint,omitempty"`
}

// PublicationRecoveryLeaseSeconds bounds renewed authority for human review.
// It is deliberately separate from, and never changes, the run execution limit.
const PublicationRecoveryLeaseSeconds int64 = 600

type Limits struct {
	MaxActiveLeases     int `json:"max_active_leases"`
	MaxOpenPullRequests int `json:"max_open_pull_requests"`
}

// Result is persisted with the request identity so ambiguous retries cannot
// accidentally grant another generation.
type Result struct {
	Lease             *Lease `json:"lease,omitempty"`
	Released          bool   `json:"released,omitempty"`
	PullRequestNumber int    `json:"pull_request_number,omitempty"`
}

type RequestRecord struct {
	Fingerprint string   `json:"fingerprint"`
	Result      Result   `json:"result"`
	Request     *Request `json:"request,omitempty"`
}

type PullRequest struct {
	Number       int    `json:"number"`
	TaskID       string `json:"task_id"`
	RunID        string `json:"run_id"`
	LeaseID      string `json:"lease_id"`
	Generation   uint64 `json:"generation"`
	HolderUserID int64  `json:"holder_github_user_id"`
	BaseSHA      string `json:"base_sha"`
	BaseRef      string `json:"base_ref"`
	PolicyDigest string `json:"policy_digest"`
	ResultCommit string `json:"result_commit"`
}

type ClosedPullRequest struct {
	TaskID  string `json:"task_id"`
	RunID   string `json:"run_id"`
	LeaseID string `json:"lease_id"`
}

type State struct {
	SchemaVersion      string                    `json:"schema_version"`
	Generation         map[string]uint64         `json:"generation"`
	Leases             map[string]Lease          `json:"leases"`
	Requests           map[string]RequestRecord  `json:"requests"`
	Revoked            map[int64]bool            `json:"revoked"`
	Reservations       map[string]Lease          `json:"reservations"`
	Published          map[int]PullRequest       `json:"published"`
	ClosedPullRequests map[int]ClosedPullRequest `json:"closed_pull_requests"`
}

func emptyState() State {
	return State{SchemaVersion: SchemaVersion, Generation: map[string]uint64{}, Leases: map[string]Lease{}, Requests: map[string]RequestRecord{}, Revoked: map[int64]bool{}, Reservations: map[string]Lease{}, Published: map[int]PullRequest{}, ClosedPullRequests: map[int]ClosedPullRequest{}}
}

// EmptyState returns an initialized coordinator state for an opted-in
// repository whose coordinator branch has not yet been created.
func EmptyState() State { return emptyState() }

func fingerprint(r Request) string {
	// Keep the pre-recovery encoding byte-for-byte stable so existing
	// coordinator journals continue to validate and replay after an upgrade.
	value := r.RequestID + "\x00" + r.Action + "\x00" + r.TaskID + "\x00" + r.RunID + "\x00" + r.Holder.GitHubLogin + "\x00" + fmt.Sprint(r.Holder.GitHubUserID) + "\x00" + r.BaseSHA + "\x00" + r.BaseRef + "\x00" + r.Policy + "\x00" + r.LeaseID + "\x00" + fmt.Sprint(r.Generation) + "\x00" + fmt.Sprint(r.DurationSeconds) + "\x00" + fmt.Sprint(r.PullRequestNumber) + "\x00" + r.ResultCommit
	if r.Action == "recover" {
		value += "\x00" + r.ResultTreeDigest + "\x00" + r.TaskFingerprint
	}
	b := []byte(value)
	return fingerprintValue(string(b))
}

func fingerprintValue(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// TaskFingerprint binds recovery to the exact selected issue title and body.
func TaskFingerprint(title, body string) string {
	return fingerprintValue(title + "\x00" + body)
}

func (s State) validate() error {
	if s.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported coordinator state schema %q", s.SchemaVersion)
	}
	if s.Generation == nil || s.Leases == nil || s.Requests == nil || s.Revoked == nil || s.Reservations == nil || s.Published == nil || s.ClosedPullRequests == nil {
		return errors.New("coordinator state is missing a required map")
	}
	for task, lease := range s.Leases {
		duration := lease.ExpiresAt.Sub(lease.IssuedAt)
		if !taskIDPattern.MatchString(task) || lease.TaskID != task || lease.SchemaVersion != SchemaVersion || lease.LeaseID == "" || !runIDPattern.MatchString(lease.RunID) || lease.Generation == 0 || s.Generation[task] < lease.Generation || lease.Holder.GitHubUserID < 1 || lease.Holder.GitHubLogin == "" || !shaPattern.MatchString(lease.BaseSHA) || !validBaseRef(lease.BaseRef) || !digestPattern.MatchString(lease.PolicyDigest) || !shaPattern.MatchString(lease.StateCommit) || duration < time.Minute || duration > 24*time.Hour {
			return fmt.Errorf("invalid active lease state for %q", task)
		}
		if err := validateRecoveryLease(lease); err != nil {
			return fmt.Errorf("invalid active lease state for %q: %w", task, err)
		}
		reservation, ok := s.Reservations[task]
		if !ok || !sameLease(reservation, lease) {
			return fmt.Errorf("active lease %q has no matching capacity reservation", task)
		}
	}
	for task, lease := range s.Reservations {
		duration := lease.ExpiresAt.Sub(lease.IssuedAt)
		if !taskIDPattern.MatchString(task) || lease.TaskID != task || lease.SchemaVersion != SchemaVersion || lease.LeaseID == "" || !runIDPattern.MatchString(lease.RunID) || lease.Generation == 0 || s.Generation[task] < lease.Generation || lease.Holder.GitHubUserID < 1 || lease.Holder.GitHubLogin == "" || !shaPattern.MatchString(lease.BaseSHA) || !validBaseRef(lease.BaseRef) || !digestPattern.MatchString(lease.PolicyDigest) || !shaPattern.MatchString(lease.StateCommit) || duration < time.Minute || duration > 24*time.Hour {
			return fmt.Errorf("invalid capacity reservation for %q", task)
		}
		if err := validateRecoveryLease(lease); err != nil {
			return fmt.Errorf("invalid capacity reservation for %q: %w", task, err)
		}
		if active, ok := s.Leases[task]; !ok || !sameLease(active, lease) {
			return fmt.Errorf("capacity reservation %q has no matching active lease record", task)
		}
	}
	for number, pr := range s.Published {
		if number < 1 || pr.Number != number || !taskIDPattern.MatchString(pr.TaskID) || !runIDPattern.MatchString(pr.RunID) || pr.LeaseID == "" || pr.Generation == 0 || pr.HolderUserID < 1 || !shaPattern.MatchString(pr.BaseSHA) || !validBaseRef(pr.BaseRef) || !digestPattern.MatchString(pr.PolicyDigest) || !shaPattern.MatchString(pr.ResultCommit) {
			return fmt.Errorf("invalid tracked pull request %d", number)
		}
	}
	for number, closed := range s.ClosedPullRequests {
		reservation, exists := s.Reservations[closed.TaskID]
		if number < 1 || !taskIDPattern.MatchString(closed.TaskID) || !runIDPattern.MatchString(closed.RunID) || closed.LeaseID == "" || !exists || reservation.RunID != closed.RunID || reservation.LeaseID != closed.LeaseID {
			return fmt.Errorf("invalid closed pull-request tombstone %d", number)
		}
		if _, exists := s.Published[number]; exists {
			return fmt.Errorf("pull request %d is both open and closed", number)
		}
	}
	for task, generation := range s.Generation {
		if !taskIDPattern.MatchString(task) || generation == 0 {
			return fmt.Errorf("invalid generation entry for %q", task)
		}
	}
	for userID := range s.Revoked {
		if userID < 1 {
			return errors.New("invalid revoked GitHub user ID")
		}
	}
	for requestID, record := range s.Requests {
		if strings.TrimSpace(requestID) == "" || len(requestID) > 200 || !digestHexPattern.MatchString(record.Fingerprint) || record.Result.Lease == nil && !record.Result.Released || record.Result.Lease != nil && record.Result.Released || record.Result.PullRequestNumber < 0 {
			return fmt.Errorf("invalid idempotency record %q", requestID)
		}
		if lease := record.Result.Lease; lease != nil {
			duration := lease.ExpiresAt.Sub(lease.IssuedAt)
			if !taskIDPattern.MatchString(lease.TaskID) || lease.SchemaVersion != SchemaVersion || lease.LeaseID == "" || !runIDPattern.MatchString(lease.RunID) || lease.Generation == 0 || s.Generation[lease.TaskID] < lease.Generation || lease.Holder.GitHubUserID < 1 || lease.Holder.GitHubLogin == "" || !shaPattern.MatchString(lease.BaseSHA) || !validBaseRef(lease.BaseRef) || !digestPattern.MatchString(lease.PolicyDigest) || !shaPattern.MatchString(lease.StateCommit) || duration < time.Minute || duration > 24*time.Hour {
				return fmt.Errorf("invalid lease result in idempotency record %q", requestID)
			}
			if err := validateRecoveryLease(*lease); err != nil {
				return fmt.Errorf("invalid recovered lease in idempotency record %q: %w", requestID, err)
			}
		}
		if record.Request != nil {
			if err := validateRequest(*record.Request); err != nil || record.Request.RequestID != requestID || fingerprint(*record.Request) != record.Fingerprint {
				return fmt.Errorf("invalid request payload in idempotency record %q", requestID)
			}
		}
	}
	return nil
}

func sameLease(a, b Lease) bool {
	if a.SchemaVersion != b.SchemaVersion || a.LeaseID != b.LeaseID || a.TaskID != b.TaskID ||
		a.RunID != b.RunID || a.Holder != b.Holder || a.Generation != b.Generation ||
		!a.IssuedAt.Equal(b.IssuedAt) || !a.ExpiresAt.Equal(b.ExpiresAt) ||
		a.BaseSHA != b.BaseSHA || a.BaseRef != b.BaseRef ||
		a.PolicyDigest != b.PolicyDigest || a.StateCommit != b.StateCommit {
		return false
	}
	if a.Recovery == nil || b.Recovery == nil {
		return a.Recovery == nil && b.Recovery == nil
	}
	return *a.Recovery == *b.Recovery
}

func validateRecoveryLease(lease Lease) error {
	r := lease.Recovery
	if r == nil {
		return nil
	}
	if r.PreviousLeaseID == "" || r.PreviousGeneration == 0 ||
		r.PreviousGeneration+1 != lease.Generation || !shaPattern.MatchString(r.ResultCommit) ||
		!digestPattern.MatchString(r.ResultTreeDigest) || !digestHexPattern.MatchString(r.TaskFingerprint) {
		return errors.New("recovery binding does not fence the prior generation and exact result")
	}
	return nil
}

// Validate checks a decoded coordinator state without normalizing incomplete
// or malformed authoritative data.
func (s State) Validate() error { return s.validate() }

func validateRequest(r Request) error {
	if strings.TrimSpace(r.RequestID) == "" || len(r.RequestID) > 200 {
		return errors.New("request_id must be 1-200 characters")
	}
	if !taskIDPattern.MatchString(r.TaskID) {
		return errors.New("invalid task_id")
	}
	if r.Action != "recover" && (r.ResultTreeDigest != "" || r.TaskFingerprint != "") {
		return errors.New("recovery candidate fields are only valid on recover requests")
	}
	switch r.Action {
	case "claim":
		if !runIDPattern.MatchString(r.RunID) || !shaPattern.MatchString(r.BaseSHA) || !validBaseRef(r.BaseRef) || !digestPattern.MatchString(r.Policy) {
			return errors.New("claim requires a valid run_id, base_sha, and policy_digest")
		}
		if r.Holder.GitHubUserID < 1 || strings.TrimSpace(r.Holder.GitHubLogin) == "" {
			return errors.New("claim requires an authenticated GitHub holder")
		}
		if r.DurationSeconds < 60 || r.DurationSeconds > 86400 {
			return errors.New("lease duration must be between 60 and 86400 seconds")
		}
	case "renew":
		if r.LeaseID == "" || r.Generation == 0 || r.Holder.GitHubUserID < 1 || r.DurationSeconds < 60 || r.DurationSeconds > 86400 {
			return errors.New("renew requires lease identity, authenticated holder, and valid duration")
		}
	case "release":
		if r.LeaseID == "" || r.Generation == 0 || r.Holder.GitHubUserID < 1 {
			return errors.New("release requires lease identity and authenticated holder")
		}
	case "publish":
		if r.LeaseID == "" || r.Generation == 0 || r.Holder.GitHubUserID < 1 || r.PullRequestNumber < 1 || !shaPattern.MatchString(r.BaseSHA) || !validBaseRef(r.BaseRef) || !digestPattern.MatchString(r.Policy) || !shaPattern.MatchString(r.ResultCommit) {
			return errors.New("publish requires lease identity, verified result metadata, and a pull request number")
		}
	case "recover":
		if !runIDPattern.MatchString(r.RunID) || r.LeaseID == "" || r.Generation == 0 ||
			r.Holder.GitHubUserID < 1 || strings.TrimSpace(r.Holder.GitHubLogin) == "" ||
			!shaPattern.MatchString(r.BaseSHA) || !validBaseRef(r.BaseRef) ||
			!digestPattern.MatchString(r.Policy) || !shaPattern.MatchString(r.ResultCommit) ||
			!digestPattern.MatchString(r.ResultTreeDigest) || !digestHexPattern.MatchString(r.TaskFingerprint) ||
			r.DurationSeconds < 60 || r.DurationSeconds > PublicationRecoveryLeaseSeconds {
			return errors.New("recover requires the expired lease, exact result, task fingerprint, and bounded authority window")
		}
	default:
		return fmt.Errorf("unsupported coordinator action %q", r.Action)
	}
	return nil
}

func validBaseRef(ref string) bool {
	if ref == "" || strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") || strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.Contains(ref, "@{") || strings.HasSuffix(ref, ".") || strings.HasSuffix(ref, ".lock") {
		return false
	}
	return !strings.ContainsAny(ref, " ~^:?*[\\\x00")
}

func leaseID(requestID string) string {
	sum := sha256.Sum256([]byte(requestID))
	return "lease_" + hex.EncodeToString(sum[:16])
}
