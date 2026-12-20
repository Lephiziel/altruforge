package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
)

const fixtureBase = "6bbd113b14286c49027edae4211e44d52345c049"
const fixturePolicy = "sha256:bc87c90b059c264f7728f1811630b55014d73f497c5538d164ef1a926ec2e541"
const fixtureMarker = "altruforge-windows-wsl2-acceptance-20261220"
const fixtureTitle = "Windows WSL2 task-to-Draft-PR acceptance fixture"
const legacyIssueTitle = "MVP-12 clean lost-response integration fixture"
const legacyIssueBody = "Second disposable publication fixture to exercise a clean live lost-response retry. Only README.md may change; this issue is not a request for production feature work.\n\n## Acceptance Criteria\n- README.md includes the exact second MVP-12 publication marker.\n"

var fixtureBody = strings.Join([]string{
	"This is a disposable native Windows/WSL2 acceptance fixture for Altruforge. It is not production feature work. The authorized contribution changes README.md only, using at most 1200 seconds and one implementation attempt.",
	"",
	"## Acceptance Criteria",
	"- README.md contains the exact standalone line `" + fixtureMarker + "` exactly once.",
	"- Preserve the existing README content apart from adding that line. Change no other file, project policy, workflow, dependency or test.",
	"- Run the existing fixture-check without changing it and include its actual result in the handoff.",
	"- Create exactly one Draft PR targeting SkinyFlash/test from the contributor-owned fork. Do not merge it or publish a release.",
	"",
	"## Fixture history",
	"This issue previously served the MVP-12 lost-publication-response test, recorded in PR #5. That historical PR and its commits remain available; the current criteria above are frozen before the Windows run.",
	"",
}, "\n")

type fixtureUser struct {
	Login string
	ID    int64
}
type fixtureRepo struct {
	FullName string `json:"full_name"`
}
type fixturePull struct {
	Number        int
	State, Body   string
	Draft, Merged bool
	User          fixtureUser
	Head, Base    struct {
		SHA, Ref string
		Repo     fixtureRepo
	}
}
type fixtureIssue struct {
	Number             int
	State, Title, Body string
	User               fixtureUser
	Labels             []struct{ Name string }
	PullRequest        json.RawMessage `json:"pull_request"`
}

type fixtureCoordinatorRun struct {
	ID                  int64
	Path, Event, Status string
	Conclusion          string
	HeadSHA             string `json:"head_sha"`
	Actor               fixtureUser
}

func knownClosureRun(run fixtureCoordinatorRun) bool {
	_, _, head := fixtureIdentity(5)
	return run.ID == 50571493029 && run.Path == ".github/workflows/altruforge-coordinator.yml" &&
		run.Event == "pull_request_target" && run.HeadSHA == head &&
		run.Actor.Login == "Lephiziel" && run.Actor.ID == 177397428
}

func recreateKnownClosure(r *report) bool {
	var run fixtureCoordinatorRun
	if !readFixtureJSON(r, "verify policy-blocked close workflow", "repos/SkinyFlash/test/actions/runs/50571493029", &run) || !knownClosureRun(run) {
		r.Blockers = append(r.Blockers, "historical coordinator run identity changed; retry refused")
		return false
	}
	if run.Status != "completed" || run.Conclusion == "success" {
		return true
	}
	if run.Conclusion != "startup_failure" {
		r.Blockers = append(r.Blockers, "coordinator failed after startup; inspect its actual failure before retrying")
		return false
	}
	var jobs struct {
		Total *int              `json:"total_count"`
		Jobs  []json.RawMessage `json:"jobs"`
	}
	if !readFixtureJSON(r, "verify historical close created no jobs", "repos/SkinyFlash/test/actions/runs/50571493029/jobs", &jobs) ||
		jobs.Total == nil || *jobs.Total != 0 || jobs.Jobs == nil || len(jobs.Jobs) != 0 {
		r.Blockers = append(r.Blockers, "historical close is not the known zero-job startup failure")
		return false
	}
	// The scoped policy is configured, but retrying the original zero-job run
	// failed. Re-emit its close event once, through the same authenticated owner
	// and unchanged disposable PR. Only the trusted handler may update capacity.
	var old fixturePull
	if !readFixtureJSON(r, "recheck historical PR before close replay", "repos/SkinyFlash/test/pulls/5", &old) ||
		!knownFixturePull(old, 5) || old.State != "closed" || !claimCloseReplay(r) {
		r.Blockers = append(r.Blockers, "historical PR changed or its one-time close replay is already spent")
		return false
	}
	if !changeHistoricalPullState(r, "open") {
		// A failed response may follow a committed PATCH. Closing this exact,
		// unchanged owned fixture is safe recovery; never retry the reopen.
		changeHistoricalPullState(r, "closed")
		return false
	}
	if !changeHistoricalPullState(r, "closed") {
		return false
	}
	r.Capabilities["historical_close_event_recreated"] = true
	return true
}

func claimCloseReplay(r *report) bool {
	root := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(root) {
		return false
	}
	dir := filepath.Join(root, "Altruforge", "acceptance-receipts")
	if os.MkdirAll(dir, 0700) != nil {
		return false
	}
	f, err := os.OpenFile(filepath.Join(dir, "historical-pr5-close-event.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return false
	}
	writeErr := json.NewEncoder(f).Encode(map[string]string{"source_sha": r.Source, "workflow_run": r.URL})
	syncErr := f.Sync()
	closeErr := f.Close()
	return writeErr == nil && syncErr == nil && closeErr == nil
}

func changeHistoricalPullState(r *report, state string) bool {
	var old fixturePull
	if (state != "open" && state != "closed") ||
		!readFixtureJSON(r, "verify historical PR before state change", "repos/SkinyFlash/test/pulls/5", &old) || !knownFixturePull(old, 5) ||
		(state == "open" && old.State != "closed") || (old.State != "open" && old.State != "closed") {
		r.Blockers = append(r.Blockers, "historical PR identity changed; state change refused")
		return false
	}
	out, stderr, code := execute(r, "recreate historical close event: "+state, 30*time.Second, false,
		"gh", "api", "--method", "PATCH", "repos/SkinyFlash/test/pulls/5", "-f", "state="+state)
	if code != 0 {
		// GH_DEBUG is disabled; only this fixed endpoint's bounded, redacted
		// error diagnostic is exposed, never account or provider output.
		r.Checks[len(r.Checks)-1].PublicOutput = redact(stderr)
	}
	var updated fixturePull
	if code != 0 || json.Unmarshal([]byte(out), &updated) != nil || !knownFixturePull(updated, 5) || updated.State != state {
		r.Blockers = append(r.Blockers, "historical PR state change was not confirmed")
		return false
	}
	return true
}

func fixtureIdentity(number int) (task, run, head string) {
	switch number {
	case 5:
		return "github:SkinyFlash/test#4", "run_527e63c07c3d4da092a6cbfa3ffba8bc", "4d39295e8a7b09a37629eea16b5b9bbdb573f872"
	case 6:
		return "github:SkinyFlash/test#1", "run_b0de8cdafb6c47babbd6a7743ac66e06", "d914134e438b5af6572f375ad4bb3a61832c4e76"
	}
	return "", "", ""
}

func knownFixturePull(p fixturePull, number int) bool {
	task, run, head := fixtureIdentity(number)
	return task != "" && p.Number == number && p.User.Login == "Lephiziel" && p.User.ID == 177397428 &&
		p.Draft && !p.Merged && p.Head.SHA == head && p.Head.Ref == "altruforge/"+run && p.Head.Repo.FullName == "Lephiziel/test" &&
		p.Base.Ref == "main" && p.Base.SHA == fixtureBase && p.Base.Repo.FullName == "SkinyFlash/test" &&
		strings.Contains(p.Body, "<!-- altruforge-run:"+run+" -->") && strings.Count(p.Body, "altruforge-run:") == 1 &&
		strings.Contains(p.Body, "<!-- altruforge-task:"+task+" -->") && strings.Count(p.Body, "altruforge-task:") == 1
}

func knownFixtureState(s coordinator.State, allowLegacy bool) bool {
	if s.SchemaVersion != "0.1" || s.Published == nil || s.Leases == nil || s.Reservations == nil ||
		len(s.Leases) != 0 || len(s.Reservations) != 0 {
		return false
	}
	if _, ok := s.Published[6]; !ok {
		return false
	}
	for number, p := range s.Published {
		if number != 6 && (number != 5 || !allowLegacy) {
			return false
		}
		task, run, head := fixtureIdentity(number)
		if p.Number != number || p.TaskID != task || p.RunID != run || p.ResultCommit != head ||
			p.HolderUserID != 177397428 || p.BaseSHA != fixtureBase || p.BaseRef != "main" || p.PolicyDigest != fixturePolicy {
			return false
		}
	}
	return true
}

// The accepted Linux task stays labelled but is already published in PR #6.
// The frozen fixture admits only that exclusion and the selected Windows task.
func frozenFixtureQueue(issues []fixtureIssue, s coordinator.State) bool {
	if !knownFixtureState(s, false) || len(issues) < 1 || len(issues) > 2 {
		return false
	}
	selected := 0
	for _, issue := range issues {
		if len(issue.PullRequest) != 0 {
			continue
		}
		if issue.Number == 1 {
			continue
		}
		if issue.Number != 4 || issue.State != "open" || issue.Title != fixtureTitle || issue.Body != fixtureBody || !fixtureLabel(issue) ||
			issue.User.Login != "Lephiziel" || issue.User.ID != 177397428 {
			return false
		}
		selected++
	}
	return selected == 1
}

func fixtureLabel(issue fixtureIssue) bool {
	for _, label := range issue.Labels {
		if label.Name == "agent-ready" {
			return true
		}
	}
	return false
}

func readFixtureJSON(r *report, name, endpoint string, target any) bool {
	out, _, code := execute(r, name, 30*time.Second, false, "gh", "api", endpoint)
	return code == 0 && json.Unmarshal([]byte(out), target) == nil
}

func readFixtureState(r *report) (coordinator.State, bool) {
	out, _, code := execute(r, "read fixture coordinator state", 30*time.Second, false, "gh", "api", "--header", "Accept: application/vnd.github.raw+json",
		"repos/SkinyFlash/test/contents/.altruforge/lease-state.json?ref=altruforge%2Fleases")
	var s coordinator.State
	if code != 0 || json.Unmarshal([]byte(out), &s) != nil {
		return coordinator.State{}, false
	}
	return s, true
}

// prepareFixture performs only frozen, reversible fixture maintenance after
// the live receipt is consumed. It never writes coordinator state or model data.
func prepareFixture(r *report) bool {
	fail := func(reason string) bool { r.Blockers = append(r.Blockers, reason); return false }
	if r.Request.Repository != "SkinyFlash/test" || r.Request.Issue != 4 {
		return fail("live request differs from the frozen Windows fixture plan")
	}
	var branch struct{ Commit struct{ SHA string } }
	var old, linux fixturePull
	var issue fixtureIssue
	if !readFixtureJSON(r, "verify frozen fixture base", "repos/SkinyFlash/test/branches/main", &branch) || branch.Commit.SHA != fixtureBase ||
		!readFixtureJSON(r, "verify historical fixture PR", "repos/SkinyFlash/test/pulls/5", &old) || !knownFixturePull(old, 5) || (old.State != "open" && old.State != "closed") ||
		!readFixtureJSON(r, "verify preserved Linux PR", "repos/SkinyFlash/test/pulls/6", &linux) || !knownFixturePull(linux, 6) || linux.State != "open" ||
		!readFixtureJSON(r, "verify owned fixture issue", "repos/SkinyFlash/test/issues/4", &issue) || issue.State != "open" ||
		issue.User.Login != "Lephiziel" || issue.User.ID != 177397428 || !fixtureLabel(issue) {
		return fail("fixture base, author or historical PR identity changed; maintenance refused")
	}
	if !(issue.Title == legacyIssueTitle && issue.Body == legacyIssueBody) && !(issue.Title == fixtureTitle && issue.Body == fixtureBody) {
		return fail("fixture issue changed outside the frozen plan; maintenance refused")
	}
	s, ok := readFixtureState(r)
	if ok && r.Request.ID == "windows-wsl-live-20261220-05" && knownPreviousClaimState(s) {
		if !reconcilePreviousClaim(r) {
			return false
		}
		s, ok = readFixtureState(r)
	}
	if !ok || !knownFixtureState(s, true) {
		return fail("unexpected fixture leases, reservations or publications; maintenance refused")
	}
	if old.State == "open" {
		if _, _, code := execute(r, "archive owned historical fixture PR", 30*time.Second, false, "gh", "api", "--method", "PATCH", "repos/SkinyFlash/test/pulls/5", "-f", "state=closed"); code != 0 {
			return fail("cannot archive owned historical fixture PR")
		}
	}
	if _, tracked := s.Published[5]; old.State == "closed" && tracked {
		if !recreateKnownClosure(r) {
			return false
		}
	}
	if issue.Body != fixtureBody {
		if _, _, code := execute(r, "freeze owned Windows fixture criteria", 30*time.Second, false, "gh", "api", "--method", "PATCH", "repos/SkinyFlash/test/issues/4", "-f", "title="+fixtureTitle, "-f", "body="+fixtureBody); code != 0 {
			return fail("cannot freeze owned Windows fixture criteria")
		}
	}
	// Only the upstream close-event handler may release its publication slot.
	deadline := time.Now().Add(5 * time.Minute)
	for {
		s, ok = readFixtureState(r)
		if !ok || !knownFixtureState(s, true) {
			return fail("fixture coordinator state became unreadable or unexpected")
		}
		if knownFixtureState(s, false) {
			break
		}
		if time.Now().After(deadline) {
			return fail("trusted coordinator did not release the historical publication slot")
		}
		time.Sleep(5 * time.Second)
	}
	var pulls []fixturePull
	var issues []fixtureIssue
	if !readFixtureJSON(r, "verify open fixture PR capacity", "repos/SkinyFlash/test/pulls?state=open&per_page=100", &pulls) ||
		len(pulls) != 1 || !knownFixturePull(pulls[0], 6) || pulls[0].State != "open" ||
		!readFixtureJSON(r, "verify frozen fixture selection", "repos/SkinyFlash/test/issues?state=open&labels=agent-ready&per_page=100", &issues) ||
		!frozenFixtureQueue(issues, s) {
		return fail("fixture selection or publication capacity differs from the frozen plan")
	}
	r.Capabilities["frozen_windows_fixture_ready"] = true
	return true
}
