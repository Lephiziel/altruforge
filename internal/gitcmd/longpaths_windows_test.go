//go:build windows

package gitcmd_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gh "github.com/Lephiziel/altruforge/internal/forge/github"
	"github.com/Lephiziel/altruforge/internal/verify"
)

func TestWindowsCloneKeepsLongUnicodeObjectPathsUsable(t *testing.T) {
	root := t.TempDir()
	// Make the result independent of a hosted runner's global Git defaults.
	config := filepath.Join(root, "global.gitconfig")
	if err := os.WriteFile(config, []byte("[core]\n\tlongpaths = false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(source, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "git", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("-C", source, "init", "--template=", "-q")
	if err := os.WriteFile(filepath.Join(source, "README.md"), []byte("long-path fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("-C", source, "add", "README.md")
	git("-C", source, "-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "-qm", "fixture")
	base := git("-C", source, "rev-parse", "HEAD")
	// The checkout root is usable, while its loose object path exceeds 260.
	destination := filepath.Join(root, "Длинный путь "+strings.Repeat("x", max(1, 220-len(root)-len("Длинный путь ")-1)))
	if len([]rune(filepath.Join(destination, ".git", "objects", base[:2], base[2:]))) <= 260 {
		// UTF-8 byte length differs from Windows UTF-16 for the Unicode label.
		destination += strings.Repeat("x", 20)
	}
	oldOutput, oldErr := exec.CommandContext(ctx, "git", "clone", "--no-hardlinks", "--", source, destination+"-baseline").CombinedOutput()
	t.Logf("Unconfigured clone baseline: error=%v; controlled Git output=%s", oldErr, oldOutput)
	if _, err := (gh.ExecRunner{}).Run(ctx, "git", "clone", "--no-hardlinks", "--", source, destination); err != nil {
		t.Fatalf("long Unicode clone: %v", err)
	}
	if got := git("-C", destination, "config", "--local", "--get", "core.longpaths"); got != "true" {
		t.Fatalf("long-path option not retained: %q", got)
	}
	object, err := (gh.ExecRunner{}).Run(ctx, "git", "-C", destination, "cat-file", "-p", base+":README.md")
	if err != nil || string(object) != "long-path fixture\n" {
		t.Fatalf("candidate object unreadable: %q, %v", object, err)
	}
	snapshot, err := (verify.GitWorkspace{Dir: destination, Base: base}).Snapshot(ctx)
	if err != nil || snapshot.CandidateSHA != base || snapshot.TreeDigest == "" {
		t.Fatalf("long-path verifier snapshot: %+v, %v", snapshot, err)
	}
	content, err := os.ReadFile(filepath.Join(destination, "README.md"))
	if err != nil || string(content) != "long-path fixture\n" {
		t.Fatalf("checkout content: %q, %v", content, err)
	}
}
