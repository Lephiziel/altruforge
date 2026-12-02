package task

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

type recordingRunner struct {
	calls   [][]string
	outputs [][]byte
	err     error
}

func TestGitHubSourceLiveReadOnly(t *testing.T) {
	if os.Getenv("ALTRUFORGE_GITHUB_TASK_SOURCE_TEST") != "1" {
		t.Skip("set ALTRUFORGE_GITHUB_TASK_SOURCE_TEST=1 to exercise read-only GitHub issue/PR discovery")
	}
	source := GitHubSource{Repository: "Lephiziel/altruforge"}
	issues, err := source.ListIssues(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	pulls, err := source.OpenHarnessPRTasks(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("read %d issue records and %d open harness PR task markers from GitHub", len(issues), len(pulls))
}

func (r *recordingRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	if r.err != nil {
		return nil, r.err
	}
	if len(r.outputs) == 0 {
		return nil, nil
	}
	out := r.outputs[0]
	r.outputs = r.outputs[1:]
	return out, nil
}

func TestGitHubSourceParsesPaginatedIssuesAndHarnessPRMarkers(t *testing.T) {
	runID := "run_0123456789abcdef0123456789abcdef"
	runner := &recordingRunner{outputs: [][]byte{
		[]byte(`{"number":4,"state":"open","title":"Unicode issue 🧭","body":"## Acceptance Criteria\n- [ ] Keep policy fixed.\n","labels":["agent-ready"],"created_at":"2026-11-01T10:00:00Z"}` + "\n" + `{"number":5,"state":"closed","title":"closed","body":"","labels":[],"created_at":"2026-11-02T10:00:00Z"}`),
		[]byte(`{"body":"<!-- altruforge-run:` + runID + ` -->\n<!-- altruforge-task:github:owner/repo#4 -->\n<!-- altruforge-run:` + runID + ` -->\n<!-- altruforge-task:github:owner/repo#4 -->"}` + "\n" + `{"body":"ordinary PR"}` + "\n" + `{"body":"<!-- altruforge-run:` + runID + ` -->\n<!-- altruforge-task:github:owner/repo#4 -->\n<!-- altruforge-run:run_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -->"}`),
	}}
	source := GitHubSource{Repository: "owner/repo", Runner: runner}
	issues, err := source.ListIssues(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 2 || issues[0].Number != 4 || issues[0].Title != "Unicode issue 🧭" || issues[0].State != "open" || issues[0].Created.IsZero() {
		t.Fatalf("issue response decoded incorrectly: %#v", issues)
	}
	if !strings.Contains(strings.Join(runner.calls[0], " "), "--paginate") || !strings.Contains(strings.Join(runner.calls[0], " "), "has(\"pull_request\")") {
		t.Fatalf("issue lookup did not paginate and exclude PR objects: %#v", runner.calls[0])
	}
	pulls, err := source.OpenHarnessPRTasks(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(pulls) != 1 || !pulls["github:owner/repo#4"] {
		t.Fatalf("harness PR markers were not recognized: %#v", pulls)
	}
	if !strings.Contains(strings.Join(runner.calls[1], " "), "pulls?state=open") {
		t.Fatalf("open PR lookup used wrong endpoint: %#v", runner.calls[1])
	}
}

func TestGitHubSourceFailsClosedOnMalformedOrOversizedResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		output []byte
	}{
		{name: "malformed", output: []byte("not-json")},
		{name: "invalid-state", output: []byte(`{"number":1,"state":"unknown","title":"x","body":"","labels":[],"created_at":"2026-11-01T00:00:00Z"}`)},
		{name: "oversized-body", output: []byte(`{"number":1,"state":"open","title":"x","body":"` + strings.Repeat("x", (1<<20)+1) + `","labels":[],"created_at":"2026-11-01T00:00:00Z"}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := (GitHubSource{Repository: "owner/repo", Runner: &recordingRunner{outputs: [][]byte{tc.output}}}).ListIssues(context.Background())
			if err == nil {
				t.Fatal("invalid GitHub response was accepted")
			}
		})
	}
	if _, err := (GitHubSource{Repository: "owner/repo;echo", Runner: &recordingRunner{}}).ListIssues(context.Background()); err == nil {
		t.Fatal("invalid repository slug reached gh")
	}
	denied := errors.New("network failure")
	if _, err := (GitHubSource{Repository: "owner/repo", Runner: &recordingRunner{err: denied}}).ListIssues(context.Background()); !errors.Is(err, denied) {
		t.Fatalf("source hid the typed runner failure: %v", err)
	}
}
