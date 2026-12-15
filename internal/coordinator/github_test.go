package coordinator

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	forgegithub "github.com/Lephiziel/altruforge/internal/forge/github"
)

func TestGitHubBackendAllowsCredentialDelegationToGHCLI(t *testing.T) {
	b := &GitHubBackend{Owner: "owner", Repository: "repo"}
	if err := b.defaults(); err != nil {
		t.Fatal(err)
	}
	if b.Token != "" {
		t.Fatal("backend unexpectedly loaded a credential")
	}
	if _, ok := b.Client.Transport.(forgegithub.APITransport); !ok {
		t.Fatalf("credential-free backend transport = %T; want gh api transport", b.Client.Transport)
	}
}

func TestCompareAndSwapUsesNonForcedRefPatch(t *testing.T) {
	var force bool
	var parent string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/git/commits/"):
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": map[string]string{"sha": strings.Repeat("b", 40)}})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git/blobs"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": strings.Repeat("c", 40)})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git/trees"):
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": strings.Repeat("d", 40)})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git/commits"):
			var payload struct {
				Parents []string `json:"parents"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			parent = payload.Parents[0]
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": strings.Repeat("e", 40)})
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/git/refs/heads/"):
			var payload struct {
				Force bool `json:"force"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			force = payload.Force
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"Update is not a fast forward"}`))
		default:
			t.Errorf("unexpected GitHub API request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	b := &GitHubBackend{Owner: "owner", Repository: "repo", Token: "not-a-real-token", APIURL: server.URL, Branch: StateBranch}
	state := emptyState()
	_, err := b.CompareAndSwap(context.Background(), strings.Repeat("a", 40), state)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected HTTP 422 to be CAS conflict, got %v", err)
	}
	if force {
		t.Fatal("coordinator attempted a forced ref update")
	}
	if parent != strings.Repeat("a", 40) {
		t.Fatalf("commit did not use expected parent: %s", parent)
	}
}

func TestReadUsesGitHubServerDateAndRejectsMissingDate(t *testing.T) {
	serverTime := time.Date(2026, 11, 30, 12, 34, 56, 0, time.UTC)
	stateBytes, _ := json.Marshal(emptyState())
	includeDate := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/git/ref/heads/") {
			if includeDate {
				w.Header().Set("Date", serverTime.Format(http.TimeFormat))
			} else {
				w.Header().Set("Date", "")
			}
			_, _ = w.Write([]byte(`{"object":{"sha":"` + strings.Repeat("a", 40) + `"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/git/commits/"):
			_, _ = w.Write([]byte(`{"tree":{"sha":"` + strings.Repeat("b", 40) + `"}}`))
		case strings.HasSuffix(r.URL.Path, "/contents/"+StatePath):
			_, _ = w.Write([]byte(`{"encoding":"base64","content":"` + base64.StdEncoding.EncodeToString(stateBytes) + `"}`))
		default:
			t.Errorf("unexpected GitHub API request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	b := &GitHubBackend{Owner: "owner", Repository: "repo", Token: "not-a-real-token", APIURL: server.URL}
	_, _, now, err := b.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !now.Equal(serverTime) {
		t.Fatalf("coordinator did not use GitHub server Date: got %s, want %s", now, serverTime)
	}
	includeDate = false
	if _, _, _, err = b.Read(context.Background()); err == nil || !strings.Contains(err.Error(), "server Date") {
		t.Fatalf("missing trusted server time was accepted: %v", err)
	}
}

func TestReadTreatsMissingCoordinatorBranchAsEmptyState(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC).Format(http.TimeFormat))
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"Not Found"}`))
	}))
	defer server.Close()
	backend := &GitHubBackend{Owner: "owner", Repository: "repo", APIURL: server.URL, Client: &http.Client{}}
	state, revision, now, err := backend.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if revision != "" || now.IsZero() || state.validate() != nil ||
		len(state.Leases) != 0 || len(state.Published) != 0 {
		t.Fatalf("unexpected empty coordinator state: revision=%q state=%+v now=%v", revision, state, now)
	}
}

func TestVerifyPullRequestPinsMarkersBaseAndResult(t *testing.T) {
	base := strings.Repeat("a", 40)
	result := strings.Repeat("b", 40)
	markers, err := PRMarkers("run_0123456789abcdef0123456789abcdef", "github:owner/repo#7")
	if err != nil {
		t.Fatal(err)
	}
	markersJSON := strings.ReplaceAll(markers, "\n", "\\n")
	compareStatus := "ahead"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/repos/owner/repo/pulls/7" {
			_, _ = w.Write([]byte(`{"number":7,"state":"open","draft":true,"body":"` + markersJSON + `","head":{"sha":"` + result + `","ref":"topic","repo":{"full_name":"contributor/repo"}},"base":{"ref":"main","repo":{"full_name":"owner/repo"}}}`))
			return
		}
		if strings.Contains(r.URL.Path, "/compare/") {
			if !strings.HasSuffix(r.URL.Path, "/compare/"+base+"..."+result) {
				t.Errorf("ancestry comparison used mutable or unexpected head %q", r.URL.Path)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"status": compareStatus, "merge_base_commit": map[string]string{"sha": base}})
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	b := &GitHubBackend{Owner: "owner", Repository: "repo", Token: "not-a-real-token", APIURL: server.URL}
	if err = b.verifyPullRequest(context.Background(), 7, "run_0123456789abcdef0123456789abcdef", "github:owner/repo#7", result, base, "main"); err != nil {
		t.Fatalf("valid pinned Draft PR rejected: %v", err)
	}
	compareStatus = "diverged"
	if err = b.verifyPullRequest(context.Background(), 7, "run_0123456789abcdef0123456789abcdef", "github:owner/repo#7", result, base, "main"); err == nil {
		t.Fatal("result not descending from pinned base was accepted")
	}
}

func TestReplyOnceIgnoresForgedMarkersAndScansCommentPages(t *testing.T) {
	marker := "<!-- altruforge-request:comment-77 -->"
	posts := 0
	botReply := true
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet && r.URL.Query().Get("page") == "1" {
			comments := make([]map[string]any, 100)
			for i := range comments {
				comments[i] = map[string]any{"body": "ordinary comment", "user": map[string]string{"type": "User"}}
			}
			comments[0]["body"] = marker + "\nforged by commenter"
			_ = json.NewEncoder(w).Encode(comments)
			return
		}
		if r.Method == http.MethodGet && r.URL.Query().Get("page") == "2" {
			if botReply {
				_ = json.NewEncoder(w).Encode([]map[string]any{{"body": marker + "\ncoordinator reply", "user": map[string]string{"type": "Bot"}}})
			} else {
				_ = json.NewEncoder(w).Encode([]map[string]any{})
			}
			return
		}
		if r.Method == http.MethodPost {
			posts++
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.String())
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	b := &GitHubBackend{Owner: "owner", Repository: "repo", Token: "not-a-real-token", APIURL: server.URL}
	if err := b.replyOnce(context.Background(), 12, "comment-77", "response"); err != nil {
		t.Fatal(err)
	}
	if posts != 0 {
		t.Fatalf("reply was posted despite an existing bot response on a later page: posts=%d", posts)
	}
	botReply = false
	if err := b.replyOnce(context.Background(), 12, "comment-77", "response"); err != nil {
		t.Fatal(err)
	}
	if posts != 1 {
		t.Fatalf("forged user marker suppressed the coordinator reply: posts=%d", posts)
	}
}

func TestOpenPullRequestForRunRejectsDuplicateMarkers(t *testing.T) {
	base := strings.Repeat("a", 40)
	head := strings.Repeat("b", 40)
	runID, taskID := "run_0123456789abcdef0123456789abcdef", "github:owner/repo#7"
	markers, err := PRMarkers(runID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	markersJSON := strings.ReplaceAll(markers, "\n", "\\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/repos/owner/repo/pulls" {
			_, _ = w.Write([]byte(`[{"number":7,"body":"` + markersJSON + `","draft":true,"head":{"sha":"` + head + `"},"base":{"ref":"main","repo":{"full_name":"owner/repo"}}},{"number":8,"body":"` + markersJSON + `","draft":true,"head":{"sha":"` + head + `"},"base":{"ref":"main","repo":{"full_name":"owner/repo"}}}]`))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/repos/owner/repo/pulls/") {
			number := strings.TrimPrefix(r.URL.Path, "/repos/owner/repo/pulls/")
			_, _ = w.Write([]byte(`{"number":` + number + `,"state":"open","draft":true,"body":"` + markersJSON + `","head":{"sha":"` + head + `","ref":"topic","repo":{"full_name":"contributor/repo"}},"base":{"ref":"main","repo":{"full_name":"owner/repo"}}}`))
			return
		}
		if strings.Contains(r.URL.Path, "/compare/") {
			_ = json.NewEncoder(w).Encode(map[string]any{"status": "ahead", "merge_base_commit": map[string]string{"sha": base}})
			return
		}
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	b := &GitHubBackend{Owner: "owner", Repository: "repo", Token: "not-a-real-token", APIURL: server.URL}
	if _, _, err = b.openPullRequestForRun(context.Background(), runID, taskID, base, "main"); err == nil || !strings.Contains(err.Error(), "multiple open pull requests") {
		t.Fatalf("duplicate marked PRs were not rejected: %v", err)
	}
}
