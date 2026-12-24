package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/task"
	"github.com/spf13/cobra"
)

type previewReaderFunc func(*cobra.Command, string) (previewSnapshot, error)

func (f previewReaderFunc) ReadPreview(cmd *cobra.Command, repository string) (previewSnapshot, error) {
	return f(cmd, repository)
}

func TestPreviewReadOnlyPresentationAndCapacity(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	policy := manifest.Manifest{
		Enabled: true,
		Project: manifest.Project{Repository: "owner/repo"},
		Tasks:   manifest.Tasks{Source: "github_issues", Selection: "agent_ranked", MaxActiveLeases: 2, MaxOpenPullRequests: 2},
		Limits:  manifest.Limits{MaxDurationSeconds: 1800},
		Policy:  manifest.PathPolicy{AllowedPaths: []string{"internal/**"}},
		Checks:  []manifest.Check{{ID: "unit", Required: true}},
	}
	state := coordinator.EmptyState()
	state.Leases["github:owner/repo#8"] = coordinator.Lease{TaskID: "github:owner/repo#8", ExpiresAt: now.Add(time.Hour)}
	state.Published[2] = coordinator.PullRequest{TaskID: "github:owner/repo#7"}
	readerCalls := 0
	reader := previewReaderFunc(func(_ *cobra.Command, _ string) (previewSnapshot, error) {
		readerCalls++
		return previewSnapshot{
			Policy: policy, Base: strings.Repeat("d", 40), Revision: strings.Repeat("a", 40), Now: now, State: state,
			Issues: []task.Candidate{
				{Number: 11, State: "open", Created: now, Body: "private body token=secret\n\x1b", Labels: nil},
				{Number: 12, State: "open", Created: now.Add(time.Second), Body: "## Acceptance Criteria\n- Safe task"},
			},
		}, nil
	})
	var human bytes.Buffer
	cmd := newPreviewCommandWithReader(reader, new(bool))
	cmd.SetOut(&human)
	if err := cmd.RunE(cmd, []string{"owner/repo"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(human.String(), "Remaining capacity: 1 lease slots, 1 open-PR slots") ||
		!strings.Contains(human.String(), "[12]") ||
		strings.Contains(human.String(), "private body") || strings.Contains(human.String(), "secret") {
		t.Fatalf("unsafe or incomplete preview: %q", human.String())
	}
	if readerCalls != 1 {
		t.Fatalf("snapshot reads = %d, want one", readerCalls)
	}
}

func TestPreviewDisabledAndFullSnapshots(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*previewSnapshot)
		want string
	}{
		{name: "disabled", edit: func(s *previewSnapshot) { s.Policy.Enabled = false }, want: "Project is disabled"},
		{name: "occupied", edit: func(s *previewSnapshot) {
			s.State.Leases["one"] = coordinator.Lease{TaskID: "one", ExpiresAt: s.Now.Add(time.Hour)}
		}, want: "capacity is full"},
		{name: "empty", edit: func(s *previewSnapshot) { s.Issues = nil }, want: "No eligible issues"},
	} {
		t.Run(test.name, func(t *testing.T) {
			snapshot := previewSnapshot{
				Policy: manifest.Manifest{Enabled: true, Project: manifest.Project{Repository: "owner/repo"},
					Tasks:  manifest.Tasks{Source: "github_issues", Selection: "oldest_first", MaxActiveLeases: 1, MaxOpenPullRequests: 1},
					Limits: manifest.Limits{MaxDurationSeconds: 1800}},
				Base: strings.Repeat("e", 40), Revision: strings.Repeat("b", 40), Now: time.Now().UTC(), State: coordinator.EmptyState(),
				Issues: []task.Candidate{{Number: 1, State: "open", Body: "## Acceptance Criteria\n- Do work"}},
			}
			test.edit(&snapshot)
			reader := previewReaderFunc(func(*cobra.Command, string) (previewSnapshot, error) { return snapshot, nil })
			var out bytes.Buffer
			cmd := newPreviewCommandWithReader(reader, new(bool))
			cmd.SetOut(&out)
			if err := cmd.RunE(cmd, []string{"owner/repo"}); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), test.want) {
				t.Fatalf("output %q does not explain %q", out.String(), test.want)
			}
		})
	}
}

func TestPreviewJSONAndStaleSnapshotDoesNotClaim(t *testing.T) {
	policy := manifest.Manifest{Enabled: true, Project: manifest.Project{Repository: "owner/repo"}, Tasks: manifest.Tasks{Source: "github_issues", Selection: "oldest_first", MaxActiveLeases: 1, MaxOpenPullRequests: 1}, Limits: manifest.Limits{MaxDurationSeconds: 1800}}
	readCount := 0
	reader := previewReaderFunc(func(*cobra.Command, string) (previewSnapshot, error) {
		readCount++
		state := coordinator.EmptyState()
		if readCount > 1 {
			state.Leases["github:owner/repo#1"] = coordinator.Lease{TaskID: "github:owner/repo#1", ExpiresAt: time.Now().Add(time.Hour)}
		}
		return previewSnapshot{Policy: policy, Base: strings.Repeat("f", 40), Revision: strings.Repeat("c", 40), Now: time.Now().UTC(), State: state,
			Issues: []task.Candidate{{Number: 1, State: "open", Body: "## Acceptance Criteria\n- Work"}}}, nil
	})
	var out bytes.Buffer
	jsonMode := true
	cmd := newPreviewCommandWithReader(reader, &jsonMode)
	cmd.SetOut(&out)
	jsonMode = true
	if err := cmd.RunE(cmd, []string{"owner/repo"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"eligible_issues":[1]`) || !strings.Contains(out.String(), `"base_revision"`) {
		t.Fatalf("unexpected JSON output: %q", out.String())
	}
	// A second independent snapshot is occupied. No claim interface is present
	// in previewReader and it reports no eligible issue.
	snapshot, err := reader.ReadPreview(cmd, "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	summary, err := task.FilterCandidates("owner/repo", snapshot.Issues, nil, snapshot.State, snapshot.Now, snapshot.Policy)
	if err != nil || len(summary.Candidates) != 0 {
		t.Fatalf("fresh snapshot did not revalidate occupied issue: %+v, %v", summary, err)
	}
	if readCount != 2 {
		t.Fatalf("reads = %d", readCount)
	}
}

func TestPreviewReadFailuresAreRedactedAndDistinct(t *testing.T) {
	for _, test := range []struct {
		source string
		err    string
		code   int
		want   string
	}{
		{source: "issues", err: "GitHub API returned HTTP 403 with secret-body", code: 4, want: "read access"},
		{source: "issues", err: "pagination exceeded the maximum", code: 5, want: "pagination was incomplete"},
		{source: "project policy", err: "GitHub API returned HTTP 404", code: 2, want: "policy or declared instruction"},
		{source: "coordinator", err: "invalid lease state token=secret", code: 5, want: "malformed"},
	} {
		err := classifyPreviewReadError(test.source, errors.New(test.err))
		if ExitCode(err) != test.code || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("classify %s %q => %v (code %d)", test.source, test.err, err, ExitCode(err))
		}
	}
}

type strictReadOnlyRunner struct {
	t     *testing.T
	calls []string
}

func (r *strictReadOnlyRunner) Run(_ context.Context, executable string, args ...string) ([]byte, error) {
	if executable != "gh" || len(args) == 0 || args[0] != "api" {
		return nil, fmt.Errorf("strict preview transport rejected command %q %q", executable, strings.Join(args, " "))
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-X") || arg == "--method" || strings.HasPrefix(arg, "--method=") ||
			strings.HasPrefix(arg, "-f") || strings.HasPrefix(arg, "--field") ||
			strings.HasPrefix(arg, "--raw-field") || strings.HasPrefix(arg, "--input") {
			return nil, fmt.Errorf("strict preview transport rejected method override")
		}
	}
	r.calls = append(r.calls, strings.Join(args, " "))
	target := ""
	for _, arg := range args[1:] {
		if strings.HasPrefix(arg, "repos/") {
			target = arg
		}
	}
	switch {
	case target == "repos/owner/repo":
		return []byte(`{"full_name":"owner/repo","default_branch":"main","private":false,"visibility":"public"}`), nil
	case target == "repos/owner/repo/commits/main":
		return []byte(strings.Repeat("a", 40)), nil
	case strings.HasPrefix(target, "repos/owner/repo/contents/.altruforge/project.yaml?ref="):
		return encodedFile(r.t, strings.ReplaceAll(testProjectPolicy(r.t), "example/project", "owner/repo")), nil
	case strings.HasPrefix(target, "repos/owner/repo/contents/instructions%23v2.md?ref="):
		return encodedFile(r.t, "Instructions only. Never execute this file."), nil
	case strings.HasPrefix(target, "repos/owner/repo/contents/.altruforge/instructions.md?ref="):
		return encodedFile(r.t, "Additional read-only fixture instructions."), nil
	case strings.HasPrefix(target, "repos/owner/repo/issues?"):
		return []byte(`{"number":7,"state":"open","title":"private title","body":"## Acceptance Criteria\n- fixture body must not leak","labels":[],"created_at":"2026-12-24T00:00:00Z"}`), nil
	case strings.HasPrefix(target, "repos/owner/repo/pulls?"):
		return nil, nil
	default:
		return nil, fmt.Errorf("strict preview transport rejected unexpected API path")
	}
}

func encodedFile(t *testing.T, content string) []byte {
	t.Helper()
	payload, err := json.Marshal(map[string]string{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString([]byte(content))})
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func testProjectPolicy(t *testing.T) string {
	t.Helper()
	content, err := os.ReadFile("../../examples/project.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return strings.Replace(string(content), "- AGENTS.md", "- instructions#v2.md", 1)
}

type strictReadOnlyBackend struct {
	reads int
}

func (b *strictReadOnlyBackend) Read(context.Context) (coordinator.State, string, time.Time, error) {
	b.reads++
	return coordinator.EmptyState(), strings.Repeat("b", 40), time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC), nil
}

func (b *strictReadOnlyBackend) CompareAndSwap(context.Context, string, coordinator.State) (string, error) {
	panic("preview attempted a coordinator write")
}

func TestGitHubPreviewReaderIsStrictlyReadOnlyAndCreatesNoWorkspace(t *testing.T) {
	runner := &strictReadOnlyRunner{t: t}
	backend := &strictReadOnlyBackend{}
	cmd := &cobra.Command{}
	snapshot, err := (githubPreviewReader{runner: runner, backend: backend}).ReadPreview(cmd, "owner/repo")
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Policy.Enabled {
		t.Fatal("disabled policy was not preserved in preview snapshot")
	}
	if len(snapshot.Issues) != 1 || backend.reads != 1 || len(runner.calls) != 7 {
		t.Fatalf("unexpected read-only observations: issue_count=%d backend_reads=%d GitHub reads=%d calls=%v", len(snapshot.Issues), backend.reads, len(runner.calls), runner.calls)
	}
	foundEscapedPath := false
	for _, call := range runner.calls {
		if strings.Contains(call, "instructions%23v2.md?ref="+strings.Repeat("a", 40)) {
			foundEscapedPath = true
		}
	}
	if !foundEscapedPath {
		t.Fatalf("instruction path was not escaped before the pinned ref query: %v", runner.calls)
	}
	// Runner permits only gh api requests without a method override. Backend
	// deliberately panics on CAS. Neither interface exposes run, rank, model,
	// Docker, fork, comment, workspace, or target execution operations.
	if !strings.Contains(snapshot.Issues[0].Body, "fixture body") {
		t.Fatal("fixture issue payload was not loaded for eligibility filtering")
	}
}

func TestPreviewEscapesControlsInEveryDisplayedPolicyPath(t *testing.T) {
	policy := manifest.Manifest{
		Enabled: true,
		Project: manifest.Project{Repository: "owner/repo"},
		Tasks:   manifest.Tasks{Source: "github_issues", Selection: "oldest_first", MaxActiveLeases: 1, MaxOpenPullRequests: 1},
		Limits:  manifest.Limits{MaxDurationSeconds: 30, MaxAttempts: 1},
		Policy: manifest.PathPolicy{
			AllowedPaths: []string{"src/\x07allowed"},
			DeniedPaths:  []string{".github/\x1b]8;;https://example.invalid\x07"},
		},
	}
	reader := previewReaderFunc(func(*cobra.Command, string) (previewSnapshot, error) {
		return previewSnapshot{Policy: policy, Base: strings.Repeat("a", 40), Revision: strings.Repeat("b", 40), Now: time.Now().UTC(), State: coordinator.EmptyState()}, nil
	})
	var out bytes.Buffer
	cmd := newPreviewCommandWithReader(reader, new(bool))
	cmd.SetOut(&out)
	if err := cmd.RunE(cmd, []string{"owner/repo"}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.ContainsAny(text, "\x07\x1b") || !strings.Contains(text, `src/\u0007allowed`) ||
		!strings.Contains(text, `\u001b]8;;https://example.invalid\u0007`) {
		t.Fatalf("policy controls were not rendered inert: %q", text)
	}
	if !strings.Contains(text, "run duration 30 seconds") {
		t.Fatalf("valid 30-second budget was rejected or omitted: %q", text)
	}
}
