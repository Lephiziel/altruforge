package coordinator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"testing"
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
	if err := createProofBranch(context.Background(), b, branch); err != nil {
		t.Fatal(err)
	}
	t.Logf("created disposable refs/heads/%s for live GitHub CAS proof", branch)
	t.Cleanup(func() {
		if err := deleteProofBranch(context.Background(), b, branch); err != nil {
			t.Errorf("delete temporary GitHub proof branch %s: %v", branch, err)
		}
	})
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
	ref := b.endpoint("/git/ref/heads/main", nil)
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
