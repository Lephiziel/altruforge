package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Lephiziel/altruforge/internal/executor"
	"github.com/Lephiziel/altruforge/internal/manifest"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

type localCheck struct {
	ID       string `json:"id"`
	Required bool   `json:"required"`
	Status   string `json:"status"`
	ExitCode *int   `json:"exit_code"`
	TimedOut bool   `json:"timed_out"`
	Detail   string `json:"detail"`
}

type localCheckReport struct {
	SchemaVersion         string       `json:"schema_version"`
	Status                string       `json:"status"`
	BaseSHA               string       `json:"base_sha"`
	PolicyDigest          string       `json:"policy_digest"`
	CandidateID           string       `json:"candidate_id"`
	CandidateTreeDigest   string       `json:"candidate_tree_digest"`
	ChangedPaths          []string     `json:"changed_paths"`
	ReproducibleCommand   string       `json:"reproducible_command"`
	Checks                []localCheck `json:"checks"`
	Comparison            any          `json:"comparison"`
	PublicationAuthorized bool         `json:"publication_authorized"`
	Summary               string       `json:"summary"`
}

type reportedExitError struct {
	exitError
}

func (reportedExitError) jsonReportWritten() bool { return true }
func (e reportedExitError) As(target any) bool {
	if coded, ok := target.(*exitError); ok {
		*coded = e.exitError
		return true
	}
	return false
}

func newCheckCommand() *cobra.Command {
	var base string
	var jsonMode bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Check a local change without a model",
		Args:  cobra.NoArgs,
	}
	cmd.Flags().StringVar(&base, "base", "", "Base revision containing the reviewed policy")
	cmd.Flags().BoolVar(&jsonMode, "json", false, "Write structured JSON")
	_ = cmd.MarkFlagRequired("base")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		report, err := runLocalCheck(cmd.Context(), base)
		if err != nil {
			return err
		}
		human := fmt.Sprintf("Local check: %s\nBase: %s\nCandidate tree: %s\nReproduce: %s\n", report.Status, report.BaseSHA, report.CandidateTreeDigest, report.ReproducibleCommand)
		for _, check := range report.Checks {
			human += fmt.Sprintf("%s: %s", check.ID, check.Status)
			if check.ExitCode != nil {
				human += fmt.Sprintf(" (exit %d)", *check.ExitCode)
			}
			human += "\n"
		}
		human += report.Summary
		if err := output(cmd, jsonMode, report, human); err != nil {
			return err
		}
		switch report.Status {
		case "passed":
			return nil
		case "unavailable":
			return reportedExitError{exitError{code: 4, err: errors.New(report.Summary)}}
		default:
			return reportedExitError{exitError{code: 5, err: errors.New(report.Summary)}}
		}
	}
	return cmd
}

func runLocalCheck(ctx context.Context, revision string) (localCheckReport, error) {
	workingDir, err := os.Getwd()
	if err != nil {
		return localCheckReport{}, err
	}
	root, err := resolveGitRoot(ctx, workingDir)
	if err != nil {
		return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("resolve Git working tree: %w", err)}
	}
	base, err := gitOutput(ctx, root, "rev-parse", "--verify", "--end-of-options", revision+"^{commit}")
	if err != nil {
		return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("resolve base revision: %w", err)}
	}
	base = strings.TrimSpace(base)
	if len(base) != 40 && len(base) != 64 {
		return localCheckReport{}, exitError{code: 2, err: errors.New("base did not resolve to a full commit object ID")}
	}
	manifestBytes, err := gitOutput(ctx, root, "show", base+":.altruforge/project.yaml")
	if err != nil {
		return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("read reviewed manifest at base: %w", err)}
	}
	var decoded manifest.Manifest
	decoder := yaml.NewDecoder(strings.NewReader(manifestBytes))
	decoder.KnownFields(true)
	if err = decoder.Decode(&decoded); err != nil {
		return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("decode reviewed manifest: %w", err)}
	}
	instructions := make(map[string]string, len(decoded.Instructions))
	for _, path := range decoded.Instructions {
		data, showErr := gitOutput(ctx, root, "show", base+":"+path)
		if showErr != nil {
			return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("read reviewed instruction %q: %w", path, showErr)}
		}
		instructions[path] = data
	}
	policy, err := manifest.LoadFiles(strings.NewReader(manifestBytes), base, manifest.ContributorLimits{}, instructions)
	if err != nil {
		return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("load reviewed policy: %w", err)}
	}

	paths, err := localChangedPaths(ctx, root, base)
	if err != nil {
		return localCheckReport{}, err
	}
	for _, path := range paths {
		if !policy.Manifest.Policy.Allowed(path) || strings.HasPrefix(strings.ToLower(path), "internal/verify/") ||
			strings.HasPrefix(strings.ToLower(path), "internal/manifest/") ||
			strings.HasPrefix(strings.ToLower(path), "internal/executor/") ||
			path == ".altruforge/project.yaml" {
			return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("candidate path violates reviewed scope: %s", path)}
		}
	}
	sourceBefore, err := sourceFingerprint(root, paths)
	if err != nil {
		return localCheckReport{}, err
	}

	workspace, err := executor.PrepareWorkspace("")
	if err != nil {
		return localCheckReport{}, err
	}
	defer workspace.Cleanup()
	if err = materializeBase(ctx, root, base, workspace.Path()); err != nil {
		return localCheckReport{}, err
	}
	for _, path := range paths {
		if err = overlayCandidateFile(root, workspace.Path(), path); err != nil {
			return localCheckReport{}, exitError{code: 2, err: err}
		}
	}
	sourceAfterCapture, err := sourceFingerprint(root, paths)
	if err != nil || sourceAfterCapture != sourceBefore {
		return localCheckReport{}, errors.New("source checkout changed while candidate bytes were captured")
	}
	before, err := localTreeDigest(workspace.Path())
	if err != nil {
		return localCheckReport{}, err
	}
	sum := sha256.Sum256([]byte(base + "\x00" + before))
	candidateSHA := hex.EncodeToString(sum[:])
	report := localCheckReport{
		SchemaVersion: "0.1", Status: "passed", BaseSHA: base,
		PolicyDigest: "sha256:" + policy.PolicyDigest, CandidateID: "sha256:" + candidateSHA,
		CandidateTreeDigest: before, ChangedPaths: paths,
		ReproducibleCommand: "altruforge check --base " + base,
		Checks:              []localCheck{}, Comparison: nil, PublicationAuthorized: false,
	}

	totalBudget := time.Duration(policy.Manifest.Limits.MaxDurationSeconds) * time.Second
	runCtx, cancel := context.WithTimeout(ctx, totalBudget)
	defer cancel()
	docker, lookErr := exec.LookPath("docker")
	if lookErr != nil {
		return unavailableReport(report, policy.Manifest.Checks, "Docker isolation is unavailable")
	}
	engine := executor.Executor{Docker: docker}
	prepared, prepErr := engine.Prepare(runCtx, policy.Manifest.Execution, func(context.Context, executor.Identity) error { return nil })
	if prepErr != nil {
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			report.Checks, _ = executeLocalChecks(runCtx, policy.Manifest.Checks, nil, nil)
			report.Status = "failed"
			report.Summary = "Total verification budget exceeded while preparing isolation; this is not authorization to publish."
			return report, nil
		}
		return unavailableReport(report, policy.Manifest.Checks, "Docker isolation or required resource controls are unavailable")
	}
	report.Checks, err = executeLocalChecks(runCtx, policy.Manifest.Checks, func(checkCtx context.Context, check manifest.Check) (executor.Result, error) {
		return engine.Run(checkCtx, workspace, prepared, check.Argv, nil)
	}, func() error {
		after, hashErr := localTreeDigest(workspace.Path())
		if hashErr != nil || after != before {
			return errors.New("candidate changed during verification")
		}
		return verifyCheckoutUnchanged(root, base, paths, sourceBefore)
	})
	if err != nil {
		return localCheckReport{}, exitError{code: 5, err: err}
	}
	for _, entry := range report.Checks {
		if entry.Required && entry.Status != "passed" {
			if entry.Status == "unavailable" && !entry.TimedOut {
				report.Status = "unavailable"
			} else {
				report.Status = "failed"
			}
		}
	}
	if err = verifyCheckoutUnchanged(root, base, paths, sourceBefore); err != nil {
		return localCheckReport{}, exitError{code: 5, err: err}
	}
	after, hashErr := localTreeDigest(workspace.Path())
	if hashErr != nil || after != before {
		return localCheckReport{}, exitError{code: 5, err: errors.New("candidate changed during verification")}
	}
	switch report.Status {
	case "passed":
		report.Summary = "All required local checks passed; this is not authorization to publish."
	case "failed":
		report.Summary = "One or more required local checks failed; this is not authorization to publish."
	default:
		report.Summary = "Required local check evidence is unavailable; this is not authorization to publish."
	}
	return report, nil
}

func resolveGitRoot(ctx context.Context, workingDir string) (string, error) {
	root, err := gitOutput(ctx, workingDir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return "", errors.New("Git returned an empty working-tree root")
	}
	absolute, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

func verifyCheckoutUnchanged(root, base string, expectedPaths []string, expectedFingerprint string) error {
	integrityCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	currentPaths, err := localChangedPaths(integrityCtx, root, base)
	if err != nil {
		return fmt.Errorf("recheck original checkout paths: %w", err)
	}
	if !sameLocalPaths(expectedPaths, currentPaths) {
		return errors.New("original checkout changed during verification")
	}
	currentFingerprint, err := sourceFingerprint(root, currentPaths)
	if err != nil {
		return fmt.Errorf("recheck original checkout contents: %w", err)
	}
	if currentFingerprint != expectedFingerprint {
		return errors.New("original checkout changed during verification")
	}
	return nil
}

func executeLocalChecks(
	ctx context.Context,
	checks []manifest.Check,
	run func(context.Context, manifest.Check) (executor.Result, error),
	verify func() error,
) ([]localCheck, error) {
	results := make([]localCheck, 0, len(checks))
	for _, check := range checks {
		entry := localCheck{ID: check.ID, Required: check.Required, Status: "unavailable", Detail: "check was not run"}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			entry.Status, entry.TimedOut = "failed", true
			entry.Detail = "total verification budget exceeded before check started"
			results = append(results, entry)
			continue
		}
		checkCtx, cancel := context.WithTimeout(ctx, time.Duration(check.TimeoutSeconds)*time.Second)
		if run == nil {
			cancel()
			entry.Status, entry.TimedOut = "failed", true
			entry.Detail = "total verification budget exceeded before check started"
			results = append(results, entry)
			continue
		}
		got, runErr := run(checkCtx, check)
		timedOut := got.TimedOut || errors.Is(checkCtx.Err(), context.DeadlineExceeded)
		cancel()
		entry.ExitCode = nil
		switch {
		case timedOut:
			entry.Status, entry.TimedOut = "failed", true
			entry.Detail = "configured check exceeded its time budget"
		case runErr != nil:
			entry.Status = "unavailable"
			entry.Detail = "controlled executor could not provide evidence"
		default:
			exitCode := got.ExitCode
			entry.ExitCode = &exitCode
			if exitCode != 0 {
				entry.Status, entry.Detail = "failed", "configured check did not pass"
			} else {
				entry.Status, entry.Detail = "passed", "completed"
			}
		}
		results = append(results, entry)
		if verify != nil {
			if err := verify(); err != nil {
				return results, err
			}
		}
	}
	return results, nil
}

func sameLocalPaths(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func overlayCandidateFile(sourceRoot, targetRoot, path string) error {
	nativePath := filepath.FromSlash(path)
	if path == "" || filepath.IsAbs(nativePath) || filepath.VolumeName(nativePath) != "" ||
		filepath.Clean(nativePath) != nativePath ||
		path == ".." || strings.HasPrefix(path, "../") {
		return fmt.Errorf("candidate path is unsafe: %q", path)
	}
	if err := rejectSymlinkPath(sourceRoot, path); err != nil {
		return fmt.Errorf("candidate source %q is unsafe: %w", path, err)
	}
	if err := rejectSymlinkPath(targetRoot, path); err != nil {
		return fmt.Errorf("candidate destination %q is unsafe: %w", path, err)
	}
	source := filepath.Join(sourceRoot, filepath.FromSlash(path))
	target := filepath.Join(targetRoot, filepath.FromSlash(path))
	info, err := os.Lstat(source)
	if errors.Is(err, os.ErrNotExist) {
		if removeErr := os.Remove(target); removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return removeErr
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("candidate path is not a regular file: %s", path)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	if err = os.WriteFile(target, data, info.Mode().Perm()); err != nil {
		return err
	}
	return nil
}

func rejectSymlinkPath(root, relative string) error {
	current := root
	parts := strings.Split(filepath.ToSlash(relative), "/")
	for index, component := range parts {
		if component == "" || component == "." || component == ".." {
			return errors.New("path contains an unsafe component")
		}
		current = filepath.Join(current, filepath.FromSlash(component))
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic links are not supported in overlay paths")
		}
		if index < len(parts)-1 && !info.IsDir() {
			return fmt.Errorf("non-directory parent in overlay path")
		}
	}
	return nil
}

func unavailableReport(report localCheckReport, checks []manifest.Check, reason string) (localCheckReport, error) {
	report.Status = "unavailable"
	for _, check := range checks {
		report.Checks = append(report.Checks, localCheck{
			ID: check.ID, Required: check.Required, Status: "unavailable",
			Detail: "controlled executor is unavailable",
		})
	}
	report.Summary = reason + "; no checks were run and this is not authorization to publish."
	return report, nil
}

func gitOutput(ctx context.Context, root string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	out, err := command.Output()
	if err != nil {
		return "", fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
	}
	return string(out), nil
}

func localChangedPaths(ctx context.Context, root, base string) ([]string, error) {
	changed, err := gitOutput(ctx, root, "diff", "--name-only", "-z", "--no-renames", base, "--")
	if err != nil {
		return nil, err
	}
	untracked, err := gitOutput(ctx, root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, item := range append(strings.Split(changed, "\x00"), strings.Split(untracked, "\x00")...) {
		if item != "" {
			seen[item] = true
		}
	}
	paths := make([]string, 0, len(seen))
	for path := range seen {
		paths = append(paths, filepath.ToSlash(path))
	}
	sort.Strings(paths)
	return paths, nil
}

func materializeBase(ctx context.Context, root, base, target string) error {
	listing, err := gitOutput(ctx, root, "ls-tree", "-rz", "--full-tree", base)
	if err != nil {
		return fmt.Errorf("list base tree: %w", err)
	}
	for _, entry := range strings.Split(listing, "\x00") {
		if entry == "" {
			continue
		}
		metadata, path, ok := strings.Cut(entry, "\t")
		if !ok {
			return errors.New("base tree entry is malformed")
		}
		fields := strings.Fields(metadata)
		if len(fields) != 3 || (fields[1] != "blob" && fields[1] != "commit") {
			return fmt.Errorf("unsupported base tree entry %q", path)
		}
		if fields[1] != "blob" {
			return fmt.Errorf("base tree contains unsupported git object at %q", path)
		}
		name := filepath.Clean(filepath.FromSlash(path))
		if name == "." || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return errors.New("base tree contains unsafe path")
		}
		content, blobErr := gitOutput(ctx, root, "cat-file", "blob", fields[2])
		if blobErr != nil {
			return fmt.Errorf("read base blob %q: %w", path, blobErr)
		}
		destination := filepath.Join(target, name)
		if err = os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		switch fields[0] {
		case "100644", "100755":
			mode := os.FileMode(0644)
			if fields[0] == "100755" {
				mode = 0755
			}
			if err = os.WriteFile(destination, []byte(content), mode); err != nil {
				return err
			}
		case "120000":
			if err = os.Symlink(content, destination); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported base file mode %q at %q", fields[0], path)
		}
	}
	return nil
}

func localTreeDigest(root string) (string, error) {
	h := sha256.New()
	var names []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() && entry.Type()&os.ModeSymlink == 0 {
			return fmt.Errorf("candidate contains unsupported file type: %s", path)
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		names = append(names, filepath.ToSlash(relative))
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Strings(names)
	for _, path := range names {
		full := filepath.Join(root, filepath.FromSlash(path))
		info, statErr := os.Lstat(full)
		if statErr != nil {
			return "", statErr
		}
		var data []byte
		fileType := "regular"
		if info.Mode()&os.ModeSymlink != 0 {
			fileType = "symlink"
			target, linkErr := os.Readlink(full)
			if linkErr != nil {
				return "", linkErr
			}
			data = []byte(target)
		} else {
			data, statErr = os.ReadFile(full)
		}
		readErr := statErr
		if readErr != nil {
			return "", readErr
		}
		_, _ = io.WriteString(h, fmt.Sprintf("%d\x00%s\x00%s\x00%o\x00%d\x00", len(path), path, fileType, info.Mode().Perm(), len(data)))
		_, _ = h.Write(data)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func sourceFingerprint(root string, paths []string) (string, error) {
	h := sha256.New()
	for _, path := range paths {
		full := filepath.Join(root, filepath.FromSlash(path))
		info, err := os.Lstat(full)
		if errors.Is(err, os.ErrNotExist) {
			_, _ = io.WriteString(h, path+"\x00deleted\x00")
			continue
		}
		if err != nil {
			return "", err
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("candidate path is not a regular file: %s", path)
		}
		content, err := os.ReadFile(full)
		if err != nil {
			return "", err
		}
		_, _ = io.WriteString(h, fmt.Sprintf("%d\x00%s\x00%d\x00", len(path), path, info.Mode().Perm()))
		_, _ = h.Write(content)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
