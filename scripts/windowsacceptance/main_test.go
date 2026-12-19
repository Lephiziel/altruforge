package main

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestCaptureRemainsBoundedAndHashesCompleteOutput(t *testing.T) {
	c := newCapture()
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				_, _ = c.Write([]byte(strings.Repeat("a", 1024)))
			}
		}()
	}
	wg.Wait()
	if len(c.value()) != 64<<10 || c.sum() == newCapture().sum() {
		t.Fatal("unbounded or empty capture")
	}
	whole := newCapture()
	_, _ = whole.Write([]byte(strings.Repeat("a", 400*1024)))
	if whole.sum() != c.sum() {
		t.Fatal("digest did not include discarded bytes")
	}
}

func TestEvidenceRedactsKnownSecretsAndPrivatePaths(t *testing.T) {
	t.Setenv("ALTRUFORGE_ACCEPTANCE_PRIVATE", `C:\Users\operator\private`)
	input := `C:\Users\operator\private\state ghp_secretvalue github_pat_anothersecret Bearer tokenvalue sk-anothersecret`
	output := redact(input)
	for _, secret := range []string{"operator", "secretvalue", "anothersecret", "tokenvalue"} {
		if strings.Contains(output, secret) {
			t.Fatalf("leaked %q", secret)
		}
	}
}

func TestLiveRequestRequiresFrozenTargetAndBudget(t *testing.T) {
	q := request{ID: "windows-live-01", Phase: "live", Repository: "SkinyFlash/test", Duration: 1200, Attempts: 1, Issue: 7}
	if !validRequest(q) {
		t.Fatal("rejected valid frozen request")
	}
	for _, mutate := range []func(*request){func(q *request) { q.Duration = 1201 }, func(q *request) { q.Attempts = 2 }, func(q *request) { q.Issue = 0 }, func(q *request) { q.Repository = "arbitrary/project" }, func(q *request) { q.ID = "../receipt" }} {
		bad := q
		mutate(&bad)
		if validRequest(bad) {
			t.Fatalf("accepted unsafe request: %+v", bad)
		}
	}
}

func TestGitHubStoreRemainsStableWhenControllerStateIsIsolated(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GH_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("APPDATA", root)
	store, err := githubConfigDir()
	if err != nil || store != filepath.Join(root, "GitHub CLI") {
		t.Fatal(store, err)
	}
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	store, err = githubConfigDir()
	if err != nil || store != filepath.Join(root, "xdg", "gh") {
		t.Fatal(store, err)
	}
	t.Setenv("GH_CONFIG_DIR", store)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "controller-state"))
	after, err := githubConfigDir()
	if err != nil || after != store {
		t.Fatal("isolated state changed account lookup", after, err)
	}
}
