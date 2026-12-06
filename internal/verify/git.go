package verify

import (
	"bytes"
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode/utf8"
)

// WorkspaceSnapshot is derived from the pinned base tree and raw workspace
// files. It does not consult the contributor-controlled Git index or filters.
type WorkspaceSnapshot struct {
	Paths        []string
	Diff         string
	CandidateSHA string
	TreeDigest   string
}

type Snapshotter interface {
	Snapshot(context.Context) (WorkspaceSnapshot, error)
}

// GitWorkspace extracts the immutable base tree with Git plumbing commands and
// compares it with raw files. It never runs diff, checkout, clean filters, or
// other checkout-selected helpers.
type GitWorkspace struct {
	Dir          string
	Base         string
	MaxDiffBytes int
}

type baseFile struct {
	mode string
	kind string
	oid  string
}

type workFile struct {
	mode        string
	oid         string
	contentHash [sha256.Size]byte
	size        int64
	path        string
	symlink     bool
}

func (g GitWorkspace) validate() (string, error) {
	if g.Dir == "" || (len(g.Base) != 40 && len(g.Base) != 64) || strings.Trim(g.Base, "0123456789abcdef") != "" {
		return "", errors.New("workspace and full lowercase base SHA are required")
	}
	a, err := filepath.Abs(g.Dir)
	if err != nil {
		return "", err
	}
	i, err := os.Stat(a)
	if err != nil || !i.IsDir() {
		return "", errors.New("invalid workspace directory")
	}
	return filepath.EvalSymlinks(a)
}

func (g GitWorkspace) git(ctx context.Context, args ...string) ([]byte, error) {
	return g.gitLimited(ctx, 64<<20, args...)
}

func (g GitWorkspace) gitLimited(ctx context.Context, limit int, args ...string) ([]byte, error) {
	root, err := g.validate()
	if err != nil {
		return nil, err
	}
	gitArgs := []string{"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "--no-optional-locks", "--literal-pathspecs"}
	gitArgs = append(gitArgs, args...)
	cmd := exec.CommandContext(ctx, "git", gitArgs...)
	cmd.Dir = root
	cmd.Env = sanitizedGitEnvironment()
	var stdout, stderr cappedBuffer
	stdout.limit = limit
	stderr.limit = 32 << 10
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.data.String()))
	}
	if stdout.truncated {
		return nil, errors.New("git output exceeds verifier limit")
	}
	return stdout.data.Bytes(), nil
}

func sanitizedGitEnvironment() []string {
	env := make([]string, 0, len(os.Environ())+5)
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		switch {
		case strings.HasPrefix(key, "GIT_CONFIG_"),
			strings.HasPrefix(key, "GIT_CONFIG_KEY_"),
			strings.HasPrefix(key, "GIT_CONFIG_VALUE_"),
			key == "GIT_DIR", key == "GIT_WORK_TREE", key == "GIT_COMMON_DIR",
			key == "GIT_INDEX_FILE", key == "GIT_OBJECT_DIRECTORY",
			key == "GIT_ALTERNATE_OBJECT_DIRECTORIES", key == "GIT_ATTR_NOSYSTEM",
			key == "GIT_NO_REPLACE_OBJECTS", key == "GIT_NO_LAZY_FETCH":
			continue
		}
		env = append(env, value)
	}
	return append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ATTR_NOSYSTEM=1",
		"GIT_NO_REPLACE_OBJECTS=1",
		"GIT_NO_LAZY_FETCH=1",
	)
}

type cappedBuffer struct {
	data      bytes.Buffer
	limit     int
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	remaining := b.limit - b.data.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.data.Write(p[:remaining])
			b.truncated = true
		} else {
			_, _ = b.data.Write(p)
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return n, nil
}

func (g GitWorkspace) baseTree(ctx context.Context, revision string) (map[string]baseFile, error) {
	raw, err := g.git(ctx, "ls-tree", "-r", "-z", "--full-tree", revision)
	if err != nil {
		return nil, err
	}
	out := make(map[string]baseFile)
	for _, rec := range bytes.Split(raw, []byte{0}) {
		if len(rec) == 0 {
			continue
		}
		tab := bytes.IndexByte(rec, '\t')
		if tab < 0 {
			return nil, errors.New("malformed base tree entry")
		}
		fields := strings.Fields(string(rec[:tab]))
		if len(fields) != 3 {
			return nil, errors.New("malformed base tree metadata")
		}
		path := filepath.ToSlash(string(rec[tab+1:]))
		if unsafeWorkspacePath(path) || !utf8.ValidString(path) {
			return nil, errors.New("unsafe path in pinned base tree")
		}
		if fields[0] == "160000" {
			return nil, fmt.Errorf("submodule path %q is unsupported by local verification", path)
		}
		if fields[1] != "blob" || (len(fields[2]) != 40 && len(fields[2]) != 64) {
			return nil, fmt.Errorf("unsupported base tree entry %q", path)
		}
		out[path] = baseFile{mode: fields[0], kind: fields[1], oid: fields[2]}
	}
	return out, nil
}

func unsafeWorkspacePath(path string) bool {
	return path == "" || strings.HasPrefix(path, "/") || path == ".." ||
		strings.HasPrefix(path, "../") || strings.Contains(path, "/../") || strings.HasSuffix(path, "/..")
}

func (g GitWorkspace) Snapshot(ctx context.Context) (WorkspaceSnapshot, error) {
	root, err := g.validate()
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	head, err := g.git(ctx, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return WorkspaceSnapshot{}, fmt.Errorf("resolve candidate commit: %w", err)
	}
	candidateSHA := strings.TrimSpace(string(head))
	if !shaRE.MatchString(candidateSHA) {
		return WorkspaceSnapshot{}, errors.New("workspace HEAD is not a full immutable commit SHA")
	}
	candidateTree, err := g.baseTree(ctx, candidateSHA)
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	working, err := scanWorkspace(root, candidateTree, len(g.Base))
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	if changed := changedPaths(candidateTree, working); len(changed) != 0 {
		return WorkspaceSnapshot{}, fmt.Errorf("workspace differs from immutable candidate commit at %q", changed[0])
	}
	base, err := g.baseTree(ctx, g.Base)
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	paths := changedPaths(base, working)
	digest := treeDigest(working)
	diff, err := g.renderDiff(ctx, root, paths, base, working)
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	afterRender, err := scanWorkspace(root, candidateTree, len(g.Base))
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	if len(changedPaths(candidateTree, afterRender)) != 0 || treeDigest(afterRender) != digest {
		return WorkspaceSnapshot{}, errors.New("workspace changed during snapshot inspection")
	}
	head, err = g.git(ctx, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return WorkspaceSnapshot{}, fmt.Errorf("recheck candidate commit: %w", err)
	}
	if strings.TrimSpace(string(head)) != candidateSHA {
		return WorkspaceSnapshot{}, errors.New("candidate commit changed during workspace inspection")
	}
	return WorkspaceSnapshot{Paths: paths, Diff: diff, CandidateSHA: candidateSHA, TreeDigest: digest}, nil
}

func scanWorkspace(root string, base map[string]baseFile, oidLength int) (map[string]workFile, error) {
	working := make(map[string]workFile)
	secureRoot, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer secureRoot.Close()
	err = fs.WalkDir(secureRoot.FS(), ".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == "." {
			return nil
		}
		rel := path
		if rel == ".git" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if unsafeWorkspacePath(rel) || !utf8.ValidString(rel) {
			return fmt.Errorf("unsafe workspace path %q", rel)
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fmt.Errorf("nested Git metadata is unsupported: %q", rel)
			}
			return nil
		}
		info, err := secureRoot.Lstat(filepath.FromSlash(rel))
		if err != nil {
			return err
		}
		entry := workFile{path: rel}
		if info.Mode()&os.ModeSymlink != 0 {
			target, err := secureRoot.Readlink(filepath.FromSlash(rel))
			if err != nil {
				return err
			}
			targetFile, err := secureRoot.Open(filepath.FromSlash(rel))
			if err != nil {
				return fmt.Errorf("cannot safely resolve symlink %q: %w", rel, err)
			}
			if err := targetFile.Close(); err != nil {
				return err
			}
			entry.mode, entry.symlink = "120000", true
			entry.size = int64(len(target))
			entry.oid = gitBlobOID([]byte(target), oidLength)
			entry.contentHash = sha256.Sum256([]byte(target))
		} else if info.Mode().IsRegular() {
			entry.mode = "100644"
			if runtime.GOOS != "windows" && info.Mode().Perm()&0111 != 0 {
				entry.mode = "100755"
			} else if runtime.GOOS == "windows" {
				if old, ok := base[rel]; ok && (old.mode == "100644" || old.mode == "100755") {
					entry.mode = old.mode
				}
			}
			f, err := secureRoot.Open(filepath.FromSlash(rel))
			if err != nil {
				return err
			}
			opened, statErr := f.Stat()
			if statErr != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
				_ = f.Close()
				return fmt.Errorf("workspace file changed during inspection: %q", rel)
			}
			gitHash := newGitHash(oidLength)
			_, _ = fmt.Fprintf(gitHash, "blob %d%c", info.Size(), 0)
			contentHash := sha256.New()
			size, copyErr := io.Copy(io.MultiWriter(gitHash, contentHash), f)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
			if size != info.Size() {
				return fmt.Errorf("workspace file changed during inspection: %q", rel)
			}
			entry.size = size
			entry.oid = hex.EncodeToString(gitHash.Sum(nil))
			copy(entry.contentHash[:], contentHash.Sum(nil))
		} else {
			return fmt.Errorf("unsupported workspace file type: %s", rel)
		}
		working[rel] = entry
		return nil
	})
	return working, err
}

func newGitHash(oidLength int) hash.Hash {
	if oidLength == 64 {
		return sha256.New()
	}
	return sha1.New()
}

func gitBlobOID(data []byte, oidLength int) string {
	h := newGitHash(oidLength)
	_, _ = fmt.Fprintf(h, "blob %d%c", len(data), 0)
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

func changedPaths(base map[string]baseFile, working map[string]workFile) []string {
	set := make(map[string]struct{})
	for path, entry := range working {
		old, ok := base[path]
		if !ok || old.oid != entry.oid || old.mode != entry.mode {
			set[path] = struct{}{}
		}
	}
	for path := range base {
		if _, ok := working[path]; !ok {
			set[path] = struct{}{}
		}
	}
	out := make([]string, 0, len(set))
	for path := range set {
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func treeDigest(working map[string]workFile) string {
	paths := make([]string, 0, len(working))
	for path := range working {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	h := sha256.New()
	var number [8]byte
	for _, path := range paths {
		entry := working[path]
		binary.BigEndian.PutUint64(number[:], uint64(len(path)))
		_, _ = h.Write(number[:])
		_, _ = h.Write([]byte(path))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(entry.mode))
		_, _ = h.Write([]byte{0})
		binary.BigEndian.PutUint64(number[:], uint64(entry.size))
		_, _ = h.Write(number[:])
		_, _ = h.Write(entry.contentHash[:])
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func (g GitWorkspace) renderDiff(ctx context.Context, root string, paths []string, base map[string]baseFile, working map[string]workFile) (string, error) {
	limit := g.MaxDiffBytes
	if limit <= 0 {
		limit = 2 << 20
	}
	secureRoot, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer secureRoot.Close()
	var out strings.Builder
	for _, path := range paths {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		old, hasOld := base[path]
		current, hasCurrent := working[path]
		var oldData, newData []byte
		var err error
		if hasOld {
			oldData, err = g.gitLimited(ctx, limit-out.Len(), "cat-file", "blob", old.oid)
			if err != nil {
				return "", err
			}
		}
		if hasCurrent {
			if current.symlink {
				target, readErr := secureRoot.Readlink(filepath.FromSlash(path))
				if readErr != nil {
					return "", readErr
				}
				newData = []byte(target)
			} else {
				newData, err = readBoundedFile(secureRoot, filepath.FromSlash(path), limit-out.Len())
				if err != nil {
					return "", err
				}
			}
		}
		fmt.Fprintf(&out, "\n--- %q mode=%s\n+++ %q mode=%s\n", path, oldMode(old, hasOld), path, oldMode(currentAsBase(current), hasCurrent))
		if hasOld {
			if err := appendReviewContent(&out, '-', oldData, limit); err != nil {
				return "", err
			}
		}
		if hasCurrent {
			if err := appendReviewContent(&out, '+', newData, limit); err != nil {
				return "", err
			}
		}
		if out.Len() > limit {
			return "", errors.New("review diff exceeds size limit")
		}
	}
	return out.String(), nil
}

func currentAsBase(f workFile) baseFile { return baseFile{mode: f.mode} }

func oldMode(f baseFile, ok bool) string {
	if !ok {
		return "absent"
	}
	return f.mode
}

func readBoundedFile(root *os.Root, path string, limit int) ([]byte, error) {
	if limit <= 0 {
		return nil, errors.New("review diff exceeds size limit")
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	closeErr := f.Close()
	if readErr != nil {
		return nil, readErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	if len(data) > limit {
		return nil, errors.New("review diff exceeds size limit")
	}
	return data, nil
}

func appendReviewContent(out *strings.Builder, prefix byte, data []byte, limit int) error {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		fmt.Fprintf(out, "%c<binary hex %d bytes>\n", prefix, len(data))
		encoded := make([]byte, hex.EncodedLen(len(data)))
		hex.Encode(encoded, data)
		_, _ = out.Write(encoded)
		out.WriteByte('\n')
	} else {
		for _, line := range bytes.SplitAfter(data, []byte{'\n'}) {
			if len(line) == 0 {
				continue
			}
			out.WriteByte(prefix)
			_, _ = out.Write(line)
			if line[len(line)-1] != '\n' {
				out.WriteByte('\n')
			}
		}
		if len(data) == 0 {
			fmt.Fprintf(out, "%c<empty>\n", prefix)
		}
	}
	if out.Len() > limit {
		return errors.New("review diff exceeds size limit")
	}
	return nil
}

func (g GitWorkspace) Paths(ctx context.Context) ([]string, error) {
	snapshot, err := g.Snapshot(ctx)
	return snapshot.Paths, err
}

func (g GitWorkspace) Diff(ctx context.Context) (string, error) {
	snapshot, err := g.Snapshot(ctx)
	return snapshot.Diff, err
}

func (g GitWorkspace) TreeDigest(ctx context.Context) (string, error) {
	snapshot, err := g.Snapshot(ctx)
	return snapshot.TreeDigest, err
}
