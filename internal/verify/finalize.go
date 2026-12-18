package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

type candidateEntry struct {
	mode string
	oid  string
}

// FinalizeCandidate writes a single-parent candidate commit from the raw
// workspace using Git plumbing only. It refuses to adopt agent-created
// commits and does not consult the index, checkout filters, hooks, or remotes.
func (g GitWorkspace) FinalizeCandidate(ctx context.Context, runID string) (string, error) {
	root, err := g.validate()
	if err != nil {
		return "", err
	}
	if runID == "" || strings.ContainsAny(runID, "\x00\r\n") {
		return "", errors.New("candidate run identity is invalid")
	}
	head, err := g.git(ctx, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	headSHA := strings.TrimSpace(string(head))
	if headSHA != g.Base {
		parents, parentErr := g.git(ctx, "rev-list", "--parents", "-n", "1", headSHA)
		if parentErr != nil {
			return "", parentErr
		}
		fields := strings.Fields(string(parents))
		if len(fields) != 2 || fields[0] != headSHA || fields[1] != g.Base {
			return "", errors.New("candidate finalization requires HEAD at the pinned base or its single-parent candidate")
		}
		snapshot, snapshotErr := g.Snapshot(ctx)
		if snapshotErr != nil || snapshot.CandidateSHA != headSHA {
			return "", errors.New("existing candidate commit does not match the raw workspace")
		}
		return headSHA, nil
	}
	base, err := g.baseTree(ctx, g.Base)
	if err != nil {
		return "", err
	}
	working, err := scanWorkspace(root, base, len(g.Base))
	if err != nil {
		return "", err
	}
	if len(changedPaths(base, working)) == 0 {
		return "", errors.New("agent completed without source changes")
	}

	secureRoot, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer secureRoot.Close()
	treeFiles := make(map[string]candidateEntry, len(working))
	for name, file := range working {
		previous, unchanged := base[name]
		if unchanged && previous.oid == file.oid && previous.mode == file.mode {
			treeFiles[name] = candidateEntry{mode: file.mode, oid: file.oid}
			continue
		}
		var content []byte
		if file.symlink {
			target, readErr := secureRoot.Readlink(name)
			if readErr != nil {
				return "", readErr
			}
			content = []byte(target)
		} else {
			f, openErr := secureRoot.Open(name)
			if openErr != nil {
				return "", openErr
			}
			content, openErr = readCandidateFile(f, file.rawSize)
			closeErr := f.Close()
			if openErr != nil {
				return "", openErr
			}
			if closeErr != nil {
				return "", closeErr
			}
		}
		rawOID, hashErr := g.gitCommand(ctx, content, nil, 1<<10, "hash-object", "-w", "--stdin")
		if hashErr != nil {
			return "", fmt.Errorf("write raw candidate blob %q: %w", name, hashErr)
		}
		oid := strings.TrimSpace(string(rawOID))
		if !validObjectID(oid, len(g.Base)) {
			return "", errors.New("Git returned an invalid candidate blob identity")
		}
		treeFiles[name] = candidateEntry{mode: file.mode, oid: oid}
	}
	treeOID, err := g.writeCandidateTree(ctx, treeFiles)
	if err != nil {
		return "", err
	}

	// Re-scan immediately before creating/updating the ref, so the immutable
	// tree represents the same workspace that will be verified.
	again, err := scanWorkspace(root, base, len(g.Base))
	if err != nil || workspaceFingerprint(again) != workspaceFingerprint(working) {
		return "", errors.New("workspace changed during candidate finalization")
	}
	latest, err := g.git(ctx, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(string(latest)) != g.Base {
		return "", errors.New("workspace HEAD changed during candidate finalization")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	commit, err := g.gitCommand(ctx, nil, []string{
		"GIT_AUTHOR_NAME=Altruforge", "GIT_AUTHOR_EMAIL=altruforge@localhost",
		"GIT_COMMITTER_NAME=Altruforge", "GIT_COMMITTER_EMAIL=altruforge@localhost",
		"GIT_AUTHOR_DATE=" + now, "GIT_COMMITTER_DATE=" + now,
	}, 1<<10, "commit-tree", treeOID, "-p", g.Base, "-m", "Altruforge candidate "+runID)
	if err != nil {
		return "", fmt.Errorf("create immutable candidate commit: %w", err)
	}
	candidateSHA := strings.TrimSpace(string(commit))
	if !validObjectID(candidateSHA, len(g.Base)) {
		return "", errors.New("Git returned an invalid candidate commit identity")
	}
	ref, err := g.git(ctx, "symbolic-ref", "-q", "HEAD")
	if err != nil {
		return "", errors.New("candidate workspace is not on its expected branch")
	}
	refName := strings.TrimSpace(string(ref))
	if !strings.HasPrefix(refName, "refs/heads/") || strings.ContainsAny(refName, "\x00\r\n") {
		return "", errors.New("candidate workspace branch reference is invalid")
	}
	if _, err = g.git(ctx, "update-ref", refName, candidateSHA, g.Base); err != nil {
		return "", fmt.Errorf("advance candidate branch to immutable result: %w", err)
	}
	return candidateSHA, nil
}

func readCandidateFile(file *os.File, expected int64) ([]byte, error) {
	if expected < 0 || expected > 64<<20 {
		return nil, errors.New("candidate file exceeds supported size")
	}
	data, err := io.ReadAll(io.LimitReader(file, expected+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != expected {
		return nil, errors.New("candidate file changed during finalization")
	}
	return data, nil
}

func (g GitWorkspace) writeCandidateTree(ctx context.Context, files map[string]candidateEntry) (string, error) {
	var writeDir func(string) (string, error)
	writeDir = func(prefix string) (string, error) {
		directories := map[string]struct{}{}
		entries := make(map[string]candidateEntry)
		for name, entry := range files {
			if prefix != "" && !strings.HasPrefix(name, prefix+"/") {
				continue
			}
			rest := strings.TrimPrefix(name, prefix)
			rest = strings.TrimPrefix(rest, "/")
			first, _, nested := strings.Cut(rest, "/")
			if nested {
				directories[first] = struct{}{}
				continue
			}
			entries[first] = entry
		}
		names := make([]string, 0, len(entries)+len(directories))
		for name := range entries {
			names = append(names, name)
		}
		for name := range directories {
			if _, collision := entries[name]; collision {
				return "", fmt.Errorf("workspace path conflicts with directory %q", name)
			}
			names = append(names, name)
		}
		sort.Strings(names)
		var input bytes.Buffer
		for _, name := range names {
			if _, isDir := directories[name]; isDir {
				childPath := name
				if prefix != "" {
					childPath = path.Join(prefix, name)
				}
				childOID, err := writeDir(childPath)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&input, "040000 tree %s\t%s%c", childOID, name, 0)
				continue
			}
			entry := entries[name]
			fmt.Fprintf(&input, "%s blob %s\t%s%c", entry.mode, entry.oid, name, 0)
		}
		raw, err := g.gitCommand(ctx, input.Bytes(), nil, 1<<10, "mktree", "-z")
		if err != nil {
			return "", fmt.Errorf("write immutable candidate tree: %w", err)
		}
		oid := strings.TrimSpace(string(raw))
		if !validObjectID(oid, len(g.Base)) {
			return "", errors.New("Git returned an invalid candidate tree identity")
		}
		return oid, nil
	}
	return writeDir("")
}
