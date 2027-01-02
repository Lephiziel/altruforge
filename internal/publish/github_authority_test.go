package publish

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/store"
)

func authorityState(e Evidence) coordinator.State {
	state := coordinator.State{
		SchemaVersion:      coordinator.SchemaVersion,
		Generation:         map[string]uint64{e.TaskID: e.Generation},
		Leases:             map[string]coordinator.Lease{},
		Requests:           map[string]coordinator.RequestRecord{},
		Revoked:            map[int64]bool{},
		Reservations:       map[string]coordinator.Lease{},
		Published:          map[int]coordinator.PullRequest{},
		ClosedPullRequests: map[int]coordinator.ClosedPullRequest{},
	}
	lease := coordinator.Lease{
		SchemaVersion: coordinator.SchemaVersion, LeaseID: e.LeaseID, TaskID: e.TaskID,
		RunID: e.RunID, Holder: coordinator.Holder{GitHubLogin: e.ActorLogin, GitHubUserID: e.ActorID},
		Generation: e.Generation, IssuedAt: time.Now().UTC().Add(-time.Minute),
		ExpiresAt: time.Now().UTC().Add(time.Hour), BaseSHA: e.BaseSHA, BaseRef: e.BaseRef,
		PolicyDigest: e.PolicyDigest, StateCommit: strings.Repeat("c", 40),
	}
	state.Leases[e.TaskID] = lease
	state.Reservations[e.TaskID] = lease
	return state
}

func authorityServer(t *testing.T, e Evidence, beforeComment, afterComment func() coordinator.State) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var posted atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected Authorization header; credential should remain inside gh")
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/user":
			_ = json.NewEncoder(w).Encode(map[string]any{"login": e.ActorLogin, "id": e.ActorID})
		case r.URL.Path == "/repos/"+e.Fork:
			if e.Target == "owner" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"full_name": e.Repository, "visibility": "public",
					"owner":       map[string]any{"login": e.ActorLogin, "id": e.ActorID},
					"permissions": map[string]bool{"push": true},
				})
			} else {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"full_name": e.Fork,
					"fork":      true,
					"owner":     map[string]any{"login": e.ActorLogin, "id": e.ActorID},
					"parent":    map[string]string{"full_name": e.Repository},
				})
			}
		case strings.Contains(r.URL.Path, "/git/ref/heads/"):
			w.Header().Set("Date", time.Now().UTC().Format(http.TimeFormat))
			_, _ = w.Write([]byte(`{"object":{"sha":"` + strings.Repeat("d", 40) + `"}}`))
		case strings.Contains(r.URL.Path, "/contents/"):
			state := beforeComment()
			if posted.Load() > 0 {
				state = afterComment()
			}
			raw, err := json.Marshal(state)
			if err != nil {
				t.Error(err)
				http.Error(w, "bad", 500)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"encoding": "base64", "content": base64.StdEncoding.EncodeToString(raw),
			})
		case strings.HasSuffix(r.URL.Path, "/issues/42/comments") && r.Method == http.MethodGet:
			if posted.Load() == 0 {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_ = json.NewEncoder(w).Encode([]issueComment{{ID: 555, Body: "/altruforge publish " + testLease + " 4 8 " + testResult, User: struct {
				Login string `json:"login"`
				Type  string `json:"type"`
			}{Login: e.ActorLogin, Type: "User"}}})
		case strings.HasSuffix(r.URL.Path, "/issues/42/comments") && r.Method == http.MethodPost:
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("invalid comment body")
			}
			if body["body"] != "/altruforge publish "+testLease+" 4 8 "+testResult {
				t.Errorf("wrong publish command: %q", body["body"])
			}
			posted.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 555, "body": body["body"]})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
	return httptest.NewServer(handler), &posted
}

func TestGitHubAuthorityUsesProductionOwnerAuthorizationForAuthorizeAndRecord(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	e.Target = "owner"
	e.TargetOwnerID = e.ActorID
	e.BranchPrefix = "altruforge/"
	e.ActorLogin = "owner"
	e.Fork = e.Repository
	before := authorityState(e)
	after := authorityState(e)
	after.Leases = map[string]coordinator.Lease{}
	after.Reservations = map[string]coordinator.Lease{}
	after.Published = map[int]coordinator.PullRequest{
		8: {Number: 8, TaskID: e.TaskID, RunID: e.RunID, LeaseID: e.LeaseID,
			Generation: e.Generation, HolderUserID: e.ActorID, BaseSHA: e.BaseSHA,
			BaseRef: e.BaseRef, PolicyDigest: e.PolicyDigest, ResultCommit: e.ResultSHA},
	}
	server, _ := authorityServer(t, e, func() coordinator.State { return before }, func() coordinator.State { return after })
	defer server.Close()
	a := GitHubAuthority{Client: server.Client(), APIURL: server.URL, PollInterval: time.Millisecond, WaitTimeout: time.Second}
	if err := a.Authorize(context.Background(), e); err != nil {
		t.Fatalf("production owner authority rejected authenticated owner: %v", err)
	}
	pr := PullRequest{Number: 8, URL: "https://github.com/owner/repo/pull/8", Draft: true, HeadSHA: e.ResultSHA}
	if err := a.RecordPublished(context.Background(), e, pr); err != nil {
		t.Fatalf("production owner registration rejected same-repository Draft: %v", err)
	}
}

func TestGitHubAuthorityRejectsOwnerWithoutNumericIdentityOrPush(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	e.Target = "owner"
	e.TargetOwnerID = e.ActorID + 1
	e.BranchPrefix = "altruforge/"
	e.ActorLogin = "owner"
	e.Fork = e.Repository
	state := authorityState(e)
	server, _ := authorityServer(t, e, func() coordinator.State { return state }, func() coordinator.State { return state })
	defer server.Close()
	a := GitHubAuthority{Client: server.Client(), APIURL: server.URL}
	if err := a.Authorize(context.Background(), e); err == nil {
		t.Fatal("mismatched numeric owner identity was authorized")
	}
	e.TargetOwnerID = e.ActorID
	e.Fork = e.Repository
	noPush := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" {
			_ = json.NewEncoder(w).Encode(map[string]any{"login": e.ActorLogin, "id": e.ActorID})
			return
		}
		if r.URL.Path == "/repos/"+e.Repository {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"full_name": e.Repository, "visibility": "public",
				"owner":       map[string]any{"login": e.ActorLogin, "id": e.ActorID},
				"permissions": map[string]bool{"push": false},
			})
			return
		}
		http.Error(w, "unexpected request", http.StatusNotFound)
	}))
	defer noPush.Close()
	a = GitHubAuthority{Client: noPush.Client(), APIURL: noPush.URL}
	if err := a.Authorize(context.Background(), e); err == nil {
		t.Fatal("owner without effective push permission was authorized")
	}
}

func TestAuthorityDoesNotSendOrReadBearerCredentials(t *testing.T) {
	e := Evidence{ActorID: 1, ActorLogin: "alice"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("authority sent an Authorization header: %q", got)
		}
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer server.Close()
	a := GitHubAuthority{Client: server.Client(), APIURL: server.URL}
	if err := a.verifyActor(context.Background(), e); err == nil {
		t.Fatal("expected actor verification to fail against fixture response")
	}
}

func TestGitHubAuthorityAcceptsAuthenticatedRenamedForkWithVerifiedParent(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	e.Fork = "contributor/renamed-repo"
	state := authorityState(e)
	server, _ := authorityServer(t, e, func() coordinator.State { return state }, func() coordinator.State { return state })
	defer server.Close()
	a := GitHubAuthority{Client: server.Client(), APIURL: server.URL}
	if err := a.Authorize(context.Background(), e); err != nil {
		t.Fatalf("valid renamed contributor fork rejected: %v", err)
	}
}

func TestGitHubAuthorityRevalidatesCurrentLeaseUsingServerDate(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	state := authorityState(e)
	server, _ := authorityServer(t, e, func() coordinator.State { return state }, func() coordinator.State { return state })
	defer server.Close()
	a := GitHubAuthority{Client: server.Client(), APIURL: server.URL}
	if err := a.Authorize(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	e.Generation++
	if err := a.Authorize(context.Background(), e); err == nil {
		t.Fatal("stale lease generation authorized")
	}
}

func TestBaseIsAncestorAcceptsRealGitHubCompareResponseShape(t *testing.T) {
	ancestor := strings.Repeat("a", 40)
	head := strings.Repeat("b", 40)
	var compareCalls, commitCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/owner/repo/compare/" + ancestor + "..." + head:
			compareCalls.Add(1)
			// This mirrors GitHub's documented Compare response shape: it has
			// base_commit, merge_base_commit, status and commits, but no
			// top-level head_commit.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status":            "ahead",
				"base_commit":       map[string]string{"sha": ancestor},
				"merge_base_commit": map[string]string{"sha": ancestor},
				"ahead_by":          1,
				"behind_by":         0,
				"total_commits":     1,
				"commits":           []map[string]string{{"sha": head}},
			})
		case "/repos/owner/repo/commits/" + head:
			commitCalls.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]string{"sha": head})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()
	authority := GitHubAuthority{Client: server.Client(), APIURL: server.URL}
	if err := authority.BaseIsAncestor(context.Background(), "owner/repo", ancestor, head); err != nil {
		t.Fatalf("realistic GitHub compare response rejected: %v", err)
	}
	if compareCalls.Load() != 1 || commitCalls.Load() != 1 {
		t.Fatalf("ancestry did not verify both compare and exact head identity: compare=%d commit=%d", compareCalls.Load(), commitCalls.Load())
	}
}

func TestBaseIsAncestorRejectsDivergentOrMismatchedGitHubResponses(t *testing.T) {
	ancestor := strings.Repeat("a", 40)
	head := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name      string
		status    string
		mergeBase string
		commitSHA string
	}{
		{name: "divergent", status: "diverged", mergeBase: strings.Repeat("c", 40), commitSHA: head},
		{name: "wrong immutable head", status: "ahead", mergeBase: ancestor, commitSHA: strings.Repeat("d", 40)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "/compare/") {
					_ = json.NewEncoder(w).Encode(map[string]any{
						"status":            tc.status,
						"base_commit":       map[string]string{"sha": ancestor},
						"merge_base_commit": map[string]string{"sha": tc.mergeBase},
						"commits":           []map[string]string{{"sha": head}},
					})
					return
				}
				if strings.HasSuffix(r.URL.Path, "/commits/"+head) {
					_ = json.NewEncoder(w).Encode(map[string]string{"sha": tc.commitSHA})
					return
				}
				http.Error(w, "not found", http.StatusNotFound)
			}))
			defer server.Close()
			authority := GitHubAuthority{Client: server.Client(), APIURL: server.URL}
			if err := authority.BaseIsAncestor(context.Background(), "owner/repo", ancestor, head); err == nil {
				t.Fatal("unsafe or mismatched ancestry response was accepted")
			}
		})
	}
}

func TestGitHubAuthorityRegistersViaTrustedCoordinatorAndReconcilesReplay(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	before := authorityState(e)
	after := authorityState(e)
	after.Leases = map[string]coordinator.Lease{}
	after.Reservations = map[string]coordinator.Lease{}
	after.Published = map[int]coordinator.PullRequest{
		8: {Number: 8, TaskID: e.TaskID, RunID: e.RunID, LeaseID: e.LeaseID, Generation: e.Generation,
			HolderUserID: e.ActorID, BaseSHA: e.BaseSHA, BaseRef: e.BaseRef, PolicyDigest: e.PolicyDigest, ResultCommit: e.ResultSHA},
	}
	// Wrap the fixture server's POST count to verify an exact retry reuses the
	// original issue comment rather than submitting a second coordinator event.
	server, commentPosts := authorityServer(t, e, func() coordinator.State { return before }, func() coordinator.State { return after })
	defer server.Close()
	a := GitHubAuthority{Client: server.Client(), APIURL: server.URL, PollInterval: time.Millisecond, WaitTimeout: time.Second}
	pr := PullRequest{Number: 8, URL: "https://github.com/owner/repo/pull/8", Draft: true, HeadSHA: e.ResultSHA, Checks: "unknown"}
	if err := a.RecordPublished(context.Background(), e, pr); err != nil {
		t.Fatal(err)
	}
	if err := a.RecordPublished(context.Background(), e, pr); err != nil {
		t.Fatal(err)
	}
	if commentPosts.Load() != 1 {
		t.Fatalf("publish command comments=%d; want one", commentPosts.Load())
	}
}

func TestGitHubAuthorityRejectsCoordinatorStateWithoutServerDate(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	state := authorityState(e)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/user" {
			_ = json.NewEncoder(w).Encode(map[string]any{"login": e.ActorLogin, "id": e.ActorID})
			return
		}
		if r.URL.Path == "/repos/"+e.Fork {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"full_name": e.Fork,
				"fork":      true,
				"owner":     map[string]any{"login": e.ActorLogin, "id": e.ActorID},
				"parent":    map[string]string{"full_name": e.Repository},
			})
			return
		}
		if strings.Contains(r.URL.Path, "/git/ref/heads/") {
			w.Header().Set("Date", "not-a-date")
			_, _ = w.Write([]byte(`{"object":{"sha":"` + strings.Repeat("d", 40) + `"}}`))
			return
		}
		raw, _ := json.Marshal(state)
		_ = json.NewEncoder(w).Encode(map[string]string{"encoding": "base64", "content": base64.StdEncoding.EncodeToString(raw)})
	}))
	defer server.Close()
	a := GitHubAuthority{Client: server.Client(), APIURL: server.URL}
	if err := a.Authorize(context.Background(), e); err == nil || !strings.Contains(err.Error(), "Date") {
		t.Fatalf("missing server Date accepted: %v", err)
	}
}
