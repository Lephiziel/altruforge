package task

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
)

type rewriteTransport struct {
	target *url.URL
	next   http.RoundTripper
}

func (t rewriteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	parsed := *req.URL
	parsed.Scheme, parsed.Host = t.target.Scheme, t.target.Host
	copy.URL = &parsed
	return t.next.RoundTrip(copy)
}

func TestGitHubCommentClaimerUsesContributorProtocolAndReconcilesGrant(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	taskID := "github:owner/repo#17"
	lease := coordinator.Lease{
		SchemaVersion: coordinator.SchemaVersion,
		LeaseID:       "lease_0123456789abcdef0123456789abcdef",
		TaskID:        taskID,
		RunID:         "run_0123456789abcdef0123456789abcdef",
		Holder:        coordinator.Holder{GitHubLogin: "alice", GitHubUserID: 123},
		Generation:    1, IssuedAt: now, ExpiresAt: now.Add(15 * time.Minute),
		BaseSHA: strings.Repeat("a", 40), BaseRef: "main",
		PolicyDigest: "sha256:" + strings.Repeat("b", 64),
		StateCommit:  strings.Repeat("c", 40),
	}
	state := coordinator.EmptyState()
	state.Generation[taskID] = 1
	state.Leases[taskID], state.Reservations[taskID] = lease, lease
	stateBytes, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	commitSHA, treeSHA := strings.Repeat("d", 40), strings.Repeat("e", 40)
	var mu sync.Mutex
	comments := []map[string]any{}
	created := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Date", now.Format(http.TimeFormat))
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/17/comments":
			mu.Lock()
			defer mu.Unlock()
			_ = json.NewEncoder(w).Encode(comments)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/17/comments":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("malformed issue comment payload")
			}
			if body["body"] != "/altruforge claim "+lease.RunID+" 900" {
				t.Errorf("unexpected coordinator command: %q", body["body"])
			}
			mu.Lock()
			created++
			comments = append(comments, map[string]any{
				"body": body["body"], "user": map[string]any{"id": 123},
			})
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/git/ref/heads/altruforge/leases"):
			_ = json.NewEncoder(w).Encode(map[string]any{"object": map[string]string{"sha": commitSHA}})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/git/commits/"+commitSHA:
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": map[string]string{"sha": treeSHA}})
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/contents/.altruforge/lease-state.json":
			_ = json.NewEncoder(w).Encode(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString(stateBytes)})
		default:
			t.Errorf("unexpected API request: %s %s", r.Method, r.URL.String())
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: rewriteTransport{target: target, next: http.DefaultTransport}}
	backend := &coordinator.GitHubBackend{Owner: "owner", Repository: "repo", Client: client}
	claimer := GitHubCommentClaimer{Repository: "owner/repo", Client: client, Backend: backend, PollEvery: time.Millisecond, WaitLimit: time.Second}
	request := coordinator.Request{
		RequestID: "task-claim-test", Action: "claim", TaskID: taskID, RunID: lease.RunID,
		Holder: lease.Holder, BaseSHA: lease.BaseSHA, BaseRef: lease.BaseRef,
		Policy: lease.PolicyDigest, DurationSeconds: 900,
	}
	got, err := claimer.Claim(context.Background(), request)
	if err != nil || got == nil || *got != lease {
		t.Fatalf("Claim() = %+v, %v; want authoritative lease", got, err)
	}
	// Replaying a lost response must reconcile the existing user's command,
	// rather than add another comment or perform a direct state-branch write.
	got, err = claimer.Claim(context.Background(), request)
	if err != nil || got == nil || *got != lease {
		t.Fatalf("replayed Claim() = %+v, %v", got, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if created != 1 {
		t.Fatalf("created %d claim comments; want exactly one", created)
	}
}

func TestParseClaimTaskRejectsNonIssueTask(t *testing.T) {
	if _, _, _, err := parseClaimTask(fmt.Sprintf("github:owner/repo#%s", "bad")); err == nil {
		t.Fatal("invalid issue identity was accepted")
	}
}
