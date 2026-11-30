package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
