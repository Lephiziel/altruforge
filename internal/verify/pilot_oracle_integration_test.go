package verify

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Keep this minimized integration fixture in sync with the public pilot setup
// PR. It executes the same protected oracle command after real candidate
// finalization without requiring network access or a pilot run.
//
//go:embed testdata/mvp15/pilot/oracle/main.go
var pilotOracleMain []byte

//go:embed testdata/mvp15/pilot/oracle/main_test.go
var pilotOracleSelectionTest []byte

//go:embed testdata/mvp15/pilot/oracles/normalize_whitespace_test.go
var pilotNormalizeOracle []byte

//go:embed testdata/mvp15/pilot/oracles/parse_page_range_test.go
var pilotParseOracle []byte

//go:embed testdata/mvp15/pilot/oracles/truncate_runes_test.go
var pilotTruncateOracle []byte

type pilotOracleCase struct {
	name           string
	taskID         string
	file           string
	implementation string
	wantPass       bool
}

func TestFinalizeCandidateRunsTaskBoundPilotOracles(t *testing.T) {
	const root = "github:SkinyFlash/altruforge-mvp15-quality-pilot#"
	tests := []pilotOracleCase{
		{
			name:   "rune truncation correct implementation",
			taskID: root + "2", file: "pilot/src/truncate_runes.go", wantPass: true,
			implementation: `package src
func TruncateRunes(s string, n int) string {
	if n <= 0 { return "" }
	r := []rune(s)
	if len(r) > n { r = r[:n] }
	return string(r)
}`,
		},
		{
			name:   "rune truncation wrong implementation",
			taskID: root + "2", file: "pilot/src/truncate_runes.go",
			implementation: `package src
func TruncateRunes(s string, n int) string { return s }`,
		},
		{
			name:   "whitespace normalization correct implementation",
			taskID: root + "3", file: "pilot/src/normalize_whitespace.go", wantPass: true,
			implementation: `package src
import ("strings"; "unicode")
func NormalizeWhitespace(s string) string {
	var b strings.Builder
	pending := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			if b.Len() > 0 { pending = true }
			continue
		}
		if pending { b.WriteByte(' '); pending = false }
		b.WriteRune(r)
	}
	return b.String()
}`,
		},
		{
			name:   "whitespace normalization wrong implementation",
			taskID: root + "3", file: "pilot/src/normalize_whitespace.go",
			implementation: `package src
func NormalizeWhitespace(s string) string { return s }`,
		},
		{
			name:   "page-range parser correct implementation",
			taskID: root + "4", file: "pilot/src/parse_page_range.go", wantPass: true,
			implementation: `package src
import ("errors"; "strconv"; "strings"; "unicode")
func ParsePageRange(s string) ([]int, error) {
	if strings.TrimFunc(s, unicode.IsSpace) == "" { return nil, errors.New("empty") }
	out := []int{}
	seen := map[int]bool{}
	for _, raw := range strings.Split(s, ",") {
		token := strings.TrimFunc(raw, unicode.IsSpace)
		if token == "" { return nil, errors.New("empty item") }
		parts := strings.Split(token, "-")
		if len(parts) > 2 { return nil, errors.New("malformed range") }
		values := make([]int, len(parts))
		for i, part := range parts {
			part = strings.TrimFunc(part, unicode.IsSpace)
			if part == "" { return nil, errors.New("empty endpoint") }
			for _, r := range part { if r < '0' || r > '9' { return nil, errors.New("not ASCII decimal") } }
			n, err := strconv.Atoi(part)
			if err != nil || n < 1 || n > 10000 { return nil, errors.New("page bound") }
			values[i] = n
		}
		first, last := values[0], values[0]
		if len(values) == 2 { last = values[1] }
		if last < first || last-first+1 > 10000-len(out) { return nil, errors.New("range bound") }
		for n := first; n <= last; n++ {
			if seen[n] { return nil, errors.New("duplicate page") }
			seen[n] = true
			out = append(out, n)
		}
	}
	return out, nil
}`,
		},
		{
			name:   "page-range parser wrong implementation",
			taskID: root + "4", file: "pilot/src/parse_page_range.go",
			implementation: `package src
func ParsePageRange(string) ([]int, error) { return []int{1}, nil }`,
		},
		{
			name:   "another task file cannot select easier oracle",
			taskID: root + "2", file: "pilot/src/normalize_whitespace.go", wantPass: false,
			implementation: `package src
func NormalizeWhitespace(s string) string { return s }`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runPilotOracleCase(t, tt)
		})
	}
}

func runPilotOracleCase(t *testing.T, tt pilotOracleCase) {
	t.Helper()
	root := t.TempDir()
	files := map[string][]byte{
		"go.mod":                                                 []byte("module github.com/SkinyFlash/altruforge-mvp15-quality-pilot\n\ngo 1.27.3\n"),
		"pilot/src/truncate_runes.go":                            []byte("package src\nfunc TruncateRunes(string, int) string { return \"\" }\n"),
		"pilot/src/normalize_whitespace.go":                      []byte("package src\nfunc NormalizeWhitespace(string) string { return \"\" }\n"),
		"pilot/src/parse_page_range.go":                          []byte("package src\nimport \"errors\"\nfunc ParsePageRange(string) ([]int, error) { return nil, errors.New(\"not implemented\") }\n"),
		".altruforge/pilot/oracle/main.go":                       pilotOracleMain,
		".altruforge/pilot/oracle/main_test.go":                  pilotOracleSelectionTest,
		".altruforge/pilot/oracles/truncate_runes_test.go":       pilotTruncateOracle,
		".altruforge/pilot/oracles/normalize_whitespace_test.go": pilotNormalizeOracle,
		".altruforge/pilot/oracles/parse_page_range_test.go":     pilotParseOracle,
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	gt(t, root, "init", "-q")
	gt(t, root, "config", "user.email", "test@example.invalid")
	gt(t, root, "config", "user.name", "test")
	gt(t, root, "add", "-A")
	gt(t, root, "commit", "-qm", "pinned base")
	base := strings.TrimSpace(string(gt(t, root, "rev-parse", "HEAD")))

	sourcePath := filepath.Join(root, filepath.FromSlash(tt.file))
	sourceBefore := files[tt.file]
	if err := os.WriteFile(sourcePath, []byte(tt.implementation), 0600); err != nil {
		t.Fatal(err)
	}
	protected := []string{
		".altruforge/pilot/oracle/main.go",
		".altruforge/pilot/oracle/main_test.go",
		".altruforge/pilot/oracles/truncate_runes_test.go",
		".altruforge/pilot/oracles/normalize_whitespace_test.go",
		".altruforge/pilot/oracles/parse_page_range_test.go",
	}
	protectedHashes := make(map[string][32]byte, len(protected))
	for _, name := range protected {
		protectedHashes[name] = sha256.Sum256(files[name])
	}

	workspace := GitWorkspace{Dir: root, Base: base}
	candidate, err := workspace.FinalizeCandidate(context.Background(), "run_3123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("FinalizeCandidate: %v", err)
	}
	changed := strings.Fields(string(gt(t, root, "diff", "--name-only", "HEAD^", "HEAD", "--", "pilot/src")))
	if len(changed) != 1 || changed[0] != tt.file {
		t.Fatalf("finalized candidate paths=%q, want only %q", changed, tt.file)
	}
	if strings.TrimSpace(string(gt(t, root, "rev-parse", candidate+"^"))) != base {
		t.Fatal("candidate is not a single child of the pinned base")
	}

	cmd := exec.Command("go", "run", ".altruforge/pilot/oracle/main.go")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "ALTRUFORGE_TASK_ID="+tt.taskID)
	output, runErr := cmd.CombinedOutput()
	passed := runErr == nil
	if passed != tt.wantPass {
		t.Fatalf("oracle result passed=%t, want %t; err=%v; output=%s", passed, tt.wantPass, runErr, output)
	}

	sourceAfter, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(sourceAfter, []byte(tt.implementation)) || bytes.Equal(sourceAfter, sourceBefore) {
		t.Fatalf("candidate source changed or did not match finalized implementation: %q", sourceAfter)
	}
	for _, name := range protected {
		content, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
		if readErr != nil {
			t.Fatal(readErr)
		}
		if got := sha256.Sum256(content); got != protectedHashes[name] {
			t.Errorf("protected oracle file %s changed while checking the candidate", name)
		}
	}
	after, err := workspace.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if after.CandidateSHA != candidate || len(after.Paths) != 1 || after.Paths[0] != tt.file {
		t.Fatalf("candidate changed during oracle: candidate=%s snapshot=%+v", candidate, after)
	}
	if got := strings.TrimSpace(string(gt(t, root, "rev-parse", "HEAD"))); got != candidate {
		t.Fatalf("oracle moved HEAD from candidate %s to %s", candidate, got)
	}
}
