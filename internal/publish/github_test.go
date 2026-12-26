package publish

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/store"
)

type commandCall struct {
	name string
	args []string
}
type commandFixture struct {
	calls []commandCall
	out   []byte
	err   error
}

type sequenceRunner struct {
	calls []commandCall
	out   [][]byte
	err   []error
}

func (f *sequenceRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	i := len(f.calls)
	f.calls = append(f.calls, commandCall{name: name, args: append([]string(nil), args...)})
	if i < len(f.err) && f.err[i] != nil {
		return f.outAt(i), f.err[i]
	}
	return f.outAt(i), nil
}

func (f *sequenceRunner) outAt(i int) []byte {
	if i < len(f.out) {
		return f.out[i]
	}
	return nil
}

func (f *commandFixture) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, commandCall{name: name, args: append([]string(nil), args...)})
	return f.out, f.err
}

type pushCall struct{ workspace, url, sha, branch string }
type pusherFixture struct {
	call  pushCall
	calls int
}

func (f *pusherFixture) Push(_ context.Context, workspace, url, sha, branch string) error {
	f.call = pushCall{workspace, url, sha, branch}
	f.calls++
	return nil
}

func TestGitHubForgeDelegatesImmutablePushToExplicitForkURL(t *testing.T) {
	pusher := &pusherFixture{}
	forge := GitHubForge{
		Runner: &sequenceRunner{out: [][]byte{[]byte("HTTP/2 404 Not Found\n\n{}")}},
		Pusher: pusher,
	}
	_, _, _, _, e := fixture(t, store.Paused)
	if err := forge.PushResult(context.Background(), e, "altruforge/"+e.RunID); err != nil {
		t.Fatal(err)
	}
	if pusher.call != (pushCall{e.Workspace, "https://github.com/" + e.Fork + ".git", e.ResultSHA, "altruforge/" + e.RunID}) {
		t.Fatalf("push parameters were not bound to the immutable commit and validated fork: %+v", pusher.call)
	}
}

func TestGitHubForgeOwnerPushResolvesIdentityPermissionAndNewBranchBeforeWrite(t *testing.T) {
	pusher := &pusherFixture{}
	runner := &sequenceRunner{out: [][]byte{
		[]byte("ok"),
		[]byte(`{"login":"owner","id":123}`),
		[]byte(`{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":123},"permissions":{"push":true}}`),
		[]byte("HTTP/2 404 Not Found\n\n"),
		[]byte(`[]`),
		[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`),
	}}
	forge := GitHubForge{Runner: runner, Pusher: pusher}
	_, _, _, _, e := fixture(t, store.Paused)
	e.Target = "owner"
	e.TargetOwnerID = 123
	e.BranchPrefix = "altruforge/"
	e.ActorLogin = "owner"
	e.Fork = "owner/repo"
	branch := branchFor(e)
	if err := forge.PushResult(context.Background(), e, branch); err != nil {
		t.Fatal(err)
	}
	if pusher.call.url != "https://github.com/owner/repo.git" || pusher.call.sha != e.ResultSHA || pusher.call.branch != branch {
		t.Fatalf("owner push did not use the authorized repository and immutable result: %+v", pusher.call)
	}
	if len(runner.calls) != 6 || strings.Join(runner.calls[4].args, " ") != "api repos/owner/repo/rulesets?per_page=100&page=1" ||
		runner.calls[5].args[1] != "graphql" {
		t.Fatalf("owner preflight did not resolve detailed protection metadata before push: %#v", runner.calls)
	}
}

func TestGitHubForgeOwnerPushRejectsCollisionBeforePusher(t *testing.T) {
	pusher := &pusherFixture{}
	runner := &sequenceRunner{out: [][]byte{
		[]byte("ok"),
		[]byte(`{"login":"owner","id":123}`),
		[]byte(`{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":123},"permissions":{"push":true}}`),
		[]byte("HTTP/2 200 OK\n\n{\"object\":{\"sha\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"}}"),
		[]byte(`[]`),
		[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`),
	}}
	forge := GitHubForge{Runner: runner, Pusher: pusher}
	_, _, _, _, e := fixture(t, store.Paused)
	e.Target, e.TargetOwnerID, e.BranchPrefix = "owner", 123, "altruforge/"
	e.ActorLogin, e.Fork = "owner", "owner/repo"
	if err := forge.PushResult(context.Background(), e, branchFor(e)); err == nil {
		t.Fatal("existing owner branch was accepted")
	}
	if pusher.call != (pushCall{}) {
		t.Fatalf("collision was detected after push: %+v", pusher.call)
	}
}

func TestGitHubForgeForkPushRejectsDifferentExistingHead(t *testing.T) {
	pusher := &pusherFixture{}
	runner := &sequenceRunner{out: [][]byte{
		[]byte("HTTP/2 200 OK\n\n{\"object\":{\"sha\":\"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa\"}}"),
	}}
	forge := GitHubForge{Runner: runner, Pusher: pusher}
	_, _, _, _, e := fixture(t, store.Paused)
	if err := forge.PushResult(context.Background(), e, branchFor(e)); err == nil {
		t.Fatal("fork publication adopted an existing branch with another immutable head")
	}
	if pusher.calls != 0 {
		t.Fatalf("fork collision reached pusher: %d pushes", pusher.calls)
	}
}

func TestGitHubForgeRecoversPushBeforeDraftCrashForOwnerAndFork(t *testing.T) {
	tests := []struct {
		name   string
		build  func(*Evidence)
		output [][]byte
	}{
		{
			name: "owner",
			build: func(e *Evidence) {
				e.Target, e.TargetOwnerID, e.BranchPrefix = "owner", e.ActorID, "altruforge/"
				e.ActorLogin, e.Fork = "owner", e.Repository
			},
			output: [][]byte{
				nil,
				[]byte("ok"), []byte(`{"login":"owner","id":123}`),
				[]byte(`{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":123},"permissions":{"push":true}}`),
				[]byte("HTTP/2 404 Not Found\n\n{}"), []byte(`[]`),
				[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`),
				nil,
				[]byte("ok"), []byte(`{"login":"owner","id":123}`),
				[]byte(`{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":123},"permissions":{"push":true}}`),
				[]byte("HTTP/2 200 OK\n\n{\"object\":{\"sha\":\"" + testResult + "\"}}"), []byte(`[]`),
				[]byte(`{"data":{"repository":{"branchProtectionRules":{"nodes":[]}}}}`),
				[]byte("ok"), []byte(`{"login":"owner","id":123}`),
				[]byte(`{"full_name":"owner/repo","clone_url":"https://github.com/owner/repo.git","default_branch":"main","visibility":"public","owner":{"login":"owner","id":123},"permissions":{"push":true}}`),
				[]byte("https://github.com/owner/repo/pull/8\n"),
			},
		},
		{
			name:  "fork",
			build: func(*Evidence) {},
			output: [][]byte{
				nil,
				[]byte("HTTP/2 404 Not Found\n\n{}"),
				nil,
				[]byte("HTTP/2 200 OK\n\n{\"object\":{\"sha\":\"" + testResult + "\"}}"),
				[]byte("https://github.com/owner/repo/pull/8\n"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, _, _, e := fixture(t, store.Paused)
			tt.build(&e)
			runner := &sequenceRunner{out: tt.output}
			pusher := &pusherFixture{}
			forge := GitHubForge{Runner: runner, Pusher: pusher}
			branch := branchFor(e)
			if _, found, err := forge.Find(context.Background(), e); err != nil || found {
				t.Fatalf("initial PR reconciliation: found=%t err=%v", found, err)
			}
			if err := forge.PushResult(context.Background(), e, branch); err != nil {
				t.Fatalf("initial immutable push: %v", err)
			}
			// Simulate process death at this boundary: the branch exists but no
			// Draft PR request has been sent yet.
			if _, found, err := forge.Find(context.Background(), e); err != nil || found {
				t.Fatalf("pre-recovery PR reconciliation: found=%t err=%v", found, err)
			}
			if err := forge.PushResult(context.Background(), e, branch); err != nil {
				t.Fatalf("same-run push reconciliation: %v", err)
			}
			pr, err := forge.CreateDraft(context.Background(), e, branch, "body")
			if err != nil || pr.Number != 8 || !pr.Draft {
				t.Fatalf("Draft creation after recovery: pr=%+v err=%v", pr, err)
			}
			if pusher.calls != 1 {
				t.Fatalf("recovery attempted another push: pushes=%d", pusher.calls)
			}
		})
	}
}

type configBoundaryRunner struct {
	delegate   execGitCommandRunner
	pushArgs   []string
	pushEnv    []string
	repoConfig []byte
}

func (r *configBoundaryRunner) Run(ctx context.Context, env []string, args ...string) ([]byte, error) {
	if slicesContains(args, "push") {
		r.pushArgs = append([]string(nil), args...)
		r.pushEnv = append([]string(nil), env...)
		for i := 0; i+1 < len(args); i++ {
			if args[i] == "-C" {
				r.repoConfig, _ = exec.Command("git", "config", "--file", filepath.Join(args[i+1], "config"),
					"--get-regexp", "^(credential\\.helper|url\\..*\\.insteadof|remote\\.contributor\\.url)$").CombinedOutput()
				break
			}
		}
		return []byte{}, nil
	}
	return r.delegate.Run(ctx, env, args...)
}

func TestExecGitPusherDoesNotUseWorkerGitRoutingOrCredentialConfig(t *testing.T) {
	workspace := filepath.Join(t.TempDir(), "worker repo")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v: %s", args, err, output)
		}
	}
	runGit("init", workspace)
	runGit("-C", workspace, "config", "user.name", "Fixture")
	runGit("-C", workspace, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	runGit("-C", workspace, "add", "README.md")
	runGit("-C", workspace, "commit", "-m", "fixture")
	sha := strings.TrimSpace(string(mustRunGit(t, "-C", workspace, "rev-parse", "HEAD")))

	sentinel := filepath.Join(t.TempDir(), "credential-helper-ran")
	runGit("-C", workspace, "config", "remote.contributor.url", "https://attacker.invalid/redirect.git")
	runGit("-C", workspace, "config", "url.https://attacker.invalid/.insteadOf", "https://github.com/")
	runGit("-C", workspace, "config", "credential.helper", "!touch "+sentinel)
	runner := &configBoundaryRunner{}
	pusher := ExecGitPusher{Runner: runner}
	if err := pusher.Push(context.Background(), workspace, "https://contributor/renamed-repo.git", sha, "altruforge/run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sentinel); !os.IsNotExist(err) {
		t.Fatalf("workspace credential helper executed or sentinel stat failed: %v", err)
	}
	joined := strings.Join(runner.pushArgs, " ")
	for _, expected := range []string{"https://contributor/renamed-repo.git", sha + ":refs/heads/altruforge/run_", "--force-with-lease=refs/heads/altruforge/run_"} {
		if !strings.Contains(joined, expected) {
			t.Fatalf("isolated push omitted explicit destination/result %q: %s", expected, joined)
		}
	}
	if strings.Contains(joined, "contributor "+sha) || strings.Contains(joined, "--force ") || !slicesContains(runner.pushEnv, "GIT_CONFIG_NOSYSTEM=1") {
		t.Fatalf("isolated push inherited a remote alias or system config: args=%q env=%v", joined, runner.pushEnv)
	}
	if strings.Contains(string(runner.repoConfig), "attacker.invalid") || strings.Contains(string(runner.repoConfig), "touch "+sentinel) {
		t.Fatalf("worker routing or credential configuration leaked into publisher repository: %s", runner.repoConfig)
	}
	if home := os.Getenv("HOME"); home != "" && !slicesContains(runner.pushEnv, "HOME="+home) {
		t.Fatal("isolated Git environment hid the user's supported GitHub CLI credential store")
	}
}

func TestExecGitPusherCreateOnlyLeaseRejectsBranchCollision(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	remote := filepath.Join(root, "target.git")
	mustRunGit(t, "init", "-b", "main", workspace)
	mustRunGit(t, "init", "--bare", remote)
	mustRunGit(t, "-C", workspace, "config", "user.name", "Fixture")
	mustRunGit(t, "-C", workspace, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("first\n"), 0600); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, "-C", workspace, "add", "README.md")
	mustRunGit(t, "-C", workspace, "commit", "-m", "first")
	first := strings.TrimSpace(string(mustRunGit(t, "-C", workspace, "rev-parse", "HEAD")))
	branch := "altruforge/run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	pusher := ExecGitPusher{}
	if err := pusher.Push(context.Background(), workspace, remote, first, branch); err != nil {
		t.Fatalf("create-only initial push failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("second\n"), 0600); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, "-C", workspace, "commit", "-am", "second")
	second := strings.TrimSpace(string(mustRunGit(t, "-C", workspace, "rev-parse", "HEAD")))
	if err := pusher.Push(context.Background(), workspace, remote, second, branch); err == nil {
		t.Fatal("create-only push updated an existing publication branch")
	}
	actual := strings.TrimSpace(string(mustRunGit(t, "--git-dir", remote, "rev-parse", "refs/heads/"+branch)))
	if actual != first {
		t.Fatalf("existing branch changed after rejected collision: got %s want %s", actual, first)
	}
}

func TestExecGitPusherCancellationBoundsGitTransportAndPipeWait(t *testing.T) {
	// The Docker allow-list executor forces HTTP(S) through its proxy and sets
	// NO_PROXY empty. This test's HTTP endpoint is inside the same worker's
	// loopback namespace, so bypass only that namespace rather than sending the
	// local cancellation fixture to the external egress proxy.
	t.Setenv("NO_PROXY", "localhost,127.0.0.1,::1")
	t.Setenv("no_proxy", "localhost,127.0.0.1,::1")
	workspace := filepath.Join(t.TempDir(), "worker repo")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, "init", workspace)
	mustRunGit(t, "-C", workspace, "config", "user.name", "Fixture")
	mustRunGit(t, "-C", workspace, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	mustRunGit(t, "-C", workspace, "add", "README.md")
	mustRunGit(t, "-C", workspace, "commit", "-m", "fixture")
	sha := strings.TrimSpace(string(mustRunGit(t, "-C", workspace, "rev-parse", "HEAD")))

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer func() {
		close(release)
		server.Close()
	}()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- (ExecGitPusher{}).Push(ctx, workspace, server.URL+"/contributor/repo.git", sha, "altruforge/run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	}()
	startupGuard := time.NewTimer(15 * time.Second)
	defer startupGuard.Stop()
	select {
	case <-started:
	case err := <-done:
		t.Fatalf("push exited before reaching stalled HTTP transport: %v", err)
	case <-startupGuard.C:
		cancel()
		t.Fatal("Git did not reach stalled HTTP transport within the 15-second startup guard")
	}

	// Do not charge local clone, commit resolution, or helper startup against the
	// cancellation bound. Begin cancellation only after the server confirms the
	// transport is live, then keep its handler blocked until Push returns.
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled push unexpectedly succeeded")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("canceled Git push exceeded the 5-second cleanup bound while HTTP response remained stalled")
	}
}

func mustRunGit(t *testing.T, args ...string) []byte {
	t.Helper()
	output, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v failed: %v: %s", args, err, output)
	}
	return output
}

func slicesContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestGitHubForgeCreatesOnlyDraftForContributorHead(t *testing.T) {
	runner := &commandFixture{out: []byte("https://github.com/owner/repo/pull/8\n")}
	forge := GitHubForge{Runner: runner}
	_, _, _, _, e := fixture(t, store.Paused)
	pr, err := forge.CreateDraft(context.Background(), e, "altruforge/"+e.RunID, "body")
	if err != nil {
		t.Fatal(err)
	}
	if pr.Number != 8 || pr.URL != "https://github.com/owner/repo/pull/8" || !pr.Draft || pr.HeadSHA != e.ResultSHA {
		t.Fatalf("created PR evidence=%+v", pr)
	}
	joined := strings.Join(runner.calls[0].args, " ")
	for _, required := range []string{"pr create", "--repo owner/repo", "--head contributor:altruforge/" + e.RunID, "--base main", "--draft", "--body body"} {
		if !strings.Contains(joined, required) {
			t.Fatalf("gh command lacks %q: %s", required, joined)
		}
	}
	if strings.Contains(joined, "--auto") {
		t.Fatalf("auto-merge flag unexpectedly present: %s", joined)
	}
}

func TestGitHubForgeFindValidatesStableMarkersAndExactHead(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	runner := &commandFixture{out: []byte(`{"number":8,"url":"https://github.com/owner/repo/pull/8","state":"open","draft":true,"body":"<!-- altruforge-run:` + e.RunID + ` -->\n<!-- altruforge-task:` + e.TaskID + ` -->","head":{"sha":"` + e.ResultSHA + `","ref":"altruforge/` + e.RunID + `","repo":"contributor/repo"},"base":{"ref":"main","repo":"owner/repo"}}`)}
	forge := GitHubForge{Runner: runner}
	pr, found, err := forge.Find(context.Background(), e)
	if err != nil || !found || pr.Number != 8 {
		t.Fatalf("find result=%+v found=%t err=%v", pr, found, err)
	}
	if !strings.Contains(strings.Join(runner.calls[0].args, " "), "head=contributor:altruforge/"+e.RunID) {
		t.Fatalf("PR lookup used a non-GitHub owner:branch head filter: %v", runner.calls[0].args)
	}
}

func TestGitHubForgeFindsClosedPRForRunInsteadOfTreatingItAsAbsent(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	e.Fork = "contributor/renamed-repo"
	runner := &commandFixture{out: []byte(`{"number":8,"url":"https://github.com/owner/repo/pull/8","state":"closed","merged":false,"draft":true,"body":"<!-- altruforge-run:` + e.RunID + ` -->\n<!-- altruforge-task:` + e.TaskID + ` -->","head":{"sha":"` + e.ResultSHA + `","ref":"altruforge/` + e.RunID + `","repo":"contributor/renamed-repo"},"base":{"ref":"main","repo":"owner/repo"}}`)}
	forge := GitHubForge{Runner: runner}
	pr, found, err := forge.Find(context.Background(), e)
	if err != nil || !found || pr.State != "closed" {
		t.Fatalf("closed publication was not reconciled: pr=%+v found=%t err=%v", pr, found, err)
	}
	if !strings.Contains(strings.Join(runner.calls[0].args, " "), "state=all") {
		t.Fatalf("lookup omitted closed PRs: %v", runner.calls[0].args)
	}
}

func TestGitHubForgeRejectsUnexpectedPushBranchAndCreateURL(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	runner := &commandFixture{out: []byte("https://github.com/attacker/repo/pull/8")}
	forge := GitHubForge{Runner: runner}
	if err := forge.PushResult(context.Background(), e, "wrong-branch"); err == nil {
		t.Fatal("wrong branch accepted")
	}
	if _, err := forge.CreateDraft(context.Background(), e, "altruforge/"+e.RunID, "body"); err == nil {
		t.Fatal("foreign PR URL accepted")
	}
	runner.err = errors.New("network failure")
	if _, _, err := forge.Find(context.Background(), e); err == nil {
		t.Fatal("GitHub API failure hidden")
	}
}
