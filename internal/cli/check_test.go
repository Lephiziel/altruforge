package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReportedCheckErrorPreservesExitCodeWithoutSecondJSONError(t *testing.T) {
	err := reportedExitError{exitError{code: 4, err: errors.New("evidence unavailable")}}
	if got := ExitCode(err); got != 4 {
		t.Fatalf("exit code = %d, want 4", got)
	}
	var reported interface{ jsonReportWritten() bool }
	if !errors.As(err, &reported) || !reported.jsonReportWritten() {
		t.Fatal("reported error does not identify its already-written report")
	}
}

func TestLocalChangedPathsIncludesTrackedStagedAndUntracked(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	run("init", "-q")
	run("config", "user.name", "Fixture")
	run("config", "user.email", "fixture@example.invalid")
	if err := os.MkdirAll(filepath.Join(root, "internal"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "tracked.go"), []byte("package internal\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "base")
	base := mustGitOutput(t, root, "rev-parse", "HEAD")

	if err := os.WriteFile(filepath.Join(root, "internal", "tracked.go"), []byte("package internal\n// unstaged\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "staged.go"), []byte("package internal\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "internal/staged.go")
	if err := os.WriteFile(filepath.Join(root, "internal", "new.go"), []byte("package internal\n"), 0600); err != nil {
		t.Fatal(err)
	}

	got, err := localChangedPaths(context.Background(), root, base)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"internal/new.go", "internal/staged.go", "internal/tracked.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("changed paths = %#v, want %#v", got, want)
	}
}

func TestLocalChangedPathsExcludesIgnoredUntracked(t *testing.T) {
	root := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, output)
		}
	}
	run("init", "-q")
	run("config", "user.name", "Fixture")
	run("config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("ignored.txt\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", ".gitignore")
	run("commit", "-qm", "base")
	base := mustGitOutput(t, root, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(root, "ignored.txt"), []byte("ignored\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := localChangedPaths(context.Background(), root, base)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("ignored untracked paths included: %#v", got)
	}
}

func mustGitOutput(t *testing.T, root string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
