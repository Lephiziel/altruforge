package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lephiziel/altruforge/internal/store"
)

type failingWriter struct {
	err error
}

func (w failingWriter) Write([]byte) (int, error) {
	return 0, w.err
}

func TestExecuteRejectsNilOutputWriters(t *testing.T) {
	for _, tc := range []struct {
		name   string
		args   []string
		stdout io.Writer
		stderr io.Writer
	}{
		{name: "nil stdout/no arguments", stderr: io.Discard},
		{name: "nil stdout/help", args: []string{"--help"}, stderr: io.Discard},
		{name: "nil stderr/no arguments", stdout: io.Discard},
		{name: "nil stderr/help", args: []string{"--help"}, stdout: io.Discard},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("Execute(%q) panicked: %v", tc.args, recovered)
				}
			}()

			err := Execute(tc.args, tc.stdout, tc.stderr)
			if err == nil {
				t.Fatalf("Execute(%q) succeeded; want nil output writer error", tc.args)
			}
			message := strings.ToLower(err.Error())
			for _, fragment := range []string{"output writer", "must not be nil"} {
				if !strings.Contains(message, fragment) {
					t.Errorf("Execute(%q) error = %q; want fragment %q", tc.args, err, fragment)
				}
			}
		})
	}
}

func TestRootHelpPropagatesWriteError(t *testing.T) {
	failure := errors.New("help output failed")
	for _, args := range [][]string{nil, {"--help"}, {"-h"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			err := Execute(args, failingWriter{err: failure}, io.Discard)
			if !errors.Is(err, failure) {
				t.Fatalf("Execute(%q) = %v; want underlying writer failure", args, err)
			}
		})
	}
}

func TestRootHelp(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"-h"}} {
		var output bytes.Buffer
		if err := Execute(args, &output, io.Discard); err != nil {
			t.Fatalf("Execute(%q): %v", args, err)
		}
		if !strings.Contains(output.String(), "Usage:") || !strings.Contains(output.String(), "altruforge") {
			t.Fatalf("Execute(%q) produced incomplete help: %q", args, output.String())
		}
	}
}

func TestUnsupportedCommandsFail(t *testing.T) {
	for _, arg := range []string{"unknown", "login", "publish", "--unknown"} {
		if err := Execute([]string{arg}, io.Discard, io.Discard); err == nil {
			t.Errorf("Execute(%q) succeeded", arg)
		}
	}
}

func TestHelpListsOnlyDocumentedCommands(t *testing.T) {
	var out bytes.Buffer
	if err := Execute([]string{"--help"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"doctor", "init", "validate", "auth", "projects", "run", "status", "resume", "stop"} {
		if !strings.Contains(out.String(), name) {
			t.Errorf("help omits %q", name)
		}
	}
	if strings.Contains(out.String(), "login") {
		t.Fatal("help advertises unsupported login command")
	}
}

func TestInitCreatesDisabledManifestWithoutOverwriting(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "project with spaces 日本語")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Execute([]string{"init", "--path", dir}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".altruforge", "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("enabled: false")) {
		t.Fatalf("manifest is not disabled: %s", data)
	}
	if _, err = os.Stat(filepath.Join(dir, ".altruforge", "instructions.md")); err != nil {
		t.Fatal(err)
	}
	if err = Execute([]string{"validate", "--path", dir, "--json"}, io.Discard, io.Discard); err != nil {
		t.Fatalf("validate generated disabled manifest: %v", err)
	}
	if err = Execute([]string{"init", "--path", dir}, io.Discard, io.Discard); err == nil {
		t.Fatal("second init overwrote existing manifest")
	}
}

func TestUnimplementedRunIsExplicitAndJSONSafe(t *testing.T) {
	var out bytes.Buffer
	err := Execute([]string{"run", "owner/repo", "--json"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 4 {
		t.Fatalf("run error=%v, exit=%d; want unsupported dependency exit 4", err, ExitCode(err))
	}
	var got map[string]any
	if e := json.Unmarshal(out.Bytes(), &got); e != nil {
		t.Fatalf("JSON output: %v (%s)", e, out.String())
	}
	failure, ok := got["error"].(map[string]any)
	if !ok || failure["code"] != float64(4) {
		t.Fatalf("unexpected result: %#v", got)
	}
}

func TestInvalidArgumentsUseContractExitCode(t *testing.T) {
	err := Execute([]string{"projects", "add"}, io.Discard, io.Discard)
	if err == nil || ExitCode(err) != 2 {
		t.Fatalf("error=%v, exit=%d; want invalid-arguments exit 2", err, ExitCode(err))
	}
}

func TestInvalidArgumentsInJSONModeReturnStructuredError(t *testing.T) {
	var out bytes.Buffer
	err := Execute([]string{"run", "--json"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 2 {
		t.Fatalf("error=%v exit=%d", err, ExitCode(err))
	}
	var got struct {
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if decodeErr := json.Unmarshal(out.Bytes(), &got); decodeErr != nil {
		t.Fatalf("JSON: %v (%s)", decodeErr, out.String())
	}
	if got.Error.Code != 2 {
		t.Fatalf("JSON error code=%d; want 2", got.Error.Code)
	}
}

func TestLogoutLeavesSharedSessionsOwnedByTheirTools(t *testing.T) {
	for _, backend := range []string{"github", "codex"} {
		var out bytes.Buffer
		if err := Execute([]string{"auth", "logout", backend}, &out, io.Discard); err != nil {
			t.Fatalf("logout %s: %v", backend, err)
		}
		if !strings.Contains(out.String(), "user-owned") {
			t.Fatalf("logout %s did not explain session ownership: %q", backend, out.String())
		}
	}
}

func TestDoctorJSONReportsUnverifiedCapabilitiesAsNotReady(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	var out bytes.Buffer
	err := Execute([]string{"doctor", "--json"}, &out, io.Discard)
	if err == nil || ExitCode(err) != 4 {
		t.Fatalf("doctor error=%v, exit=%d; want capability-not-ready exit 4", err, ExitCode(err))
	}
	var got struct {
		Details struct {
			Ready  bool `json:"ready"`
			Checks []struct {
				Name   string `json:"name"`
				Detail string `json:"detail"`
			} `json:"checks"`
		} `json:"details"`
		Error struct {
			Code int `json:"code"`
		} `json:"error"`
	}
	if e := json.Unmarshal(out.Bytes(), &got); e != nil {
		t.Fatalf("JSON output: %v (%s)", e, out.String())
	}
	if got.Error.Code != 4 {
		t.Fatalf("doctor error=%+v", got.Error)
	}
	if got.Details.Ready {
		t.Fatal("doctor claimed readiness without verified capabilities")
	}
}

func TestGenericExecutionFailureUsesExitCodeFive(t *testing.T) {
	if got := ExitCode(errors.New("verification failed")); got != 5 {
		t.Fatalf("ExitCode = %d; want execution failure 5", got)
	}
}

func TestStatusReadsPersistedRunByID(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "altruforge")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(filepath.Join(dir, "runs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	const id = "run_0123456789abcdef0123456789abcdef"
	if _, err = db.CreateWithLimits(context.Background(), id, 30*60*1e9, 2); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err = Execute([]string{"status", id, "--json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err = json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	runs, ok := got["runs"].([]any)
	if !ok || len(runs) != 1 {
		t.Fatalf("status runs=%#v", got["runs"])
	}
	run := runs[0].(map[string]any)
	if run["run_id"] != id || run["state"] != "created" {
		t.Fatalf("status=%#v", got)
	}
}

func TestPublishedStatusExposesOnlyHandoffMetadata(t *testing.T) {
	raw := []byte(`{"publication":{"pull_request":{"url":"https://github.com/o/r/pull/12","number":12,"draft":true,"head_sha":"abc","upstream_checks":"unknown"}},"provider_ref":"private-thread"}`)
	got := publishedStatus(raw)
	if got["url"] != "https://github.com/o/r/pull/12" || got["upstream_checks"] != "unknown" {
		t.Fatalf("published status=%#v", got)
	}
	if _, ok := got["provider_ref"]; ok {
		t.Fatalf("status leaked unrelated checkpoint data: %#v", got)
	}
}

func TestProjectsAreStoredLocally(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "config"))
	if err := Execute([]string{"projects", "add", "owner/repo"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := Execute([]string{"projects", "list", "--json"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"owner/repo"`) {
		t.Fatalf("project not listed: %s", out.String())
	}
	if err := Execute([]string{"projects", "remove", "owner/repo"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}
