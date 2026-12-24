package cli

import (
	"archive/tar"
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
	root, err := os.Getwd()
	if err != nil {
		return localCheckReport{}, err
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
		source := filepath.Join(root, filepath.FromSlash(path))
		target := filepath.Join(workspace.Path(), filepath.FromSlash(path))
		info, statErr := os.Lstat(source)
		if errors.Is(statErr, os.ErrNotExist) {
			_ = os.Remove(target)
			continue
		}
		if statErr != nil {
			return localCheckReport{}, statErr
		}
		if !info.Mode().IsRegular() {
			return localCheckReport{}, exitError{code: 2, err: fmt.Errorf("candidate path is not a regular file: %s", path)}
		}
		data, readErr := os.ReadFile(source)
		if readErr != nil {
			return localCheckReport{}, readErr
		}
		if err = os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return localCheckReport{}, err
		}
		if err = os.WriteFile(target, data, info.Mode().Perm()); err != nil {
			return localCheckReport{}, err
		}
	}
	sourceAfterCapture, err := sourceFingerprint(root, paths)
	if err != nil || sourceAfterCapture != sourceBefore {
		return localCheckReport{}, errors.New("source checkout changed while candidate bytes were captured")
	}
	before, err := localTreeDigest(workspace.Path(), paths)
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

	docker, lookErr := exec.LookPath("docker")
	if lookErr != nil {
		return unavailableReport(report, policy.Manifest.Checks, "Docker isolation is unavailable")
	}
	engine := executor.Executor{Docker: docker}
	prepared, prepErr := engine.Prepare(ctx, policy.Manifest.Execution, func(context.Context, executor.Identity) error { return nil })
	if prepErr != nil {
		return unavailableReport(report, policy.Manifest.Checks, "Docker isolation or required resource controls are unavailable")
	}
	for _, check := range policy.Manifest.Checks {
		got, runErr := engine.Run(ctx, workspace, prepared, check.Argv, nil)
		entry := localCheck{ID: check.ID, Required: check.Required, Status: "passed", Detail: "completed"}
		if runErr != nil {
			entry.Status = "unavailable"
			entry.Detail = "controlled executor could not provide evidence"
		} else {
			exit := got.ExitCode
			entry.ExitCode = &exit
			entry.TimedOut = got.TimedOut
			if got.ExitCode != 0 || got.TimedOut {
				entry.Status, entry.Detail = "failed", "configured check did not pass"
			}
		}
		report.Checks = append(report.Checks, entry)
		after, hashErr := localTreeDigest(workspace.Path(), paths)
		if hashErr != nil || after != before {
			return localCheckReport{}, exitError{code: 5, err: errors.New("candidate changed during verification")}
		}
		sourceAfterCheck, sourceErr := sourceFingerprint(root, paths)
		if sourceErr != nil || sourceAfterCheck != sourceBefore {
			return localCheckReport{}, exitError{code: 5, err: errors.New("original checkout changed during verification")}
		}
		if check.Required && entry.Status != "passed" {
			if entry.Status == "unavailable" {
				report.Status = "unavailable"
			} else {
				report.Status = "failed"
			}
		}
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
	command := exec.CommandContext(ctx, "git", "-C", root, "archive", "--format=tar", base)
	output, err := command.Output()
	if err != nil {
		return fmt.Errorf("archive base tree: %w", err)
	}
	reader := tar.NewReader(bytes.NewReader(output))
	for {
		header, nextErr := reader.Next()
		if errors.Is(nextErr, io.EOF) {
			return nil
		}
		if nextErr != nil {
			return nextErr
		}
		if header.Typeflag == tar.TypeXHeader || header.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		if header.Typeflag != tar.TypeReg && header.Typeflag != tar.TypeRegA && header.Typeflag != tar.TypeDir {
			return errors.New("base tree contains unsupported file type")
		}
		name := filepath.Clean(filepath.FromSlash(header.Name))
		if name == "." || filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return errors.New("base archive contains unsafe path")
		}
		path := filepath.Join(target, name)
		if header.Typeflag == tar.TypeDir {
			if err = os.MkdirAll(path, 0700); err != nil {
				return err
			}
			continue
		}
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		content, readErr := io.ReadAll(reader)
		if readErr != nil {
			return readErr
		}
		if err = os.WriteFile(path, content, os.FileMode(header.Mode)&0777); err != nil {
			return err
		}
	}
}

func localTreeDigest(root string, paths []string) (string, error) {
	h := sha256.New()
	_ = paths
	var names []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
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
		data, readErr := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
		if readErr != nil {
			return "", readErr
		}
		info, statErr := os.Stat(filepath.Join(root, filepath.FromSlash(path)))
		if statErr != nil {
			return "", statErr
		}
		_, _ = io.WriteString(h, fmt.Sprintf("%d\x00%s\x00%o\x00%d\x00", len(path), path, info.Mode().Perm(), len(data)))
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
