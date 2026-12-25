package workspace

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPrepareLocalPinsDisposableSnapshotWithoutChangingDirtySource(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source repo")
	gitTest(t, source, "init", "-b", "main")
	gitTest(t, source, "config", "user.name", "Fixture")
	gitTest(t, source, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, source, "add", ".")
	gitTest(t, source, "commit", "-m", "base")
	gitTest(t, source, "remote", "add", "origin", "https://github.com/Example/Repo.git")
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("user change\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "untracked.txt"), []byte("untracked\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSpace(gitTest(t, source, "rev-parse", "HEAD"))

	destination := filepath.Join(root, "candidate workspace")
	result, err := PrepareLocal(context.Background(), LocalRequest{
		Repository: source, TaskID: "local:AF-06", Destination: destination, Authorized: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.BaseCommit != base || result.Repository != "example/repo" || result.TaskID != "local:AF-06" {
		t.Fatalf("unexpected local result: %+v", result)
	}
	if got := strings.TrimSpace(gitTest(t, destination, "rev-parse", "HEAD")); got != base {
		t.Fatalf("workspace HEAD = %q, want %q", got, base)
	}
	if strings.TrimSpace(gitTest(t, destination, "remote")) != "" {
		t.Fatal("local workspace retained a remote")
	}
	if got, err := os.ReadFile(filepath.Join(source, "tracked.txt")); err != nil || string(got) != "user change\n" {
		t.Fatalf("source working change was not preserved: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(source, "untracked.txt")); err != nil {
		t.Fatalf("source untracked file was not preserved: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destination, "untracked.txt")); !os.IsNotExist(err) {
		t.Fatalf("uncommitted source file leaked into workspace: %v", err)
	}
}

func TestPrepareLocalRejectsMissingAuthorizationAndAmbiguousIdentity(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "repo")
	gitTest(t, source, "init", "-b", "main")
	gitTest(t, source, "config", "user.name", "Fixture")
	gitTest(t, source, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, source, "add", ".")
	gitTest(t, source, "commit", "-m", "base")
	dest := filepath.Join(root, "workspace")
	_, err := PrepareLocal(context.Background(), LocalRequest{Repository: source, TaskID: "task", Destination: dest})
	if err == nil || !strings.Contains(err.Error(), "authorization") {
		t.Fatalf("missing authorization error = %v", err)
	}
	gitTest(t, source, "remote", "add", "origin", "https://github.com/example/repo.git")
	gitTest(t, source, "remote", "add", "backup", "https://github.com/example/repo.git")
	_, err = PrepareLocal(context.Background(), LocalRequest{
		Repository: source, TaskID: "task", Destination: dest, Authorized: true,
	})
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("ambiguous repository identity error = %v", err)
	}
}

func TestPrepareLocalRejectsWorkspaceInsideSourceCheckout(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "repo")
	gitTest(t, source, "init", "-b", "main")
	gitTest(t, source, "config", "user.name", "Fixture")
	gitTest(t, source, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, source, "add", ".")
	gitTest(t, source, "commit", "-m", "base")
	gitTest(t, source, "remote", "add", "origin", "https://github.com/example/repo.git")
	destination := filepath.Join(source, "candidate-workspace")
	_, err := PrepareLocal(context.Background(), LocalRequest{
		Repository: source, TaskID: "task-1", Destination: destination, Authorized: true,
	})
	if err == nil || !strings.Contains(err.Error(), "outside the source checkout") {
		t.Fatalf("workspace-inside-source error = %v", err)
	}
	if _, err := os.Stat(destination); !os.IsNotExist(err) {
		t.Fatalf("rejected destination changed source checkout: %v", err)
	}
}

func TestPrepareLocalRejectedNestedDestinationCreatesNoParents(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "repo")
	gitTest(t, source, "init", "-b", "main")
	gitTest(t, source, "config", "user.name", "Fixture")
	gitTest(t, source, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, source, "add", ".")
	gitTest(t, source, "commit", "-m", "base")
	gitTest(t, source, "remote", "add", "origin", "https://github.com/example/repo.git")

	parent := filepath.Join(source, "new-parent", "nested")
	destination := filepath.Join(parent, "worker")
	_, err := PrepareLocal(context.Background(), LocalRequest{
		Repository: source, TaskID: "task-1", Destination: destination, Authorized: true,
	})
	if err == nil || !strings.Contains(err.Error(), "outside the source checkout") {
		t.Fatalf("nested destination error = %v", err)
	}
	if _, err = os.Lstat(filepath.Join(source, "new-parent")); !os.IsNotExist(err) {
		t.Fatalf("rejected destination created source parent directories: %v", err)
	}
}

func TestPrepareLocalDoesNotLaunchGitHubCLI(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "repo")
	gitTest(t, source, "init", "-b", "main")
	gitTest(t, source, "config", "user.name", "Fixture")
	gitTest(t, source, "config", "user.email", "fixture@example.invalid")
	if err := os.WriteFile(filepath.Join(source, "tracked.txt"), []byte("base\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitTest(t, source, "add", ".")
	gitTest(t, source, "commit", "-m", "base")
	gitTest(t, source, "remote", "add", "origin", "https://github.com/example/repo.git")

	bin := filepath.Join(root, "bin")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	gitName := "git" + filepath.Ext(gitPath)
	if err = copyFixtureExecutable(gitPath, filepath.Join(bin, gitName)); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		if err = copyFixtureExecutable(gitPath, filepath.Join(bin, "gh.exe")); err != nil {
			t.Fatal(err)
		}
	} else {
		if err = os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nexit 99\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	_, err = PrepareLocal(context.Background(), LocalRequest{
		Repository: source, TaskID: "task-1", Destination: filepath.Join(root, "workspace"), Authorized: true,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func copyFixtureExecutable(source, destination string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return os.WriteFile(destination, data, 0o700)
}

func gitTest(t *testing.T, dir string, args ...string) string {
	t.Helper()
	if dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}
