package verify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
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
	gt(t, d, "add", "-A")
	gt(t, d, "commit", "-qm", "candidate")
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

func TestFinalizeCandidateCreatesImmutableCommitFromRawWorkspace(t *testing.T) {
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "test@example.invalid")
	gt(t, d, "config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, d, "add", "README.md")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte("completed edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "space λ.txt"), []byte("new file\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Deliberately leave the Git index untouched: finalization must use raw
	// workspace content, not `git add` or the contributor-controlled index.
	workspace := GitWorkspace{Dir: d, Base: base}
	candidate, err := workspace.FinalizeCandidate(context.Background(), "run_0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD"))); got != candidate {
		t.Fatalf("HEAD=%s, candidate=%s", got, candidate)
	}
	parent := strings.TrimSpace(string(gt(t, d, "rev-parse", candidate+"^")))
	if parent != base {
		t.Fatalf("candidate parent=%s, want pinned base %s", parent, base)
	}
	snapshot, err := workspace.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.CandidateSHA != candidate || len(snapshot.Paths) != 2 {
		t.Fatalf("snapshot=%+v", snapshot)
	}
	recovered, err := workspace.FinalizeCandidate(context.Background(), "run_0123456789abcdef0123456789abcdef")
	if err != nil || recovered != candidate {
		t.Fatalf("recovered candidate=%s err=%v; want same immutable commit %s", recovered, err, candidate)
	}
}

func TestFinalizeCandidateOracleSelectionUsesImmutableTaskFileDiff(t *testing.T) {
	tests := []struct {
		name          string
		taskFile      string
		candidateFile string
	}{
		{name: "rune truncation", taskFile: "pilot/src/truncate_runes.go", candidateFile: "pilot/src/truncate_runes.go"},
		{name: "whitespace normalization", taskFile: "pilot/src/normalize_whitespace.go", candidateFile: "pilot/src/normalize_whitespace.go"},
		{name: "page range parsing", taskFile: "pilot/src/parse_page_range.go", candidateFile: "pilot/src/parse_page_range.go"},
		{name: "unrelated pilot source", taskFile: "pilot/src/truncate_runes.go", candidateFile: "pilot/src/normalize_whitespace.go"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := t.TempDir()
			gt(t, d, "init", "-q")
			// Exercise the conversion-warning path that previously polluted
			// CombinedOutput when checking an otherwise empty diff.
			gt(t, d, "config", "core.autocrlf", "true")
			gt(t, d, "config", "user.email", "test@example.invalid")
			gt(t, d, "config", "user.name", "test")
			for _, name := range []string{
				"pilot/src/truncate_runes.go",
				"pilot/src/normalize_whitespace.go",
				"pilot/src/parse_page_range.go",
				".altruforge/pilot/oracles/frozen_test.go",
			} {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(d, name)), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(d, name), []byte("base "+name+"\n"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			gt(t, d, "add", "-A")
			gt(t, d, "commit", "-qm", "base")
			base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))

			oraclePath := filepath.Join(d, ".altruforge/pilot/oracles/frozen_test.go")
			oracleBefore, err := os.ReadFile(oraclePath)
			if err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(d, filepath.FromSlash(tt.candidateFile))
			candidateSource := []byte("candidate " + tt.candidateFile + "\n")
			if err = os.WriteFile(target, candidateSource, 0600); err != nil {
				t.Fatal(err)
			}
			workspace := GitWorkspace{Dir: d, Base: base}
			candidate, err := workspace.FinalizeCandidate(context.Background(), "run_2123456789abcdef0123456789abcdef")
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD"))); got != candidate {
				t.Fatalf("HEAD=%s, candidate=%s", got, candidate)
			}
			if got := strings.TrimSpace(string(gt(t, d, "rev-parse", candidate+"^"))); got != base {
				t.Fatalf("candidate parent=%s, want pinned base %s", got, base)
			}

			// A post-finalization working-tree diff is empty. Oracle selection
			// must instead inspect the immutable candidate against its parent.
			workingDiff := gitStdout(t, d, "diff", "--name-only", "HEAD", "--", "pilot/src")
			if got := strings.TrimSpace(string(workingDiff)); got != "" {
				t.Fatalf("post-finalization working-tree diff unexpectedly reports %q", got)
			}
			candidateDiff := gitStdout(t, d, "diff", "--name-only", "HEAD^", "HEAD", "--", "pilot/src")
			changed := strings.Fields(string(candidateDiff))
			if len(changed) != 1 || changed[0] != tt.candidateFile {
				t.Fatalf("candidate source diff=%q, want only %q", changed, tt.candidateFile)
			}
			selected := len(changed) == 1 && changed[0] == tt.taskFile
			if selected != (tt.taskFile == tt.candidateFile) {
				t.Fatalf("candidate source %q selected task oracle for %q = %t", tt.candidateFile, tt.taskFile, selected)
			}
			if got, readErr := os.ReadFile(target); readErr != nil || !bytes.Equal(got, candidateSource) {
				t.Fatalf("candidate source changed after finalization: content=%q err=%v", got, readErr)
			}
			if got, readErr := os.ReadFile(oraclePath); readErr != nil || !bytes.Equal(got, oracleBefore) {
				t.Fatalf("protected oracle changed after finalization: content=%q err=%v", got, readErr)
			}
		})
	}
}

func TestFinalizeCandidateNeverRunsWorkspaceGitHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell-based Git hook fixture is Unix-only")
	}
	d := t.TempDir()
	gt(t, d, "init", "-q")
	gt(t, d, "config", "user.email", "test@example.invalid")
	gt(t, d, "config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte("base\n"), 0600); err != nil {
		t.Fatal(err)
	}
	gt(t, d, "add", "README.md")
	gt(t, d, "commit", "-qm", "base")
	base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
	marker := filepath.Join(t.TempDir(), "hook-ran")
	hookDir := filepath.Join(d, ".git", "hooks")
	if err := os.MkdirAll(hookDir, 0700); err != nil {
		t.Fatal(err)
	}
	hook := "#!/bin/sh\nprintf executed > " + shellQuote(marker) + "\n"
	hookPath := filepath.Join(hookDir, "reference-transaction")
	if err := os.WriteFile(hookPath, []byte(hook), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "README.md"), []byte("agent edit\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := (GitWorkspace{Dir: d, Base: base}).FinalizeCandidate(context.Background(), "run_1123456789abcdef0123456789abcdef"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("workspace-controlled reference-transaction hook executed: stat err=%v", err)
	}
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func TestGitWorkspaceAcceptsCheckoutLineEndingConversions(t *testing.T) {
	tests := []struct {
		name       string
		attributes string
		path       string
		blob       []byte
		working    []byte
		autoCRLF   bool
	}{
		{name: "autocrlf", path: "main.go", blob: []byte("package main\n"), working: []byte("package main\r\n"), autoCRLF: true},
		{name: "eol crlf attribute", attributes: "*.go text eol=crlf\n", path: "main.go", blob: []byte("package main\n"), working: []byte("package main\r\n")},
		{name: "disabled text preserves literal CRLF", attributes: "*.txt -text\n", path: "payload.txt", blob: []byte("literal\r\npayload\r\n"), working: []byte("literal\r\npayload\r\n"), autoCRLF: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := t.TempDir()
			if tt.name == "autocrlf" {
				globalConfig := filepath.Join(t.TempDir(), "gitconfig")
				t.Setenv("GIT_CONFIG_GLOBAL", globalConfig)
				gt(t, d, "config", "--global", "core.autocrlf", "true")
			}
			gt(t, d, "init", "-q")
			gt(t, d, "config", "user.email", "a@b.invalid")
			gt(t, d, "config", "user.name", "test")
			if tt.autoCRLF && tt.name != "autocrlf" {
				gt(t, d, "config", "core.autocrlf", "true")
			}
			if tt.attributes != "" {
				if err := os.WriteFile(filepath.Join(d, ".gitattributes"), []byte(tt.attributes), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(d, tt.path), tt.blob, 0600); err != nil {
				t.Fatal(err)
			}
			gt(t, d, "add", "-A")
			gt(t, d, "commit", "-qm", "base")
			base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
			if err := os.WriteFile(filepath.Join(d, tt.path), tt.working, 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := (GitWorkspace{Dir: d, Base: base}).Snapshot(context.Background()); err != nil {
				t.Fatalf("clean converted checkout was rejected: %v", err)
			}
		})
	}
}

func TestTreeDigestMatchesNormativeIndependentVector(t *testing.T) {
	content := []byte("package main\n")
	working := map[string]workFile{
		"src/main.go": {mode: "100644", size: int64(len(content)), contentHash: sha256.Sum256(content)},
	}
	const want = "sha256:fd7147ceaa86d6923ea384f8e012ed8db89d1f286236f65ecccb4781dd93985f"
	if got := treeDigest(working); got != want {
		t.Fatalf("treeDigest=%s, want normative vector %s", got, want)
	}
}
func TestGitWorkspaceRejectsIgnoredUntrackedFilesOutsideCandidate(t *testing.T) {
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
	if _, err := w.Snapshot(context.Background()); err == nil || !strings.Contains(err.Error(), "ignored-output") {
		t.Fatalf("ignored untracked file was not rejected as outside candidate: %v", err)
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
	gt(t, d, "add", "link")
	gt(t, d, "commit", "-qm", "candidate")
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
	gt(t, d, "add", "base")
	gt(t, d, "commit", "-qm", "candidate")
	marker := filepath.Join(t.TempDir(), "external-diff-ran")
	gt(t, d, "config", "diff.external", "touch "+marker)
	if _, err := (GitWorkspace{Dir: d, Base: base}).Diff(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("configured external diff executed: stat err=%v", err)
	}
}

func TestGitWorkspaceRejectsMismatchedGitObjectPayload(t *testing.T) {
	oid := gitBlobOID([]byte("expected"), 40)
	if err := verifyGitObject(oid, "blob", []byte("tampered")); err == nil {
		t.Fatal("object payload that does not match its pinned id was accepted")
	}
	if err := verifyGitObject(oid, "blob", []byte("expected")); err != nil {
		t.Fatalf("valid object payload rejected: %v", err)
	}
}

func TestGitWorkspaceNeverExecutesConfiguredFilters(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX filter commands to detect host execution")
	}
	for _, driver := range []string{"clean", "process"} {
		t.Run(driver, func(t *testing.T) {
			d := t.TempDir()
			gt(t, d, "init", "-q")
			gt(t, d, "config", "user.email", "a@b.invalid")
			gt(t, d, "config", "user.name", "test")
			file := filepath.Join(d, "src", "main.go")
			if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("base\n"), 0600); err != nil {
				t.Fatal(err)
			}
			gt(t, d, "add", "src/main.go")
			gt(t, d, "commit", "-qm", "base")
			base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
			marker := filepath.Join(t.TempDir(), "host-filter-ran")
			if err := os.WriteFile(filepath.Join(d, ".gitattributes"), []byte("src/main.go filter=review-r17\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("changed\n"), 0600); err != nil {
				t.Fatal(err)
			}
			gt(t, d, "add", ".")
			gt(t, d, "commit", "-qm", "candidate")
			gt(t, d, "config", "filter.review-r17."+driver, "touch "+marker+"; cat")
			w := GitWorkspace{Dir: d, Base: base}
			if _, err := w.Paths(context.Background()); err != nil {
				t.Fatalf("raw path inspection failed: %v", err)
			}
			if _, err := w.Diff(context.Background()); err != nil {
				t.Fatalf("raw diff inspection failed: %v", err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatalf("contributor-configured %s filter executed on host: %v", driver, err)
			}
		})
	}
}

func TestGitWorkspaceDetectsIndexHiddenProtectedChangesBeforeChecks(t *testing.T) {
	for _, flag := range []string{"--assume-unchanged", "--skip-worktree"} {
		t.Run(flag, func(t *testing.T) {
			d := t.TempDir()
			gt(t, d, "init", "-q")
			gt(t, d, "config", "user.email", "a@b.invalid")
			gt(t, d, "config", "user.name", "test")
			for path, content := range map[string]string{
				"src/main.go":               "base\n",
				"internal/verify/policy.go": "safe\n",
			} {
				full := filepath.Join(d, filepath.FromSlash(path))
				if err := os.MkdirAll(filepath.Dir(full), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			gt(t, d, "add", ".")
			gt(t, d, "commit", "-qm", "base")
			base := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
			gt(t, d, "update-index", flag, "internal/verify/policy.go")
			if err := os.WriteFile(filepath.Join(d, "src/main.go"), []byte("changed\n"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, "internal/verify/policy.go"), []byte("tampered\n"), 0600); err != nil {
				t.Fatal(err)
			}
			w := GitWorkspace{Dir: d, Base: base}
			head := strings.TrimSpace(string(gt(t, d, "rev-parse", "HEAD")))
			candidate, err := w.baseTree(context.Background(), head)
			if err != nil {
				t.Fatal(err)
			}
			rawFiles, err := scanWorkspace(d, candidate, len(base))
			if err != nil {
				t.Fatal(err)
			}
			if !containsPath(changedPaths(candidate, rawFiles), "internal/verify/policy.go") {
				t.Fatal("raw filesystem comparison failed to notice the protected change")
			}
			v := testVerifier()
			v.Base = base
			v.Source = w
			called := false
			v.Runner = runnerFunc(func(context.Context, []string, time.Duration) (int, bool, error) {
				called = true
				return 0, false, nil
			})
			result, err := v.Verify(context.Background(), time.Second)
			if err == nil || result.Passed || called {
				t.Fatalf("protected path not rejected before checks: %+v, %v", result, err)
			}
		})
	}
}

func containsPath(paths []string, want string) bool {
	for _, path := range paths {
		if path == want {
			return true
		}
	}
	return false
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

func gitStdout(t *testing.T, d string, args ...string) []byte {
	t.Helper()
	c := exec.Command("git", args...)
	c.Dir = d
	var stderr bytes.Buffer
	c.Stderr = &stderr
	stdout, err := c.Output()
	if err != nil {
		t.Fatalf("git %v: %v; stderr: %s", args, err, stderr.String())
	}
	return stdout
}
