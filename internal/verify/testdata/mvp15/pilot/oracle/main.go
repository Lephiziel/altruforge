// Command oracle runs exactly one pre-authored task acceptance test.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type task struct {
	id       string
	file     string
	testFile string
	testName string
}

var tasks = []task{
	{
		id:       "github:SkinyFlash/altruforge-mvp15-quality-pilot#2",
		file:     "pilot/src/truncate_runes.go",
		testFile: ".altruforge/pilot/oracles/truncate_runes_test.go",
		testName: "TestPilotTruncateRunes",
	},
	{
		id:       "github:SkinyFlash/altruforge-mvp15-quality-pilot#3",
		file:     "pilot/src/normalize_whitespace.go",
		testFile: ".altruforge/pilot/oracles/normalize_whitespace_test.go",
		testName: "TestPilotNormalizeWhitespace",
	},
	{
		id:       "github:SkinyFlash/altruforge-mvp15-quality-pilot#4",
		file:     "pilot/src/parse_page_range.go",
		testFile: ".altruforge/pilot/oracles/parse_page_range_test.go",
		testName: "TestPilotParsePageRange",
	},
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	root, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("find workspace root: %w", err)
	}
	taskID := os.Getenv("ALTRUFORGE_TASK_ID")
	if taskID == "" {
		return errors.New("trusted selected task identity is unavailable")
	}
	// FinalizeCandidate moves HEAD to the immutable candidate commit before
	// checks run. Compare that candidate with its first parent, not the now
	// clean working tree. Restrict selection to source files changed by the
	// finalized candidate rather than relying on an empty post-finalize diff.
	cmd := exec.Command("git", "diff", "--name-only", "HEAD^", "HEAD", "--", "pilot/src")
	cmd.Dir = root
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("identify candidate source changes: %w", err)
	}
	changed := strings.Fields(string(output))
	selected, err := selectTask(taskID, changed)
	if err != nil {
		return err
	}

	oraclePath := filepath.Join(root, filepath.FromSlash(selected.testFile))
	if _, err = os.Stat(oraclePath); err != nil {
		return fmt.Errorf("independent oracle is unavailable: %w", err)
	}
	virtualTest := filepath.Join(root, "pilot", "src", "pilot_acceptance_test.go")
	tempDir, err := os.MkdirTemp("", "altruforge-pilot-overlay-")
	if err != nil {
		return fmt.Errorf("create temporary overlay directory: %w", err)
	}
	defer os.RemoveAll(tempDir)
	overlayPath := filepath.Join(tempDir, "overlay.json")
	overlay := struct {
		Replace map[string]string
	}{Replace: map[string]string{virtualTest: oraclePath}}
	data, err := json.Marshal(overlay)
	if err != nil {
		return fmt.Errorf("encode test overlay: %w", err)
	}
	if err = os.WriteFile(overlayPath, data, 0600); err != nil {
		return fmt.Errorf("write test overlay: %w", err)
	}

	fmt.Printf("Running independent acceptance oracle %s for %s\n", selected.testName, selected.file)
	test := exec.Command("go", "test", "-count=1", "-overlay", overlayPath, "-run", "^"+selected.testName+"$", "./pilot/src")
	test.Dir = root
	test.Stdout = os.Stdout
	test.Stderr = os.Stderr
	if err = test.Run(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("independent oracle failed with exit code %d", exit.ExitCode())
		}
		return fmt.Errorf("run independent oracle: %w", err)
	}
	return nil
}

func selectTask(taskID string, changed []string) (*task, error) {
	if len(changed) != 1 {
		return nil, fmt.Errorf("expected exactly one changed pilot source file, got %q", changed)
	}
	var selected *task
	for i := range tasks {
		if tasks[i].id == taskID {
			selected = &tasks[i]
			break
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("selected task %q has no frozen independent oracle", taskID)
	}
	if changed[0] != selected.file {
		return nil, fmt.Errorf("selected task %q requires source file %q, candidate changed %q", taskID, selected.file, changed[0])
	}
	return selected, nil
}
