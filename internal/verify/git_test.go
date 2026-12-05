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
