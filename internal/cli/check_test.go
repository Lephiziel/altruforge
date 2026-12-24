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
	"time"

	"github.com/Lephiziel/altruforge/internal/executor"
	"github.com/Lephiziel/altruforge/internal/manifest"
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

func TestMaterializeBaseUsesGitBlobsDespiteExportIgnore(t *testing.T) {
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
	if err := os.WriteFile(filepath.Join(root, ".gitattributes"), []byte("internal/regression_test.go export-ignore\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "internal"), 0700); err != nil {
		t.Fatal(err)
	}
	want := []byte("package internal\nfunc regressionAssertion() bool { return false }\n")
	if err := os.WriteFile(filepath.Join(root, "internal", "regression_test.go"), want, 0600); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-qm", "base")
	base := mustGitOutput(t, root, "rev-parse", "HEAD")

	target := t.TempDir()
	if err := materializeBase(context.Background(), root, base, target); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(target, "internal", "regression_test.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("materialized blob = %q, want %q", got, want)
	}
}

func TestResolveGitRootFromSubdirectory(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("git", "-C", root, "init", "-q")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("initialize fixture repository: %v: %s", err, output)
	}
	subdir := filepath.Join(root, "src", "nested")
	if err := os.MkdirAll(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	got, err := resolveGitRoot(context.Background(), subdir)
	if err != nil {
		t.Fatal(err)
	}
	gotInfo, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	wantInfo, err := os.Stat(root)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(gotInfo, wantInfo) {
		t.Fatalf("resolved root %q and expected root %q are not the same directory", got, root)
	}
}

func TestExecuteLocalChecksAppliesPerCheckAndOverallDeadlines(t *testing.T) {
	checks := []manifest.Check{
		{ID: "slow", TimeoutSeconds: 1, Required: true},
		{ID: "fast", TimeoutSeconds: 1, Required: true},
	}
	calls := 0
	results, err := executeLocalChecks(context.Background(), checks, func(ctx context.Context, check manifest.Check) (executor.Result, error) {
		calls++
		if check.ID == "slow" {
			<-ctx.Done()
			return executor.Result{TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}, ctx.Err()
		}
		return executor.Result{ExitCode: 0}, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || results[0].Status != "failed" || !results[0].TimedOut || results[1].Status != "passed" {
		t.Fatalf("per-check timeout results = %#v; calls = %d", results, calls)
	}

	totalCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	calls = 0
	results, err = executeLocalChecks(totalCtx, checks, func(ctx context.Context, _ manifest.Check) (executor.Result, error) {
		calls++
		<-ctx.Done()
		return executor.Result{TimedOut: errors.Is(ctx.Err(), context.DeadlineExceeded)}, ctx.Err()
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || len(results) != 2 || !results[0].TimedOut || !results[1].TimedOut ||
		results[0].Status != "failed" || results[1].Status != "failed" {
		t.Fatalf("overall deadline results = %#v; calls = %d", results, calls)
	}
}

func TestOverlayRejectsSymlinkEscapeBeforeWriting(t *testing.T) {
	sourceRoot, targetRoot, external := t.TempDir(), t.TempDir(), t.TempDir()
	sentinel := filepath.Join(external, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(targetRoot, "internal"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(targetRoot, "internal", "escape")); err != nil {
		t.Skipf("symlinks unavailable on this host: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(sourceRoot, "internal", "escape"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceRoot, "internal", "escape", "sentinel.txt"), []byte("overwritten"), 0600); err != nil {
		t.Fatal(err)
	}

	err := overlayCandidateFile(sourceRoot, targetRoot, "internal/escape/sentinel.txt")
	if err == nil {
		t.Fatal("expected symlink destination to be rejected")
	}
	got, readErr := os.ReadFile(sentinel)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != "unchanged" {
		t.Fatalf("outside sentinel was overwritten: %q", got)
	}
}

func TestExecuteLocalChecksStopsAfterCandidateMutation(t *testing.T) {
	candidate := filepath.Join(t.TempDir(), "candidate.txt")
	if err := os.WriteFile(candidate, []byte("initial"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := localTreeDigest(filepath.Dir(candidate))
	if err != nil {
		t.Fatal(err)
	}
	checks := []manifest.Check{
		{ID: "mutate", TimeoutSeconds: 1, Required: true},
		{ID: "restore", TimeoutSeconds: 1, Required: true},
	}
	calls := 0
	results, err := executeLocalChecks(context.Background(), checks, func(context.Context, manifest.Check) (executor.Result, error) {
		calls++
		if calls == 1 {
			if writeErr := os.WriteFile(candidate, []byte("mutated"), 0600); writeErr != nil {
				t.Fatal(writeErr)
			}
		} else if writeErr := os.WriteFile(candidate, []byte("initial"), 0600); writeErr != nil {
			t.Fatal(writeErr)
		}
		return executor.Result{ExitCode: 0}, nil
	}, func() error {
		after, digestErr := localTreeDigest(filepath.Dir(candidate))
		if digestErr != nil {
			return digestErr
		}
		if after != before {
			return errors.New("candidate changed during verification")
		}
		return nil
	})
	if err == nil {
		t.Fatal("expected candidate mutation to abort verification")
	}
	if calls != 1 || len(results) != 1 {
		t.Fatalf("checks continued after mutation: calls=%d results=%#v", calls, results)
	}
}

func TestLocalTreeDigestChangesWhenSymlinkBecomesRegularFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "candidate")
	if err := os.Symlink("payload", path); err != nil {
		t.Skipf("symlinks unavailable on this host: %v", err)
	}
	symlinkDigest, err := localTreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("payload"), 0777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0777); err != nil {
		t.Fatal(err)
	}
	regularDigest, err := localTreeDigest(root)
	if err != nil {
		t.Fatal(err)
	}
	if symlinkDigest == regularDigest {
		t.Fatalf("digest did not change across file-type replacement: %s", symlinkDigest)
	}
}

func TestVerifyCheckoutUnchangedDetectsNewTrackedChange(t *testing.T) {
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
	for _, name := range []string{"changed.go", "other.go"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("package fixture\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	run("add", ".")
	run("commit", "-qm", "base")
	base := mustGitOutput(t, root, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(root, "changed.go"), []byte("package fixture\n// initial change\n"), 0600); err != nil {
		t.Fatal(err)
	}
	initialPaths, err := localChangedPaths(context.Background(), root, base)
	if err != nil {
		t.Fatal(err)
	}
	initialFingerprint, err := sourceFingerprint(root, initialPaths)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other.go"), []byte("package fixture\n// changed during check\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyCheckoutUnchanged(root, base, initialPaths, initialFingerprint); err == nil {
		t.Fatal("expected newly modified tracked path to invalidate the checkout snapshot")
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
