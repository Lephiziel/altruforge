package coordinator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"
)

// This destructive-to-no-user-data integration test creates one temporary branch
// in the explicitly selected repository and deletes it even after a test failure.
// It is skipped unless ALTRUFORGE_GITHUB_CAS_TEST=1 is deliberately set.
func TestGitHubNonForcedRefCAS(t *testing.T) {
	if os.Getenv("ALTRUFORGE_GITHUB_CAS_TEST") != "1" {
		t.Skip("set ALTRUFORGE_GITHUB_CAS_TEST=1 to create/delete a temporary GitHub branch")
	}
	owner, repo, token := os.Getenv("ALTRUFORGE_GITHUB_OWNER"), os.Getenv("ALTRUFORGE_GITHUB_REPOSITORY"), os.Getenv("ALTRUFORGE_GITHUB_TOKEN")
	if owner == "" || repo == "" || token == "" {
		t.Fatal("ALTRUFORGE_GITHUB_OWNER, ALTRUFORGE_GITHUB_REPOSITORY, and ALTRUFORGE_GITHUB_TOKEN are required")
	}
	b := &GitHubBackend{Owner: owner, Repository: repo, Token: token}
	branch := "altruforge/cas-proof-" + randomSuffix(t)
	t.Cleanup(func() {
		if err := deleteProofBranch(context.Background(), b, branch); err != nil {
			t.Errorf("delete temporary GitHub proof branch %s: %v", branch, err)
		}
	})
	if err := createProofBranch(context.Background(), b, branch); err != nil {
		t.Fatal(err)
	}
	t.Logf("created disposable refs/heads/%s for live GitHub CAS proof", branch)
	b.Branch = branch
	state, rev, _, err := b.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	taskA, taskB := "github:"+owner+"/"+repo+"#987654321", "github:"+owner+"/"+repo+"#987654322"
	siblingA := cloneState(state)
	siblingA.Generation[taskA] = 1
	siblingB := cloneState(state)
	siblingB.Generation[taskB] = 1
	start := make(chan struct{})
	type outcome struct {
		name     string
		revision string
		err      error
	}
	results := make(chan outcome, 2)
	go func() {
		<-start
		revision, err := b.CompareAndSwap(context.Background(), rev, siblingA)
		results <- outcome{name: "writer-a", revision: revision, err: err}
	}()
	go func() {
		<-start
		revision, err := b.CompareAndSwap(context.Background(), rev, siblingB)
		results <- outcome{name: "writer-b", revision: revision, err: err}
	}()
	close(start)
	first, second := <-results, <-results
	var winner, loser outcome
	if first.err == nil {
		winner, loser = first, second
	} else {
		winner, loser = second, first
	}
	if winner.err != nil || !errors.Is(loser.err, ErrConflict) {
		t.Fatalf("concurrent sibling results were not one success and one conflict: first=%v second=%v", first.err, second.err)
	}
	t.Logf("concurrent sibling commits from parent %s: %s advanced ref to %s; %s failed non-fast-forward (%v)", rev, winner.name, winner.revision, loser.name, loser.err)
	state, current, _, err := b.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if loser.name == "writer-a" {
		state.Generation[taskA] = 1
	} else {
		state.Generation[taskB] = 1
	}
	retried, err := b.CompareAndSwap(context.Background(), current, state)
	if err != nil {
		t.Fatalf("rebased retry failed: %v", err)
	}
	state, final, _, err := b.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if state.Generation[taskA] != 1 || state.Generation[taskB] != 1 || final != retried {
		t.Fatalf("retry did not preserve both updates: %#v", state.Generation)
	}
	t.Logf("loser re-read %s, retried as descendant %s, final ref %s contains both writes", current, retried, final)

	// Exercise idempotency, actor fencing, expiry and reconciliation against the
	// same real GitHub backend, still confined to this disposable ref.
	engine := Engine{Backend: b, Limits: Limits{MaxActiveLeases: 3, MaxOpenPullRequests: 1}}
	claim := claimRequest("live-comment-7001", "github:"+owner+"/"+repo+"#987654330", 7001)
	start = make(chan struct{})
	claims := make(chan Result, 2)
	claimErrors := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			result, err := engine.Do(context.Background(), claim)
			claims <- result
			claimErrors <- err
		}()
	}
	close(start)
	grantA, grantB := <-claims, <-claims
	errA, errB := <-claimErrors, <-claimErrors
	if errA != nil || errB != nil || grantA.Lease == nil || grantB.Lease == nil || grantA.Lease.LeaseID != grantB.Lease.LeaseID || grantA.Lease.Generation != 1 || grantB.Lease.Generation != 1 {
		t.Fatalf("actual GitHub request replay was not idempotent: %v / %v, %#v / %#v", errA, errB, grantA, grantB)
	}
	lease := grantA.Lease
	wrongActor := Request{RequestID: "live-wrong-actor", Action: "renew", TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation, Holder: Holder{GitHubLogin: "other", GitHubUserID: 7002}, DurationSeconds: 600}
	if _, err = engine.Do(context.Background(), wrongActor); err == nil {
		t.Fatal("actual GitHub state accepted a different actor for renewal")
	}
	if _, err = engine.Do(context.Background(), claimRequest("live-over-capacity", "github:"+owner+"/"+repo+"#987654331", 7003)); err == nil {
		t.Fatal("actual GitHub state oversubscribed reserved PR capacity")
	}
	state, revision, serverNow, err := b.Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	expired := state.Leases[lease.TaskID]
	expired.IssuedAt, expired.ExpiresAt = serverNow.Add(-10*time.Minute), serverNow.Add(-time.Minute)
	state.Leases[lease.TaskID], state.Reservations[lease.TaskID] = expired, expired
	if _, err = b.CompareAndSwap(context.Background(), revision, state); err != nil {
		t.Fatalf("install expired test lease on disposable ref: %v", err)
	}
	renew := Request{RequestID: "live-expired-renew", Action: "renew", TaskID: lease.TaskID, LeaseID: lease.LeaseID, Generation: lease.Generation, Holder: lease.Holder, DurationSeconds: 600}
	if _, err = engine.Do(context.Background(), renew); err == nil {
		t.Fatal("expired GitHub lease was renewed")
	}
	if err = engine.ReconcileExpired(context.Background(), "live-reconcile", lease.TaskID, lease.LeaseID, lease.Generation, 0, "", true); err != nil {
		t.Fatalf("actual GitHub expired reservation reconciliation failed: %v", err)
	}
	next := claimRequest("live-new-generation", lease.TaskID, 7003)
	next.RunID = "run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	grant, err := engine.Do(context.Background(), next)
	if err != nil {
		t.Fatalf("claim after reconciliation failed: %v", err)
	}
	if grant.Lease.Generation != 2 {
		t.Fatalf("new claim did not fence old generation: got %d, want 2", grant.Lease.Generation)
	}
	stale := renew
	stale.RequestID, stale.LeaseID, stale.Generation = "live-stale-generation", lease.LeaseID, lease.Generation
	if _, err = engine.Do(context.Background(), stale); err == nil {
		t.Fatal("actual GitHub state accepted a stale generation")
	}
	if err = engine.Revoke(context.Background(), "live-revoke", Holder{GitHubLogin: "maintainer", GitHubUserID: 7004}, 7003, true); err != nil {
		t.Fatalf("actual GitHub actor revocation failed: %v", err)
	}
	if _, err = engine.Do(context.Background(), claimRequest("live-revoked-actor", "github:"+owner+"/"+repo+"#987654332", 7003)); err == nil {
		t.Fatal("revoked actor was accepted by actual GitHub state")
	}
	t.Logf("actual GitHub backend also passed same-request replay, actor binding, capacity, server-time expiry, generation fencing, and maintainer reconciliation")
}

func randomSuffix(t *testing.T) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func createProofBranch(ctx context.Context, b *GitHubBackend, branch string) error {
	if err := b.defaults(); err != nil {
		return err
	}
	repoResp, err := b.request(ctx, http.MethodGet, b.endpoint("", nil), nil)
	if err != nil {
		return err
	}
	var repository struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err = decodeResponse(repoResp, &repository); err != nil {
		return err
	}
	if repository.DefaultBranch == "" {
		return errors.New("GitHub test repository has no default branch")
	}
	ref := b.endpoint("/git/ref/heads/"+url.PathEscape(repository.DefaultBranch), nil)
	resp, err := b.request(ctx, "GET", ref, nil)
	if err != nil {
		return err
	}
	var main refResponse
	if err = decodeResponse(resp, &main); err != nil {
		return err
	}
	commitURL := b.endpoint("/git/commits/"+main.Object.SHA, nil)
	resp, err = b.request(ctx, "GET", commitURL, nil)
	if err != nil {
		return err
	}
	var parent commitResponse
	if err = decodeResponse(resp, &parent); err != nil {
		return err
	}
	raw, _ := json.Marshal(emptyState())
	resp, err = b.request(ctx, "POST", b.endpoint("/git/blobs", nil), map[string]string{"content": string(raw), "encoding": "utf-8"})
	if err != nil {
		return err
	}
	var blob struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &blob); err != nil {
		return err
	}
	resp, err = b.request(ctx, "POST", b.endpoint("/git/trees", nil), map[string]any{"base_tree": parent.Tree.SHA, "tree": []map[string]any{{"path": StatePath, "mode": "100644", "type": "blob", "sha": blob.SHA}}})
	if err != nil {
		return err
	}
	var tree struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &tree); err != nil {
		return err
	}
	resp, err = b.request(ctx, "POST", b.endpoint("/git/commits", nil), map[string]any{"message": "test(coordinator): initialize temporary CAS proof state", "tree": tree.SHA, "parents": []string{main.Object.SHA}})
	if err != nil {
		return err
	}
	var created struct {
		SHA string `json:"sha"`
	}
	if err = decodeResponse(resp, &created); err != nil {
		return err
	}
	resp, err = b.request(ctx, "POST", b.endpoint("/git/refs", nil), map[string]string{"ref": "refs/heads/" + branch, "sha": created.SHA})
	if err != nil {
		return err
	}
	return decodeResponse(resp, nil)
}

func deleteProofBranch(ctx context.Context, b *GitHubBackend, branch string) error {
	resp, err := b.request(ctx, "DELETE", b.endpoint("/git/refs/heads/"+url.PathEscape(branch), nil), nil)
	if err != nil {
		return err
	}
	if resp.StatusCode == 404 {
		resp.Body.Close()
		return nil
	}
	if err = decodeResponse(resp, nil); err != nil {
		return fmt.Errorf("GitHub branch delete: %w", err)
	}
	return nil
}
