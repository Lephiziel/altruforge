package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lephiziel/altruforge/internal/publish"
)

func TestCandidateDiffUsesImmutableResultNotMutableWorkspace(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "test")
	file := filepath.Join(dir, "candidate.txt")
	if err := os.WriteFile(file, []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "candidate.txt")
	run("commit", "-qm", "base")
	base := run("rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("reviewed result\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run("add", "candidate.txt")
	run("commit", "-qm", "result")
	result := run("rev-parse", "HEAD")
	if err := os.WriteFile(file, []byte("unreviewed workspace mutation\n"), 0600); err != nil {
		t.Fatal(err)
	}
	diff, err := candidateDiff(context.Background(), publish.Evidence{Workspace: dir, BaseSHA: base, ResultSHA: result})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+reviewed result") || strings.Contains(diff, "unreviewed workspace mutation") {
		t.Fatalf("review diff did not match immutable result: %q", diff)
	}
}
