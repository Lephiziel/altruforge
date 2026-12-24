// Package onboarding inspects a small, allowlisted set of repository metadata.
// It never executes project code or interprets contributor-authored instructions.
package onboarding

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxInputBytes = 1 << 20

type Evidence struct {
	Path   string `json:"path"`
	Detail string `json:"detail"`
}

type Proposal struct {
	SchemaVersion string     `json:"schema_version"`
	Stack         string     `json:"stack"`
	Confidence    string     `json:"confidence"`
	Evidence      []Evidence `json:"evidence"`
	Suggested     []string   `json:"suggested_settings"`
	Unresolved    []string   `json:"unresolved_choices"`
	Untrusted     []string   `json:"untrusted_inputs"`
}

// Detect reads only root go.mod/go.work regular files without following symlinks.
func Detect(root string) (Proposal, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return Proposal{}, err
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return Proposal{}, err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return Proposal{}, errors.New("project path must be a non-symlink directory")
	}
	result := Proposal{
		SchemaVersion: "0.1",
		Stack:         "unsupported_or_unknown",
		Confidence:    "low",
		Suggested:     []string{},
		Unresolved: []string{
			"Whether this repository should enable Altruforge",
			"Repository identity and default branch",
			"Task labels, allowed paths, and denied paths",
			"Approved check commands and their time limits",
			"Execution image, platform, resources, and network policy",
		},
		Untrusted: []string{
			".github/workflows/*.yml and *.yaml (not read or executed)",
			"README and contributor instruction files (not read as policy)",
			"Shell commands found in repository text (never copied)",
		},
	}
	mod, modExists, err := readMetadata(abs, "go.mod")
	if err != nil {
		return Proposal{}, err
	}
	work, workExists, err := readMetadata(abs, "go.work")
	if err != nil {
		return Proposal{}, err
	}
	if modExists {
		module, parseErr := parseDirective(mod, "module")
		if parseErr != nil {
			return Proposal{}, fmt.Errorf("go.mod: %w", parseErr)
		}
		result.Evidence = append(result.Evidence, Evidence{Path: "go.mod", Detail: "contains a valid module directive"})
		_ = module // Module path is evidence only; it is not a GitHub repository identity.
	}
	if workExists {
		_, parseErr := parseDirective(work, "go")
		if parseErr != nil {
			return Proposal{}, fmt.Errorf("go.work: %w", parseErr)
		}
		result.Evidence = append(result.Evidence, Evidence{Path: "go.work", Detail: "contains a valid Go workspace directive"})
	}
	switch {
	case modExists && workExists:
		result.Stack, result.Confidence = "go_workspace_with_root_module", "medium"
		result.Suggested = append(result.Suggested, "Go project; preserve both module and workspace context")
		result.Unresolved = append(result.Unresolved, "Whether checks should run from the root workspace or individual modules")
	case workExists:
		result.Stack, result.Confidence = "go_workspace", "high"
		result.Suggested = append(result.Suggested, "Go workspace; consider go test ./... and go vet ./... after confirming workspace behavior")
		result.Unresolved = append(result.Unresolved, "Workspace module paths and approved root checks")
	case modExists:
		result.Stack, result.Confidence = "go_module", "high"
		result.Suggested = append(result.Suggested, "Go module; candidate checks are go test ./... and go vet ./... (maintainer review required)")
		result.Unresolved = append(result.Unresolved, "Approved module checks; go.mod does not define a safe command policy")
	default:
		result.Unresolved = append(result.Unresolved, "No supported Go module or workspace marker was found")
	}
	if len(result.Evidence) == 0 {
		result.Evidence = []Evidence{}
	}
	return result, nil
}

func readMetadata(root, name string) (string, bool, error) {
	path := filepath.Join(root, name)
	st, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("inspect %s: %w", name, err)
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return "", false, fmt.Errorf("refusing symlink metadata file %s", name)
	}
	if !st.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s is not a regular file", name)
	}
	if st.Size() > maxInputBytes {
		return "", false, fmt.Errorf("%s exceeds 1 MiB limit", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxInputBytes+1))
	if err != nil {
		return "", false, err
	}
	if len(data) > maxInputBytes {
		return "", false, fmt.Errorf("%s exceeds 1 MiB limit", name)
	}
	return string(data), true, nil
}

func parseDirective(content, directive string) (string, error) {
	scanner := bufio.NewScanner(strings.NewReader(content))
	scanner.Buffer(make([]byte, 4096), maxInputBytes)
	found := ""
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if comment := strings.Index(line, "//"); comment >= 0 {
			line = strings.TrimSpace(line[:comment])
		}
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == directive {
			if len(fields) != 2 || found != "" {
				return "", fmt.Errorf("malformed or duplicate %s directive", directive)
			}
			found = fields[1]
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read metadata: %w", err)
	}
	if found == "" {
		return "", fmt.Errorf("missing %s directive", directive)
	}
	return found, nil
}
