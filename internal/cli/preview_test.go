package cli

import (
	"bytes"
	"errors"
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
		{source: "coordinator", err: "invalid lease state token=secret", code: 5, want: "malformed"},
	} {
		err := classifyPreviewReadError(test.source, errors.New(test.err))
		if ExitCode(err) != test.code || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "secret") {
			t.Fatalf("classify %s %q => %v (code %d)", test.source, test.err, err, ExitCode(err))
		}
	}
}
