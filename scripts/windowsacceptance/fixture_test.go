package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lephiziel/altruforge/internal/coordinator"
)

func testFixturePull(number int) fixturePull {
	task, run, head := fixtureIdentity(number)
	p := fixturePull{Number: number, State: "open", Draft: true, User: fixtureUser{Login: "Lephiziel", ID: 177397428}}
	p.Head.SHA, p.Head.Ref, p.Head.Repo.FullName = head, "altruforge/"+run, "Lephiziel/test"
	p.Base.SHA, p.Base.Ref, p.Base.Repo.FullName = fixtureBase, "main", "SkinyFlash/test"
	p.Body = "<!-- altruforge-run:" + run + " -->\n<!-- altruforge-task:" + task + " -->"
	return p
}

func testFixtureState() coordinator.State {
	s := coordinator.EmptyState()
	task, run, head := fixtureIdentity(6)
	s.Published[6] = coordinator.PullRequest{Number: 6, TaskID: task, RunID: run, ResultCommit: head,
		HolderUserID: 177397428, BaseSHA: fixtureBase, BaseRef: "main", PolicyDigest: fixturePolicy}
	return s
}

func testWindowsIssue() fixtureIssue {
	i := fixtureIssue{Number: 4, State: "open", Title: fixtureTitle, Body: fixtureBody, User: fixtureUser{Login: "Lephiziel", ID: 177397428}}
	i.Labels = append(i.Labels, struct{ Name string }{"agent-ready"})
	return i
}

func TestHistoricalFixtureMaintenanceRejectsChangedOwnershipAndIdentity(t *testing.T) {
	for _, number := range []int{5, 6} {
		p := testFixturePull(number)
		if !knownFixturePull(p, number) {
			t.Fatal("frozen fixture rejected")
		}
		for _, change := range []func(*fixturePull){
			func(p *fixturePull) { p.User.ID++ },
			func(p *fixturePull) { p.User.Login = "other" },
			func(p *fixturePull) { p.Head.SHA = strings.Repeat("a", 40) },
			func(p *fixturePull) { p.Head.Repo.FullName = "other/test" },
			func(p *fixturePull) { p.Base.Ref = "other" },
			func(p *fixturePull) { p.Draft = false },
			func(p *fixturePull) { p.Merged = true },
			func(p *fixturePull) { p.Body += "\n<!-- altruforge-run:run_" + strings.Repeat("a", 32) + " -->" },
		} {
			bad := p
			change(&bad)
			if knownFixturePull(bad, number) {
				t.Fatal("changed fixture allowed maintenance")
			}
		}
	}
}

func TestFrozenSelectionExcludesOnlyThePreservedPublishedLinuxTask(t *testing.T) {
	s := testFixtureState()
	windows := testWindowsIssue()
	issues := []fixtureIssue{{Number: 1, State: "open"}, windows}
	if !frozenFixtureQueue(issues, s) {
		t.Fatal("published Linux task incorrectly counted as another eligible task")
	}
	if frozenFixtureQueue(append(issues, fixtureIssue{Number: 8}), s) ||
		frozenFixtureQueue([]fixtureIssue{windows, windows}, s) {
		t.Fatal("unexpected or repeated candidate accepted")
	}
	bad := windows
	bad.Body = "changed acceptance criteria"
	if frozenFixtureQueue([]fixtureIssue{bad}, s) {
		t.Fatal("criteria changed after freeze")
	}
	bad = windows
	bad.Labels = nil
	if frozenFixtureQueue([]fixtureIssue{bad}, s) {
		t.Fatal("unlabelled task accepted")
	}
	delete(s.Published, 6)
	if frozenFixtureQueue(issues, s) {
		t.Fatal("unpublished Linux task incorrectly excluded")
	}
	s = testFixtureState()
	s.Reservations["github:SkinyFlash/test#4"] = coordinator.Lease{}
	if frozenFixtureQueue(issues, s) {
		t.Fatal("occupied task accepted")
	}
	s = testFixtureState()
	s.Published[9] = coordinator.PullRequest{}
	if frozenFixtureQueue(issues, s) {
		t.Fatal("unexpected publication accepted")
	}
}

func TestCoordinatorRetryIsBoundToTheKnownHistoricalCloseEvent(t *testing.T) {
	_, _, head := fixtureIdentity(5)
	run := fixtureCoordinatorRun{ID: 50571493029, Path: ".github/workflows/altruforge-coordinator.yml",
		Event: "pull_request_target", HeadSHA: head, Actor: fixtureUser{Login: "Lephiziel", ID: 177397428}}
	if !knownClosureRun(run) {
		t.Fatal("known historical run rejected")
	}
	for _, change := range []func(*fixtureCoordinatorRun){
		func(r *fixtureCoordinatorRun) { r.ID++ },
		func(r *fixtureCoordinatorRun) { r.Path = ".github/workflows/other.yml" },
		func(r *fixtureCoordinatorRun) { r.Event = "pull_request" },
		func(r *fixtureCoordinatorRun) { r.HeadSHA = strings.Repeat("a", 40) },
		func(r *fixtureCoordinatorRun) { r.Actor.ID++ },
		func(r *fixtureCoordinatorRun) { r.Actor.Login = "other" },
	} {
		bad := run
		change(&bad)
		if knownClosureRun(bad) {
			t.Fatal("unrelated workflow allowed to retry")
		}
	}
}

func TestHistoricalCloseReplayIsDurablySingleUseAcrossRequests(t *testing.T) {
	root := t.TempDir()
	t.Setenv("LOCALAPPDATA", root)
	r := &report{Source: strings.Repeat("a", 40), URL: "https://github.com/Lephiziel/altruforge/actions/runs/1"}
	if !claimCloseReplay(r) {
		t.Fatal("first close replay receipt failed")
	}
	path := filepath.Join(root, "Altruforge", "acceptance-receipts", "historical-pr5-close-event.json")
	data, err := os.ReadFile(path)
	var saved map[string]string
	if err != nil || json.Unmarshal(data, &saved) != nil || saved["source_sha"] != r.Source || saved["workflow_run"] != r.URL {
		t.Fatal("receipt did not record the originating immutable source and workflow")
	}
	r.Source = strings.Repeat("b", 40)
	if claimCloseReplay(r) {
		t.Fatal("another request could repeat the close replay")
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(data) {
		t.Fatal("a repeated request overwrote the spent receipt")
	}
	t.Setenv("LOCALAPPDATA", "relative")
	if claimCloseReplay(r) {
		t.Fatal("relative receipt directory accepted")
	}
}
