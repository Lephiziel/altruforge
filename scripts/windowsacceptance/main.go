// Command windowsacceptance supervises opt-in, trusted-main Windows acceptance.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/Lephiziel/altruforge/internal/store"
	"github.com/Lephiziel/altruforge/internal/workspace"
)

type request struct {
	ID         string `json:"id"`
	Phase      string `json:"phase"`
	Repository string `json:"repository"`
	Duration   int    `json:"max_duration_seconds"`
	Attempts   int    `json:"max_attempts"`
	Issue      int    `json:"expected_issue"`
}
type observation struct {
	Name         string   `json:"name"`
	Argv         []string `json:"argv"`
	Exit         int      `json:"exit_code"`
	Milliseconds int64    `json:"duration_ms"`
	TimedOut     bool     `json:"timed_out"`
	StdoutSHA    string   `json:"stdout_sha256"`
	StderrSHA    string   `json:"stderr_sha256"`
	PublicOutput string   `json:"public_output,omitempty"`
}
type report struct {
	Schema              string                         `json:"schema_version"`
	Request             request                        `json:"request"`
	Source              string                         `json:"source_sha"`
	URL                 string                         `json:"workflow_run"`
	Runner              string                         `json:"runner"`
	Host                string                         `json:"host"`
	Started             time.Time                      `json:"started_at"`
	Finished            time.Time                      `json:"finished_at"`
	Checks              []observation                  `json:"checks"`
	Capabilities        map[string]bool                `json:"doctor_capabilities"`
	Blockers            []string                       `json:"blockers"`
	Live                string                         `json:"live_result"`
	RunID               string                         `json:"run_id,omitempty"`
	State               string                         `json:"state,omitempty"`
	Progress            []string                       `json:"progress,omitempty"`
	ForkApproval        string                         `json:"fork_workflow_approval,omitempty"`
	Previous            *previousRun                   `json:"previous_run,omitempty"`
	CLIError            string                         `json:"cli_error_category,omitempty"`
	NativePolicy        string                         `json:"native_policy_digest,omitempty"`
	VerificationFailure *verificationFailureProjection `json:"verification_failure,omitempty"`
	NoWorkFixture       *noWorkSnapshot                `json:"no_work_fixture,omitempty"`
	NoWorkEvents        []string                       `json:"no_work_event_types,omitempty"`
	NoWorkSideEffects   int                            `json:"no_work_side_effects,omitempty"`
}

type capture struct {
	mu     sync.Mutex
	data   bytes.Buffer
	hash   io.Writer
	digest interface{ Sum([]byte) []byte }
	limit  int
}

const noWorkCoordinatorSHA = "c168b17b685d86fae03f10a10e126dbe84cedcda"

type noWorkPull struct {
	Number  int    `json:"number"`
	State   string `json:"state"`
	Draft   bool   `json:"draft"`
	BaseSHA string `json:"base_sha"`
	HeadSHA string `json:"head_sha"`
	Body    string `json:"body"`
}

type noWorkSnapshot struct {
	MainSHA        string       `json:"main_sha"`
	CoordinatorSHA string       `json:"coordinator_sha"`
	EligibleIssues []int        `json:"open_agent_ready_issues"`
	PullRequests   []noWorkPull `json:"tracked_pull_requests"`
}

func newCapture() *capture { h := sha256.New(); return &capture{hash: h, digest: h, limit: 64 << 10} }
func (b *capture) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, _ = b.hash.Write(p)
	if n := b.limit - b.data.Len(); n > 0 {
		_, _ = b.data.Write(p[:min(n, len(p))])
	}
	return len(p), nil
}
func (b *capture) value() string { b.mu.Lock(); defer b.mu.Unlock(); return b.data.String() }
func (b *capture) sum() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return hex.EncodeToString(b.digest.Sum(nil))
}

var publicSecrets = regexp.MustCompile(`(?i)(?:gh[pousr]_[A-Za-z0-9_]+|github_pat_[A-Za-z0-9_]+|sk-[A-Za-z0-9_-]+|Bearer\s+\S+)`)

func redact(s string) string {
	s = publicSecrets.ReplaceAllString(s, "[REDACTED]")
	for _, key := range []string{"ALTRUFORGE_ACCEPTANCE_PRIVATE", "GITHUB_WORKSPACE", "RUNNER_TEMP", "USERPROFILE"} {
		if value := os.Getenv(key); value != "" {
			s = strings.ReplaceAll(s, value, "["+key+"]")
			s = strings.ReplaceAll(s, strings.ReplaceAll(value, `\`, "/"), "["+key+"]")
			if len(value) >= 3 && value[1] == ':' && (value[2] == '\\' || value[2] == '/') {
				mapped := "/mnt/" + strings.ToLower(value[:1]) + strings.ReplaceAll(value[2:], `\`, "/")
				s = strings.ReplaceAll(s, mapped, "["+key+":WSL]")
			}
		}
	}
	return s
}

var reportPath string

func saveReport(r *report) error {
	encoded, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	temp := reportPath + ".tmp"
	if err = os.WriteFile(temp, append(encoded, '\n'), 0600); err != nil {
		return err
	}
	return os.Rename(temp, reportPath)
}

func execute(r *report, name string, timeout time.Duration, public bool, binary string, args ...string) (string, string, int) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.WaitDelay = 2 * time.Second
	out, errout := newCapture(), newCapture()
	cmd.Stdout = out
	cmd.Stderr = errout
	started := time.Now()
	err := cmd.Run()
	code := 0
	if err != nil {
		code = -1
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
	}
	argv := []string{filepath.Base(binary)}
	for _, arg := range args {
		argv = append(argv, redact(arg))
	}
	o := observation{Name: name, Argv: argv, Exit: code, Milliseconds: time.Since(started).Milliseconds(), TimedOut: ctx.Err() != nil, StdoutSHA: out.sum(), StderrSHA: errout.sum()}
	if public {
		o.PublicOutput = redact(out.value() + errout.value())
	}
	r.Checks = append(r.Checks, o)
	if reportPath != "" {
		if err := saveReport(r); err != nil {
			fmt.Fprintln(os.Stderr, "incremental evidence could not be saved")
		}
	}
	fmt.Printf("%s: exit=%d timeout=%t\n", name, code, o.TimedOut)
	return out.value(), errout.value(), code
}

func validRequest(q request) bool {
	return regexp.MustCompile(`^windows-[a-z0-9-]{1,60}$`).MatchString(q.ID) &&
		(q.Phase == "preflight" || q.Phase == "live" || q.Phase == "inspect" || q.Phase == "no_work") && q.Repository == "SkinyFlash/test" &&
		q.Duration > 0 && q.Duration <= 1200 && q.Attempts == 1 && q.Issue >= 0 && (q.Phase != "live" || q.Issue > 0) &&
		(q.Phase != "no_work" || (q.ID == "windows-no-work-20261221-08" && q.Issue == 0 && q.Duration <= 120)) &&
		(q.Phase != "inspect" || ((q.ID == "windows-wsl-inspect-20261220-04" || q.ID == "windows-wsl-inspect-20261220-06") && q.Issue == 4))
}
func trustedEnvironment() bool {
	return runtime.GOOS == "windows" && runtime.GOARCH == "amd64" && os.Getenv("RUNNER_NAME") == "WINDOWS-ALTRUFORGE" &&
		os.Getenv("GITHUB_REPOSITORY") == "Lephiziel/altruforge" && os.Getenv("GITHUB_REF") == "refs/heads/main" &&
		os.Getenv("GITHUB_ACTOR") == "Lephiziel" && os.Getenv("GITHUB_TRIGGERING_ACTOR") == "Lephiziel" &&
		(os.Getenv("GITHUB_EVENT_NAME") == "push" || os.Getenv("GITHUB_EVENT_NAME") == "workflow_dispatch")
}

func githubConfigDir() (string, error) {
	if configured := os.Getenv("GH_CONFIG_DIR"); configured != "" {
		return configured, nil
	}
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "gh"), nil
	}
	if appdata := os.Getenv("APPDATA"); appdata != "" {
		return filepath.Join(appdata, "GitHub CLI"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "gh"), nil
}

func acceptance(r *report, private string) {
	if r.Request.Phase == "inspect" {
		if r.Request.ID == "windows-wsl-inspect-20261220-06" {
			inspectVerificationFailure(r)
		} else {
			inspectPreviousRun(r)
		}
		return
	}
	// Freeze the documented gh store before isolated Altruforge state changes
	// XDG_CONFIG_HOME. This changes a path variable; no account file is copied.
	ghConfig, configErr := githubConfigDir()
	if configErr != nil || !filepath.IsAbs(ghConfig) {
		r.Blockers = append(r.Blockers, "GitHub CLI configuration path unavailable")
		return
	}
	_ = os.Setenv("GH_CONFIG_DIR", ghConfig)
	_ = os.Setenv("GH_HOST", "github.com")
	_ = os.Setenv("GH_PROMPT_DISABLED", "1")
	_ = os.Unsetenv("GH_DEBUG")

	// Contribution identity comes from the operator's supported CLI sign-in,
	// never the workflow bot token. No credential file is read by this supervisor.
	_ = os.Unsetenv("GH_TOKEN")
	_ = os.Unsetenv("GITHUB_TOKEN")
	_ = os.Unsetenv("ALTRUFORGE_DOCKER_INTEGRATION")
	// Host-level opt-ins must not turn a preflight Go suite into model turns,
	// publication tests or coordinator writes outside the frozen live request.
	for _, key := range []string{"ALTRUFORGE_CODEX_LIVE", "ALTRUFORGE_LIVE_CODEX_REVIEW", "ALTRUFORGE_PUBLISH_LIVE",
		"ALTRUFORGE_GITHUB_CAS_TEST", "ALTRUFORGE_GH_API_INTEGRATION", "ALTRUFORGE_GITHUB_TASK_SOURCE_TEST",
		"ALTRUFORGE_ACCEPTANCE_NO_WORK_ONLY"} {
		_ = os.Unsetenv(key)
	}
	if r.Request.Phase == "no_work" {
		noWork(r, private)
		return
	}
	_ = os.Setenv("ALTRUFORGE_DOCKER_WSL_DEBUG", "1")
	for _, tool := range []struct {
		name string
		args []string
	}{{"go", []string{"version"}}, {"git", []string{"--version"}}, {"gh", []string{"--version"}}, {"codex", []string{"--version"}}} {
		_, _, code := execute(r, tool.name+" version", 30*time.Second, true, tool.name, tool.args...)
		if code != 0 {
			r.Blockers = append(r.Blockers, tool.name+" version unavailable")
		}
	}
	execute(r, "Windows OS version", 30*time.Second, true, "cmd.exe", "/d", "/c", "ver")
	execute(r, "WSL version", 30*time.Second, true, "wsl.exe", "--version")
	execute(r, "Codex sandbox CLI contract", 30*time.Second, true, "codex", "sandbox", "--help")
	for i := range 4 {
		out, _, code := execute(r, fmt.Sprintf("captured Docker version %d", i+1), 35*time.Second, true, "docker", "version", "--format", "{{.Client.Version}}|{{.Server.Version}}")
		if code != 0 || !regexp.MustCompile(`^\d+\.\d+\.\d+\|\d+\.\d+\.\d+$`).MatchString(strings.TrimSpace(out)) {
			execute(r, "direct WSL Docker diagnostic", 35*time.Second, true, "wsl.exe", "-d", "altruforge", "-u", "root", "--cd", "/", "--exec", "docker", "version", "--format", "{{.Client.Version}}|{{.Server.Version}}")
			r.Blockers = append(r.Blockers, "captured WSL Docker version failed")
			return
		}
	}
	// Use a short OS-temp root. Nesting the entire suite below the private
	// controller directory made its Git loose-object paths exceed MAX_PATH.
	temp, err := os.MkdirTemp(os.TempDir(), "Ю п-")
	if err != nil {
		r.Blockers = append(r.Blockers, "Unicode test directory unavailable")
		return
	}
	defer os.RemoveAll(temp)

	originalTemp, hadTemp := os.LookupEnv("TEMP")
	originalTmp, hadTmp := os.LookupEnv("TMP")
	restoreTemp := func() {
		if hadTemp {
			_ = os.Setenv("TEMP", originalTemp)
		} else {
			_ = os.Unsetenv("TEMP")
		}
		if hadTmp {
			_ = os.Setenv("TMP", originalTmp)
		} else {
			_ = os.Unsetenv("TMP")
		}
	}
	defer restoreTemp()
	_ = os.Setenv("TEMP", temp)
	_ = os.Setenv("TMP", temp)

	_, _, code := execute(r, "native application and process tests", 15*time.Minute, true, "go", "test", "./...", "-count=1", "-timeout=12m")
	if code != 0 {
		r.Blockers = append(r.Blockers, "native application tests failed")
	}
	_, _, code = execute(r, "native vet", 10*time.Minute, true, "go", "vet", "./...")
	if code != 0 {
		r.Blockers = append(r.Blockers, "native vet failed")
	}
	_ = os.Setenv("ALTRUFORGE_DOCKER_INTEGRATION", "1")
	docker, _ := exec.LookPath("docker")
	_ = os.Setenv("ALTRUFORGE_DOCKER_CLI", docker)
	_, _, code = execute(r, "native controller WSL executor integration", 22*time.Minute, true, "go", "test", "./internal/executor", "-run", "^TestDockerIntegrationRunAndCancellation$", "-count=1", "-v", "-timeout=21m")
	if code != 0 {
		r.Blockers = append(r.Blockers, "WSL executor integration failed")
	}
	// Provider and doctor commands use the stand's original environment.
	// Unicode/spaced TEMP belongs only to the native regression/executor tests.
	restoreTemp()
	authOut, authErr, authCode := execute(r, "Codex subscriber authentication", 30*time.Second, false, "codex", "login", "status")
	r.Capabilities["codex_chatgpt_sign_in"] = authCode == 0 && strings.Contains(strings.ToLower(authOut+authErr), "chatgpt")
	if !r.Capabilities["codex_chatgpt_sign_in"] {
		r.Blockers = append(r.Blockers, "supported ChatGPT sign-in not confirmed; API-key billing is not authorized")
	}
	// The doctor checks app-server profile capabilities without a model turn.
	out, _, doctorCode := execute(r, "doctor JSON without TTY", 60*time.Second, false, "altruforge", "doctor", "--json")
	var doc struct {
		Checks []struct {
			Name      string `json:"name"`
			Available bool   `json:"available"`
		} `json:"checks"`
		Details struct {
			Checks []struct {
				Name      string `json:"name"`
				Available bool   `json:"available"`
			} `json:"checks"`
		} `json:"details"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		r.Blockers = append(r.Blockers, "doctor did not return valid JSON")
		return
	}
	for _, c := range doc.Checks {
		r.Capabilities[c.Name] = c.Available
	}
	for _, c := range doc.Details.Checks {
		r.Capabilities[c.Name] = c.Available
	}
	if doctorCode != 0 {
		r.Blockers = append(r.Blockers, "doctor dependencies, account sign-in, or workspace-only profile not ready")
	}
	// Verify/tighten the repository-wide external-PR approval policy before live
	// use of this persistent runner. A workflow guard alone cannot constrain a
	// malicious new workflow introduced by another public fork PR.
	out, _, code = execute(r, "read fork workflow approval", 30*time.Second, false, "gh", "api", "repos/Lephiziel/altruforge/actions/permissions/fork-pr-contributor-approval", "--jq", ".approval_policy")
	if code == 0 && strings.TrimSpace(out) != "all_external_contributors" {
		_, _, code = execute(r, "require approval for all external contributors", 30*time.Second, false, "gh", "api", "--method", "PUT", "repos/Lephiziel/altruforge/actions/permissions/fork-pr-contributor-approval", "-f", "approval_policy=all_external_contributors")
		if code == 0 {
			out, _, code = execute(r, "verify fork workflow approval", 30*time.Second, false, "gh", "api", "repos/Lephiziel/altruforge/actions/permissions/fork-pr-contributor-approval", "--jq", ".approval_policy")
		}
	}
	if code != 0 || strings.TrimSpace(out) != "all_external_contributors" {
		r.Blockers = append(r.Blockers, "repository-wide external workflow approval could not be secured")
	} else {
		r.ForkApproval = "all_external_contributors"
	}
	// Local sandbox probes start no model turn and require no account sign-in.
	boundary(r, private)
	if r.Request.Phase == "preflight" {
		return
	}
	if len(r.Blockers) > 0 {
		return
	}
	if r.Request.ID == "windows-wsl-live-20261220-05" {
		inspectPreviousRun(r)
		if len(r.Blockers) > 0 || r.Previous == nil || r.Previous.Attempts != 0 || r.Request.Duration > 1130 {
			r.Blockers = append(r.Blockers, "bounded continuation requires the prior zero-attempt failure and remaining series budget")
			return
		}
	}
	if r.Request.Phase == "live" && !inspectNativePinnedPolicy(r, func(ctx context.Context, repository string, limits manifest.ContributorLimits) (workspace.TrustedProject, error) {
		return (workspace.Preparer{}).Inspect(ctx, repository, limits)
	}) {
		return
	}
	live(r, private)
}

// noWork exercises the production selector against a frozen empty eligible
// queue. The preflight proves that issues #1 and #4 are excluded by their exact
// tracked publications; the CLI then performs its own discovery and persists
// no_work. No ranker, claim, worker, implementation, or publisher is invoked.
func noWork(r *report, private string) {
	if !noWorkFixtureIdentity(r) {
		return
	}
	before, ok := readNoWorkSnapshot(r)
	if !ok {
		return
	}
	r.NoWorkFixture = &before
	r.Capabilities["no_work_fixture_identity_verified"] = true

	receipts := filepath.Join(os.Getenv("LOCALAPPDATA"), "Altruforge", "acceptance-receipts")
	if err := os.MkdirAll(receipts, 0700); err != nil {
		r.Blockers = append(r.Blockers, "no-work receipt directory unavailable")
		return
	}
	receipt, err := os.OpenFile(filepath.Join(receipts, r.Request.ID+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		r.Blockers = append(r.Blockers, "no-work request already spent or receipt unavailable")
		return
	}
	writeErr := json.NewEncoder(receipt).Encode(map[string]string{"source_sha": r.Source, "workflow_run": r.URL})
	syncErr := receipt.Sync()
	closeErr := receipt.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		r.Blockers = append(r.Blockers, "no-work receipt could not be durably recorded; request remains spent")
		return
	}
	r.Capabilities["no_work_request_receipt_claimed"] = true

	config := filepath.Join(private, "controller-state")
	_ = os.Setenv("XDG_CONFIG_HOME", config)
	_ = os.Setenv("ALTRUFORGE_ACCEPTANCE_NO_WORK_ONLY", "1")
	out, stderr, code := execute(r, "production CLI no-work run without TTY", time.Duration(r.Request.Duration+120)*time.Second,
		false, "altruforge", "run", r.Request.Repository,
		fmt.Sprintf("--max-duration=%ds", r.Request.Duration), "--max-attempts=1", "--json")
	var result struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
		Details struct {
			RunID  string `json:"run_id"`
			State  string `json:"state"`
			Reason string `json:"reason"`
		} `json:"details"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		r.Blockers = append(r.Blockers, "production CLI did not return structured no-work JSON")
		return
	}
	r.RunID, r.State = result.Details.RunID, result.Details.State
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "Progress: ") {
			r.Progress = append(r.Progress, redact(line))
		}
	}
	if code != 3 || result.Error.Code != 3 || result.Details.State != "no_work" ||
		result.Details.Reason != "no_work" || !regexp.MustCompile(`^run_[a-f0-9]{32}$`).MatchString(r.RunID) ||
		!containsProgress(r.Progress, "Progress: No eligible work was found.") ||
		containsProgressPrefix(r.Progress, "Progress: Selected task") ||
		containsProgress(r.Progress, "Progress: Implementation started.") {
		r.Blockers = append(r.Blockers, "production CLI did not exit 3 with a durable no_work result and no worker progress")
		return
	}

	statusOut, _, statusCode := execute(r, "persisted no-work status for the same run", 30*time.Second, true,
		"altruforge", "status", r.RunID, "--json")
	var status struct {
		Runs []struct {
			RunID       string `json:"run_id"`
			State       string `json:"state"`
			Attempts    int    `json:"attempts"`
			MaxAttempts int    `json:"max_attempts"`
		} `json:"runs"`
	}
	if statusCode != 0 || json.Unmarshal([]byte(statusOut), &status) != nil || len(status.Runs) != 1 ||
		status.Runs[0].RunID != r.RunID || status.Runs[0].State != "no_work" ||
		status.Runs[0].Attempts != 0 || status.Runs[0].MaxAttempts != 1 {
		r.Blockers = append(r.Blockers, "persisted status does not confirm the same no_work run with zero attempts")
		return
	}

	if !verifyNoWorkJournal(r, config, r.RunID) {
		return
	}
	out, _, code = execute(r, "scan all pull requests for this run marker", 30*time.Second, true,
		"gh", "api", "--paginate", "repos/SkinyFlash/test/pulls?state=all&per_page=100",
		"--jq", fmt.Sprintf(`[.[] | select(.body | contains("<!-- altruforge-run:%s -->")) | .number]`, r.RunID))
	if code != 0 || strings.TrimSpace(out) != "[]" {
		r.Blockers = append(r.Blockers, "a pull request matching the no-work run was found or could not be ruled out")
		return
	}
	after, ok := readNoWorkSnapshot(r)
	if !ok {
		return
	}
	r.NoWorkFixture = &after
	if !reflect.DeepEqual(before, after) {
		r.Blockers = append(r.Blockers, "eligible-task, publication, base, or coordinator identity changed during no-work run")
		return
	}
	r.Capabilities["no_work_persisted_same_run_id"] = true
	r.Capabilities["no_work_zero_attempts"] = true
	r.Capabilities["no_ranking_claim_implementation_or_publication"] = true
	r.Live = "native_no_eligible_work_confirmed"
}

func noWorkFixtureIdentity(r *report) bool {
	out, _, code := execute(r, "verify supported GitHub account", 30*time.Second, true,
		"gh", "api", "user", "--jq", ".login")
	if code != 0 || strings.TrimSpace(out) != "Lephiziel" {
		r.Blockers = append(r.Blockers, "expected contributor GitHub account is not signed in")
		return false
	}
	return true
}

func readNoWorkSnapshot(r *report) (noWorkSnapshot, bool) {
	fail := func(reason string) (noWorkSnapshot, bool) {
		r.Blockers = append(r.Blockers, reason)
		return noWorkSnapshot{}, false
	}
	var snapshot noWorkSnapshot
	out, _, code := execute(r, "verify frozen target main", 30*time.Second, true,
		"gh", "api", "repos/SkinyFlash/test/branches/main", "--jq", ".commit.sha")
	if code != 0 || strings.TrimSpace(out) != "6bbd113b14286c49027edae4211e44d52345c049" {
		return fail("target main no longer matches the frozen fixture base")
	}
	snapshot.MainSHA = strings.TrimSpace(out)

	out, _, code = execute(r, "enumerate open agent-ready issues", 30*time.Second, true,
		"gh", "api", "--paginate", "repos/SkinyFlash/test/issues?state=open&labels=agent-ready&per_page=100",
		"--jq", ".[] | select(has(\"pull_request\")|not) | .number")
	if code == 0 {
		for _, field := range strings.Fields(out) {
			number, parseErr := strconv.Atoi(field)
			if parseErr != nil {
				return fail("open agent-ready issue inventory was malformed")
			}
			snapshot.EligibleIssues = append(snapshot.EligibleIssues, number)
		}
		sort.Ints(snapshot.EligibleIssues)
	}
	if code != 0 ||
		!reflect.DeepEqual(snapshot.EligibleIssues, []int{1, 4}) {
		return fail("open agent-ready issue inventory changed or could not be read")
	}

	for _, number := range []int{6, 7} {
		out, _, code = execute(r, fmt.Sprintf("verify exact existing Draft PR #%d", number), 30*time.Second, true,
			"gh", "api", fmt.Sprintf("repos/SkinyFlash/test/pulls/%d", number),
			"--jq", "{number,state,draft,base_sha:.base.sha,head_sha:.head.sha,body:.body}")
		var pull noWorkPull
		if code != 0 || json.Unmarshal([]byte(out), &pull) != nil ||
			pull.Number != number || pull.State != "open" || !pull.Draft ||
			pull.BaseSHA != "6bbd113b14286c49027edae4211e44d52345c049" {
			return fail(fmt.Sprintf("existing Draft PR #%d identity changed or could not be read", number))
		}
		expectedIssue, expectedRun, expectedHead := 1, "run_b0de8cdafb6c47babbd6a7743ac66e06", "d914134e438b5af6572f375ad4bb3a61832c4e76"
		if number == 7 {
			expectedIssue, expectedRun, expectedHead = 4, "run_e87316dfa02b4efab0dad40dc5986391", "3068fc4f1b0b9bdddc896c3d63cb8e7cf816f610"
		}
		if pull.HeadSHA != expectedHead ||
			!strings.Contains(pull.Body, "<!-- altruforge-run:"+expectedRun+" -->") ||
			!strings.Contains(pull.Body, fmt.Sprintf("<!-- altruforge-task:github:SkinyFlash/test#%d -->", expectedIssue)) {
			return fail(fmt.Sprintf("existing Draft PR #%d does not match the frozen task/run/result identity", number))
		}
		snapshot.PullRequests = append(snapshot.PullRequests, pull)
	}

	backend := &coordinator.GitHubBackend{Owner: "SkinyFlash", Repository: "test"}
	state, sha, _, err := backend.Read(context.Background())
	if err != nil {
		return fail("authoritative coordinator state could not be read")
	}
	if sha != noWorkCoordinatorSHA || len(state.Leases) != 0 || len(state.Reservations) != 0 ||
		len(state.Published) != 2 ||
		!matchesNoWorkPublication(state.Published[6], 1, "run_b0de8cdafb6c47babbd6a7743ac66e06", "d914134e438b5af6572f375ad4bb3a61832c4e76") ||
		!matchesNoWorkPublication(state.Published[7], 4, "run_e87316dfa02b4efab0dad40dc5986391", "3068fc4f1b0b9bdddc896c3d63cb8e7cf816f610") {
		return fail("authoritative coordinator identity changed or contains unexpected active/publication state")
	}
	snapshot.CoordinatorSHA = sha
	return snapshot, true
}

func matchesNoWorkPublication(pull coordinator.PullRequest, issue int, runID, resultSHA string) bool {
	pr := 6
	if issue == 4 {
		pr = 7
	}
	return pull.Number == pr && pull.TaskID == fmt.Sprintf("github:SkinyFlash/test#%d", issue) &&
		pull.RunID == runID && pull.ResultCommit == resultSHA
}

func verifyNoWorkJournal(r *report, config, runID string) bool {
	db, err := store.Open(filepath.Join(config, "altruforge", "runs.sqlite"))
	if err != nil {
		r.Blockers = append(r.Blockers, "no-work local run journal could not be opened")
		return false
	}
	defer db.Close()
	ctx := context.Background()
	run, err := db.Get(ctx, runID)
	if err != nil || run.State != store.NoWork || run.Attempts != 0 || run.MaxAttempts != 1 {
		r.Blockers = append(r.Blockers, "no-work local run journal does not match persisted status")
		return false
	}
	events, err := db.Events(ctx, runID, 0)
	if err != nil {
		r.Blockers = append(r.Blockers, "no-work local events could not be read")
		return false
	}
	foundNoWork := false
	for _, event := range events {
		r.NoWorkEvents = append(r.NoWorkEvents, event.Type)
		if event.Type == "task.selected" || strings.Contains(event.Type, "claim") ||
			strings.Contains(event.Type, "implementation") || strings.Contains(event.Type, "publication") {
			r.Blockers = append(r.Blockers, "no-work journal unexpectedly records selection, claim, implementation, or publication")
			return false
		}
		if event.Type == "run.state_changed" && strings.Contains(string(event.Data), `"state":"no_work"`) {
			foundNoWork = true
		}
	}
	effects, err := db.SideEffects(ctx, runID)
	if err != nil {
		r.Blockers = append(r.Blockers, "no-work side effects could not be read")
		return false
	}
	r.NoWorkSideEffects = len(effects)
	if len(effects) != 0 || !foundNoWork {
		r.Blockers = append(r.Blockers, "no-work journal contains side effects or lacks its durable no_work event")
		return false
	}
	return true
}

func containsProgress(lines []string, value string) bool {
	for _, line := range lines {
		if line == value {
			return true
		}
	}
	return false
}

func containsProgressPrefix(lines []string, prefix string) bool {
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}

func inspectNativePinnedPolicy(
	r *report,
	inspect func(context.Context, string, manifest.ContributorLimits) (workspace.TrustedProject, error),
) bool {
	if r == nil || inspect == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	project, err := inspect(ctx, r.Request.Repository, manifest.ContributorLimits{})
	cancel()
	if err != nil || project.Effective == nil || project.Effective.BaseCommit != fixtureBase {
		r.Blockers = append(r.Blockers, "native pinned policy inspection failed before continuation")
		return false
	}
	r.NativePolicy = "sha256:" + project.Effective.PolicyDigest
	if r.NativePolicy != fixturePolicy {
		r.Blockers = append(r.Blockers, "native pinned policy differs from the frozen coordinator policy")
		return false
	}
	r.Capabilities["native_pinned_policy_matches_coordinator"] = true
	return true
}

func live(r *report, private string) {
	out, _, code := execute(r, "verify contribution account", 30*time.Second, false, "gh", "api", "user", "--jq", ".login")
	if code != 0 || strings.TrimSpace(out) != "Lephiziel" {
		r.Blockers = append(r.Blockers, "expected contributor account is not signed in")
		return
	}
	// A receipt is claimed before any model turn or external contribution write.
	// Reruns require a new maintainer-reviewed request identity.
	receipts := filepath.Join(os.Getenv("LOCALAPPDATA"), "Altruforge", "acceptance-receipts")
	if err := os.MkdirAll(receipts, 0700); err != nil {
		r.Blockers = append(r.Blockers, "cannot create live receipt directory")
		return
	}
	receipt, err := os.OpenFile(filepath.Join(receipts, r.Request.ID+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		r.Blockers = append(r.Blockers, "live request already spent or receipt unavailable")
		return
	}
	writeErr := json.NewEncoder(receipt).Encode(map[string]string{"source_sha": r.Source, "workflow_run": r.URL})
	syncErr := receipt.Sync()
	closeErr := receipt.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		r.Blockers = append(r.Blockers, "live receipt could not be durably recorded; request remains spent")
		return
	}
	r.Capabilities["live_request_receipt_claimed"] = true
	if !probeClaimAPI(r) {
		return
	}
	if !prepareFixture(r) {
		return
	}
	_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(private, "controller-state"))
	out, stderr, code := execute(r, "live task to Draft PR without TTY", time.Duration(r.Request.Duration+120)*time.Second, false, "altruforge", "run", r.Request.Repository, fmt.Sprintf("--max-duration=%ds", r.Request.Duration), "--max-attempts=1", "--json")
	var result struct {
		RunID   string `json:"run_id"`
		State   string `json:"state"`
		Details struct {
			RunID string `json:"run_id"`
			State string `json:"state"`
		} `json:"details"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(out), &result) == nil {
		r.CLIError = safeCLIError(result.Error.Message)
		r.RunID = result.RunID
		r.State = result.State
		if r.RunID == "" {
			r.RunID = result.Details.RunID
			r.State = result.Details.State
		}
	}
	projectCurrentFailedRun(r, private)
	for _, line := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(line, "Progress: ") {
			r.Progress = append(r.Progress, redact(line))
		}
	}
	r.Live = "failed"
	if code == 0 && r.State == "awaiting_review" && regexp.MustCompile(`^run_[a-f0-9]{32}$`).MatchString(r.RunID) {
		_, _, statusCode := execute(r, "live persisted status without TTY", 30*time.Second, true, "altruforge", "status", r.RunID, "--json")
		if statusCode == 0 {
			r.Live = "handoff_created_pending_independent_review"
			return
		}
	}
	r.Blockers = append(r.Blockers, "live task did not produce a verified awaiting_review handoff")
}

func safeCLIError(message string) string {
	switch message {
	case "cannot inspect prior coordinator claim comments", "GitHub returned malformed issue comments", "cannot submit contributor-authorized coordinator claim", "trusted coordinator grant does not match the pinned task request":
		return message
	}
	if regexp.MustCompile(`^GitHub (?:issue-comment lookup returned HTTP|rejected the coordinator claim comment with HTTP) [1-5][0-9]{2}$`).MatchString(message) {
		return message
	}
	if message != "" {
		return "unclassified_cli_error"
	}
	return ""
}

func main() {
	requestPath := flag.String("request", ".github/windows-acceptance-request.json", "trusted request JSON")
	output := flag.String("output", "", "public report JSON")
	flag.Parse()
	if *output == "" || !trustedEnvironment() {
		fmt.Fprintln(os.Stderr, "refusing acceptance outside the designated trusted-main Windows runner")
		os.Exit(2)
	}
	data, err := os.ReadFile(*requestPath)
	var q request
	if err != nil || json.Unmarshal(data, &q) != nil || !validRequest(q) {
		fmt.Fprintln(os.Stderr, "invalid bounded request")
		os.Exit(2)
	}
	r := report{Schema: "0.1", Request: q, Source: os.Getenv("GITHUB_SHA"), URL: "https://github.com/Lephiziel/altruforge/actions/runs/" + os.Getenv("GITHUB_RUN_ID"), Runner: os.Getenv("RUNNER_NAME"), Host: runtime.GOOS + "/" + runtime.GOARCH, Started: time.Now().UTC(), Checks: []observation{}, Capabilities: map[string]bool{}, Blockers: []string{}, Live: "not_run"}
	private := os.Getenv("ALTRUFORGE_ACCEPTANCE_PRIVATE")
	if !filepath.IsAbs(private) {
		fmt.Fprintln(os.Stderr, "absolute private controller directory required")
		os.Exit(2)
	}
	reportPath = *output
	if err = saveReport(&r); err != nil {
		fmt.Fprintln(os.Stderr, "cannot create evidence report")
		os.Exit(2)
	}
	acceptance(&r, private)
	r.Finished = time.Now().UTC()
	encoded, err := json.MarshalIndent(r, "", "  ")
	if err == nil {
		err = saveReport(&r)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "could not save public evidence")
		os.Exit(2)
	}
	fmt.Println(string(encoded))
	if len(r.Blockers) > 0 {
		os.Exit(1)
	}
}
