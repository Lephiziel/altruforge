package publish

import (
	"context"
	"errors"
	"strings"
	"testing"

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

func (f *commandFixture) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, commandCall{name: name, args: append([]string(nil), args...)})
	return f.out, f.err
}

func TestGitHubForgePushesExactCommitToDeterministicForkBranch(t *testing.T) {
	runner := &commandFixture{}
	forge := GitHubForge{Git: runner}
	_, _, _, _, e := fixture(t, store.Paused)
	if err := forge.PushResult(context.Background(), e, "altruforge/"+e.RunID); err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 {
		t.Fatalf("git calls=%d", len(runner.calls))
	}
	call := runner.calls[0]
	joined := strings.Join(call.args, " ")
	if call.name != "git" || !strings.Contains(joined, e.Workspace) ||
		!strings.Contains(joined, "-c core.hooksPath=") ||
		!strings.Contains(joined, "contributor "+e.ResultSHA+":refs/heads/altruforge/"+e.RunID) {
		t.Fatalf("push was not bound to immutable commit and branch: %s %v", call.name, call.args)
	}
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
	runner := &commandFixture{out: []byte(`{"number":8,"url":"https://github.com/owner/repo/pull/8","draft":true,"body":"<!-- altruforge-run:` + e.RunID + ` -->\n<!-- altruforge-task:` + e.TaskID + ` -->","head":{"sha":"` + e.ResultSHA + `","ref":"altruforge/` + e.RunID + `","repo":"contributor/repo"},"base":{"ref":"main","repo":"owner/repo"}}`)}
	forge := GitHubForge{Runner: runner}
	pr, found, err := forge.Find(context.Background(), e)
	if err != nil || !found || pr.Number != 8 {
		t.Fatalf("find result=%+v found=%t err=%v", pr, found, err)
	}
	if !strings.Contains(strings.Join(runner.calls[0].args, " "), "head=contributor:altruforge/"+e.RunID) {
		t.Fatalf("PR lookup used a non-GitHub owner:branch head filter: %v", runner.calls[0].args)
	}
}

func TestGitHubForgeRejectsUnexpectedPushBranchAndCreateURL(t *testing.T) {
	_, _, _, _, e := fixture(t, store.Paused)
	runner := &commandFixture{out: []byte("https://github.com/attacker/repo/pull/8")}
	forge := GitHubForge{Runner: runner, Git: runner}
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
