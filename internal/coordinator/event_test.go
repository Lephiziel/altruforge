package coordinator

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFormatPublishResultIncludesActualDraftPRURL(t *testing.T) {
	request := Request{Action: "publish", TaskID: "github:owner/repository#42"}
	result := Result{PullRequestNumber: 8}
	message := formatResult(request, result)
	if !strings.Contains(message, "https://github.com/owner/repository/pull/8") ||
		!strings.Contains(message, "Upstream checks may still be pending") ||
		!strings.Contains(message, "no merge was performed") {
		t.Fatalf("publication response omitted link or overstated handoff: %q", message)
	}
}

func TestParseCommentIsNarrowAndActorBound(t *testing.T) {
	actor := Holder{GitHubLogin: "alice", GitHubUserID: 123}
	r, err := parseComment("/altruforge claim run_0123456789abcdef0123456789abcdef 900", 77, 8, "Owner/Repo", actor)
	if err != nil {
		t.Fatal(err)
	}
	if r.RequestID != "comment-77" || r.TaskID != "github:Owner/Repo#8" || r.Holder.GitHubUserID != 123 || r.DurationSeconds != 900 {
		t.Fatalf("wrong normalized request: %#v", r)
	}
	publish, err := parseComment("/altruforge publish lease_abc 1 42 "+strings.Repeat("a", 40), 78, 8, "Owner/Repo", actor)
	if err != nil || publish.PullRequestNumber != 42 || publish.ResultCommit != strings.Repeat("a", 40) {
		t.Fatalf("valid publish request rejected: %#v, %v", publish, err)
	}
	recovery, err := parseComment("/altruforge recover lease_"+strings.Repeat("b", 32)+" 3 run_0123456789abcdef0123456789abcdef "+
		strings.Repeat("1", 40)+" main sha256:"+strings.Repeat("a", 64)+" "+strings.Repeat("2", 40)+
		" sha256:"+strings.Repeat("c", 64)+" "+strings.Repeat("d", 64)+" "+strings.Repeat("e", 64),
		79, 8, "Owner/Repo", actor)
	if err != nil || recovery.Action != "recover" || recovery.Generation != 3 ||
		recovery.RequestID != "recovery-"+strings.Repeat("e", 64) ||
		recovery.DurationSeconds != PublicationRecoveryLeaseSeconds {
		t.Fatalf("valid recovery request rejected or not bounded: %#v, %v", recovery, err)
	}
	for _, body := range []string{
		"/altruforge claim run_0123456789abcdef0123456789abcdef\nrun command",
		"/altruforge claim run_0123456789abcdef0123456789abcdef ; rm -rf /",
		"/altruforge claim run_0123456789abcdef0123456789abcdef 1",
		"/altruforge claim run_0123456789abcdef0123456789abcdef 86401",
		"/altruforge renew lease_abc 0",
	} {
		if _, err := parseComment(body, 77, 8, "Owner/Repo", actor); err == nil {
			t.Errorf("accepted malformed or unsafe command %q", body)
		}
	}
}

func TestProcessIssueCommentReplaysSavedPublicationAfterLeaseConsumption(t *testing.T) {
	const (
		repo         = "owner/repo"
		base         = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		resultCommit = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	actor := Holder{GitHubLogin: "alice", GitHubUserID: 123}
	memory := newMemoryBackend(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC))
	grant, err := testEngine(memory).Do(context.Background(), claimRequest("claim-comment-76", "github:owner/repo#8", actor.GitHubUserID))
	if err != nil {
		t.Fatal(err)
	}
	lease := grant.Lease
	request, err := parseComment("/altruforge publish "+lease.LeaseID+" 1 99 "+resultCommit, 77, 8, repo, actor)
	if err != nil {
		t.Fatal(err)
	}
	request.RunID, request.BaseSHA, request.BaseRef, request.Policy = lease.RunID, lease.BaseSHA, lease.BaseRef, lease.PolicyDigest
	request.BaseSHA = base
	lease.BaseSHA = base
	memory.state.Leases[lease.TaskID] = *lease
	memory.state.Reservations[lease.TaskID] = *lease
	if _, err = testEngine(memory).Do(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	stateBytes, err := json.Marshal(memory.state)
	if err != nil {
		t.Fatal(err)
	}
	content := base64.StdEncoding.EncodeToString(stateBytes)
	var postedReplies int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/8":
			_, _ = w.Write([]byte(`{"state":"open","labels":[{"name":"agent-ready"}]}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/git/ref/heads/"):
			w.Header().Set("Date", "Wed, 02 Dec 2026 12:00:00 GMT")
			_, _ = w.Write([]byte(`{"object":{"sha":"` + strings.Repeat("c", 40) + `"}}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/git/commits/"):
			_, _ = w.Write([]byte(`{"tree":{"sha":"` + strings.Repeat("d", 40) + `"}}`))
		case r.Method == http.MethodGet && strings.Contains(r.URL.Path, "/contents/"):
			_ = json.NewEncoder(w).Encode(map[string]string{"encoding": "base64", "content": content})
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/issues/8/comments"):
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/issues/8/comments"):
			postedReplies++
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected GitHub request %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	if err = os.Mkdir(filepath.Join(dir, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	manifestBytes, err := os.ReadFile(filepath.Join("..", "..", "examples", "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	manifestText := strings.Replace(string(manifestBytes), "enabled: false", "enabled: true", 1)
	manifestText = strings.Replace(manifestText, "example/project", repo, 1)
	if err = os.WriteFile(filepath.Join(dir, ".altruforge", "project.yaml"), []byte(manifestText), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, ".altruforge", "instructions.md"), []byte("trusted coordinator instructions\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("trusted project instructions\n"), 0600); err != nil {
		t.Fatal(err)
	}
	eventPath := filepath.Join(dir, "event.json")
	event := `{"action":"created","repository":{"full_name":"owner/repo"},"issue":{"number":8},"sender":{"login":"alice","id":123,"type":"User"},"comment":{"id":77,"body":"/altruforge publish ` + lease.LeaseID + ` 1 99 ` + resultCommit + `","user":{"login":"alice","id":123,"type":"User"}}}`
	if err = os.WriteFile(eventPath, []byte(event), 0600); err != nil {
		t.Fatal(err)
	}
	backend := &GitHubBackend{APIURL: server.URL, Client: server.Client()}
	if err = processIssueComment(context.Background(), eventPath, repo, dir, base, "test-token", backend); err != nil {
		t.Fatalf("saved publication replay failed after lease consumption: %v", err)
	}
	if postedReplies != 1 {
		t.Fatalf("saved successful publication was not reconciled with exactly one reply; posted=%d", postedReplies)
	}

	// The replay must still obey current revocation state.
	memory.state.Revoked[actor.GitHubUserID] = true
	stateBytes, err = json.Marshal(memory.state)
	if err != nil {
		t.Fatal(err)
	}
	content = base64.StdEncoding.EncodeToString(stateBytes)
	if err = processIssueComment(context.Background(), eventPath, repo, dir, base, "test-token", backend); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatalf("revoked actor replay was accepted: %v", err)
	}
}

func TestPRMarkersAreStableAndValidated(t *testing.T) {
	runID := "run_0123456789abcdef0123456789abcdef"
	taskID := "github:owner/repo#4"
	markers, err := PRMarkers(runID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if markers != "<!-- altruforge-run:"+runID+" -->\n<!-- altruforge-task:"+taskID+" -->" {
		t.Fatalf("unexpected markers %q", markers)
	}
	if _, err := PRMarkers("run_bad", taskID); err == nil {
		t.Fatal("invalid run marker accepted")
	}
	parsedRun, parsedTask := parsePRMarkers("Title\n" + markers + "\nDetails")
	if parsedRun != runID || parsedTask != taskID {
		t.Fatalf("close-event markers were not parsed: run=%q task=%q", parsedRun, parsedTask)
	}
	if parsedRun, parsedTask = parsePRMarkers(markers + "\n<!-- altruforge-run:run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -->"); parsedRun != "" || parsedTask != "" {
		t.Fatal("conflicting PR markers were accepted as a lease identity")
	}
}

func TestIssueCommentRejectsForgedRepositoryAndPROrigin(t *testing.T) {
	dir := t.TempDir()
	eventPath := filepath.Join(dir, "event.json")
	data := `{"action":"created","repository":{"full_name":"attacker/evil"},"issue":{"number":4},"sender":{"login":"alice","id":1,"type":"User"},"comment":{"id":9,"body":"/altruforge claim run_0123456789abcdef0123456789abcdef","user":{"login":"alice","id":1,"type":"User"}}}`
	if err := os.WriteFile(eventPath, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	err := ProcessIssueComment(t.Context(), eventPath, "owner/repo", dir, strings.Repeat("a", 40), "token")
	if err == nil || !strings.Contains(err.Error(), "event repository") {
		t.Fatalf("forged event origin was not rejected: %v", err)
	}
	data = strings.Replace(data, `"full_name":"attacker/evil"`, `"full_name":"owner/repo"`, 1)
	data = strings.Replace(data, `"number":4}`, `"number":4,"pull_request":{"url":"https://api.github.com/pulls/4"}}`, 1)
	if err := os.WriteFile(eventPath, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	err = ProcessIssueComment(t.Context(), eventPath, "owner/repo", dir, strings.Repeat("a", 40), "token")
	if err == nil || !strings.Contains(err.Error(), "pull-request comments") {
		t.Fatalf("pull request comment origin was not rejected: %v", err)
	}
	data = strings.Replace(data, `"pull_request":{"url":"https://api.github.com/pulls/4"}`, `"pull_request":null`, 1)
	data = strings.Replace(data, `"id":1,"type":"User"},"comment"`, `"id":2,"type":"User"},"comment"`, 1)
	if err := os.WriteFile(eventPath, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	err = ProcessIssueComment(t.Context(), eventPath, "owner/repo", dir, strings.Repeat("a", 40), "token")
	if err == nil || !strings.Contains(err.Error(), "actor does not match") {
		t.Fatalf("forged event actor was not rejected: %v", err)
	}
}

func TestPullRequestClosedRejectsForgedOrigin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "event.json")
	event := `{"action":"closed","repository":{"full_name":"attacker/evil"},"pull_request":{"number":3,"id":99,"closed_at":"2026-11-30T12:00:00Z"}}`
	if err := os.WriteFile(path, []byte(event), 0600); err != nil {
		t.Fatal(err)
	}
	err := ProcessPullRequestClosed(t.Context(), path, "owner/repo", "not-a-real-token")
	if err == nil || !strings.Contains(err.Error(), "invalid pull-request-closed event origin") {
		t.Fatalf("forged pull request event origin was accepted: %v", err)
	}
}
