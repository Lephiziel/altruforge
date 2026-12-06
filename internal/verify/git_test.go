package verify

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitWorkspaceTracksUntrackedUnicodeAndBoundsDiff(t *testing.T) {
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "a@b.invalid")
	gt(t, d, "config", "user.name", "test")
	os.WriteFile(filepath.Join(d, "base"), []byte("old\n"), 0600)
	gt(t, d, "add", "base")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	os.WriteFile(filepath.Join(d, "base"), []byte("new\n"), 0600)
	u := "space λ.txt"
	os.WriteFile(filepath.Join(d, u), []byte("untracked body"), 0600)
	w := GitWorkspace{Dir: d, Base: base}
	paths, e := w.Paths(context.Background())
	if e != nil || len(paths) != 2 {
		t.Fatalf("paths=%v err=%v", paths, e)
	}
	diff, e := w.Diff(context.Background())
	if e != nil || !strings.Contains(diff, "untracked body") || !strings.Contains(diff, u) {
		t.Fatalf("diff=%q err=%v", diff, e)
	}
	w.MaxDiffBytes = 8
	if _, e = w.Diff(context.Background()); e == nil {
		t.Fatal("oversized diff accepted")
	}
}
func TestGitWorkspaceIncludesIgnoredUntrackedPaths(t *testing.T) {
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "a@b.invalid")
	gt(t, d, "config", "user.name", "test")
	os.WriteFile(filepath.Join(d, ".gitignore"), []byte("ignored-output\n"), 0600)
	os.WriteFile(filepath.Join(d, "base"), []byte("base\n"), 0600)
	gt(t, d, "add", ".gitignore", "base")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	os.WriteFile(filepath.Join(d, "ignored-output"), []byte("generated\n"), 0600)
	w := GitWorkspace{Dir: d, Base: base}
	paths, err := w.Paths(context.Background())
	if err != nil || len(paths) != 1 || paths[0] != "ignored-output" {
		t.Fatalf("ignored untracked path omitted: %v, %v", paths, err)
	}
	diff, err := w.Diff(context.Background())
	if err != nil || !strings.Contains(diff, "generated") {
		t.Fatalf("ignored untracked file omitted from diff: %q, %v", diff, err)
	}
}
func TestGitWorkspaceRejectsSymlinkEscape(t *testing.T) {
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "a@b.invalid")
	gt(t, d, "config", "user.name", "test")
	os.WriteFile(filepath.Join(d, "base"), []byte("x"), 0600)
	gt(t, d, "add", "base")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	outside := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(outside, []byte("secret"), 0600)
	if e := os.Symlink(outside, filepath.Join(d, "link")); e != nil {
		t.Skip(e)
	}
	if _, e := (GitWorkspace{Dir: d, Base: base}).Diff(context.Background()); e == nil {
		t.Fatal("symlink escape accepted")
	}
}
func TestGitWorkspaceDisablesConfiguredExternalDiff(t *testing.T) {
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "a@b.invalid")
	gt(t, d, "config", "user.name", "test")
	os.WriteFile(filepath.Join(d, "base"), []byte("old\n"), 0600)
	gt(t, d, "add", "base")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	os.WriteFile(filepath.Join(d, "base"), []byte("new\n"), 0600)
	marker := filepath.Join(t.TempDir(), "external-diff-ran")
	gt(t, d, "config", "diff.external", "touch "+marker)
	if _, err := (GitWorkspace{Dir: d, Base: base}).Diff(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("configured external diff executed: stat err=%v", err)
	}
}
func gt(t *testing.T, d string, args ...string) []byte {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = d
	b, e := c.CombinedOutput()
	if e != nil {
		t.Fatalf("git %v: %v %s", args, e, b)
	}
	return b
}
