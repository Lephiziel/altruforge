package verify

import (
	"bufio"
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

	"github.com/Lephiziel/altruforge/internal/gitcmd"
)

// WorkspaceSnapshot is derived from the pinned base tree and raw workspace
// files. It does not consult the contributor-controlled Git index or filters.
type WorkspaceSnapshot struct {
	Paths                []string
	Diff                 string
	CandidateSHA         string
	TreeDigest           string
	WorkspaceFingerprint string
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
	oid  string
}

type workFile struct {
	mode           string
	oid            string
	size           int64
	contentHash    [sha256.Size]byte
	rawSize        int64
	rawContentHash [sha256.Size]byte
	normalized     bool
	symlink        bool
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
	return g.gitCommand(ctx, nil, nil, limit, args...)
}

func (g GitWorkspace) gitCommand(ctx context.Context, input []byte, extraEnv []string, limit int, args ...string) ([]byte, error) {
	root, err := g.validate()
	if err != nil {
		return nil, err
	}
	// Git plumbing can still invoke hooks (notably update-ref's
	// reference-transaction hook). Never allow a project-controlled hooksPath
	// to run on the trusted host while inspecting/finalizing the workspace.
	hooksDir, err := os.MkdirTemp("", "altruforge-empty-git-hooks-")
	if err != nil {
		return nil, fmt.Errorf("create trusted empty Git hooks directory: %w", err)
	}
	defer os.RemoveAll(hooksDir)
	gitArgs := []string{
		"-c", "core.fsmonitor=false",
		"-c", "core.untrackedCache=false",
		"-c", "core.hooksPath=" + hooksDir,
		"--no-optional-locks", "--literal-pathspecs",
	}
	gitArgs = append(gitArgs, args...)
	cmd := exec.CommandContext(ctx, "git", gitcmd.Args(gitArgs...)...)
	cmd.Dir = root
	cmd.Env = append(sanitizedGitEnvironment(), extraEnv...)
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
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
			strings.HasPrefix(key, "GIT_AUTHOR_"),
			strings.HasPrefix(key, "GIT_COMMITTER_"),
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

func (g GitWorkspace) baseTree(ctx context.Context, commitSHA string) (map[string]baseFile, error) {
	commit, err := g.readVerifiedObject(ctx, commitSHA, "commit")
	if err != nil {
		return nil, err
	}
	header, _, found := bytes.Cut(commit, []byte("\n\n"))
	if !found {
		return nil, errors.New("malformed commit object")
	}
	var rootTree string
	for _, line := range bytes.Split(header, []byte{'\n'}) {
		if bytes.HasPrefix(line, []byte("tree ")) {
			if rootTree != "" {
				return nil, errors.New("commit has multiple root trees")
			}
			rootTree = string(bytes.TrimPrefix(line, []byte("tree ")))
		}
	}
	if !validObjectID(rootTree, len(commitSHA)) {
		return nil, errors.New("commit has invalid root tree id")
	}
	out := make(map[string]baseFile)
	nodes := 0
	if err := g.readTree(ctx, rootTree, "", 0, &nodes, out); err != nil {
		return nil, err
	}
	return out, nil
}

func validObjectID(oid string, length int) bool {
	if len(oid) != length || (length != 40 && length != 64) {
		return false
	}
	_, err := hex.DecodeString(oid)
	return err == nil
}

func (g GitWorkspace) readVerifiedObject(ctx context.Context, oid, kind string) ([]byte, error) {
	if !validObjectID(oid, len(oid)) {
		return nil, errors.New("invalid Git object id")
	}
	data, err := g.git(ctx, "cat-file", kind, oid)
	if err != nil {
		return nil, err
	}
	if err := verifyGitObject(oid, kind, data); err != nil {
		return nil, err
	}
	return data, nil
}

func verifyGitObject(oid, kind string, data []byte) error {
	hash := newGitHash(len(oid))
	_, _ = fmt.Fprintf(hash, "%s %d%c", kind, len(data), 0)
	_, _ = hash.Write(data)
	if hex.EncodeToString(hash.Sum(nil)) != oid {
		return fmt.Errorf("Git %s object %s failed content hash verification", kind, oid)
	}
	return nil
}

func (g GitWorkspace) readTree(ctx context.Context, treeOID, prefix string, depth int, nodes *int, out map[string]baseFile) error {
	if depth > 256 {
		return errors.New("base tree nesting exceeds verifier limit")
	}
	*nodes++
	if *nodes > 1<<20 {
		return errors.New("base tree contains too many entries")
	}
	data, err := g.readVerifiedObject(ctx, treeOID, "tree")
	if err != nil {
		return err
	}
	oidBytes := len(treeOID) / 2
	names := make(map[string]struct{})
	for pos := 0; pos < len(data); {
		space := bytes.IndexByte(data[pos:], ' ')
		if space <= 0 {
			return errors.New("malformed tree entry mode")
		}
		mode := string(data[pos : pos+space])
		pos += space + 1
		nul := bytes.IndexByte(data[pos:], 0)
		if nul <= 0 {
			return errors.New("malformed tree entry name")
		}
		nameBytes := data[pos : pos+nul]
		if bytes.ContainsAny(nameBytes, "/\\") || !utf8.Valid(nameBytes) {
			return errors.New("unsafe or invalid UTF-8 path in Git tree")
		}
		name := string(nameBytes)
		if name == "." || name == ".." {
			return errors.New("unsafe path component in Git tree")
		}
		if _, exists := names[name]; exists {
			return errors.New("duplicate name in Git tree")
		}
		names[name] = struct{}{}
		pos += nul + 1
		if pos+oidBytes > len(data) {
			return errors.New("truncated tree object id")
		}
		oid := hex.EncodeToString(data[pos : pos+oidBytes])
		pos += oidBytes
		path := name
		if prefix != "" {
			path = prefix + "/" + name
		}
		if unsafeWorkspacePath(path) {
			return errors.New("unsafe path in pinned tree")
		}
		switch mode {
		case "40000", "040000":
			if err := g.readTree(ctx, oid, path, depth+1, nodes, out); err != nil {
				return err
			}
		case "100644", "100755", "120000":
			out[path] = baseFile{mode: mode, oid: oid}
		case "160000":
			return fmt.Errorf("submodule path %q is unsupported by local verification", path)
		default:
			return fmt.Errorf("unsupported Git tree mode %q at %q", mode, path)
		}
	}
	return nil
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
	fingerprint := workspaceFingerprint(working)
	diff, err := g.renderDiff(ctx, root, paths, base, working)
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	afterRender, err := scanWorkspace(root, candidateTree, len(g.Base))
	if err != nil {
		return WorkspaceSnapshot{}, err
	}
	if len(changedPaths(candidateTree, afterRender)) != 0 ||
		treeDigest(afterRender) != digest || workspaceFingerprint(afterRender) != fingerprint {
		return WorkspaceSnapshot{}, errors.New("workspace changed during snapshot inspection")
	}
	head, err = g.git(ctx, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return WorkspaceSnapshot{}, fmt.Errorf("recheck candidate commit: %w", err)
	}
	if strings.TrimSpace(string(head)) != candidateSHA {
		return WorkspaceSnapshot{}, errors.New("candidate commit changed during workspace inspection")
	}
	return WorkspaceSnapshot{
		Paths: paths, Diff: diff, CandidateSHA: candidateSHA,
		TreeDigest: digest, WorkspaceFingerprint: fingerprint,
	}, nil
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
		entry := workFile{}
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
			entry.oid = gitBlobOID([]byte(target), oidLength)
			entry.size = int64(len(target))
			entry.contentHash = sha256.Sum256([]byte(target))
			entry.rawSize = entry.size
			entry.rawContentHash = entry.contentHash
		} else if info.Mode().IsRegular() {
			f, err := secureRoot.Open(filepath.FromSlash(rel))
			if err != nil {
				return err
			}
			opened, statErr := f.Stat()
			if statErr != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
				_ = f.Close()
				return fmt.Errorf("workspace file changed during inspection: %q", rel)
			}
			entry, err = hashWorkspaceFile(f, info.Size(), oidLength, base[rel].oid)
			closeErr := f.Close()
			if closeErr != nil {
				return closeErr
			}
			if err != nil {
				return err
			}
			entry.mode = "100644"
			if runtime.GOOS != "windows" && info.Mode().Perm()&0111 != 0 {
				entry.mode = "100755"
			} else if runtime.GOOS == "windows" {
				if old, ok := base[rel]; ok && (old.mode == "100644" || old.mode == "100755") {
					entry.mode = old.mode
				}
			}
		} else {
			return fmt.Errorf("unsupported workspace file type: %s", rel)
		}
		working[rel] = entry
		return nil
	})
	return working, err
}

type contentStatsReader struct {
	reader    io.Reader
	size      int64
	crlfs     int64
	hasNUL    bool
	lastWasCR bool
}

func (r *contentStatsReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	for _, b := range p[:n] {
		r.size++
		if b == 0 {
			r.hasNUL = true
		}
		if b == '\n' && r.lastWasCR {
			r.crlfs++
		}
		r.lastWasCR = b == '\r'
	}
	return n, err
}

type lfReader struct{ reader *bufio.Reader }

func (r *lfReader) Read(p []byte) (int, error) {
	n := 0
	for n < len(p) {
		b, err := r.reader.ReadByte()
		if err != nil {
			if n > 0 {
				return n, nil
			}
			return n, err
		}
		if b == '\r' {
			next, nextErr := r.reader.ReadByte()
			if nextErr == nil && next == '\n' {
				b = '\n'
			} else {
				if nextErr == nil {
					if err := r.reader.UnreadByte(); err != nil {
						return n, err
					}
				}
			}
		}
		p[n] = b
		n++
	}
	return n, nil
}

func hashWorkspaceFile(f *os.File, rawSize int64, oidLength int, candidateOID string) (workFile, error) {
	entry := workFile{size: rawSize, rawSize: rawSize}
	rawGitHash := newGitHash(oidLength)
	_, _ = fmt.Fprintf(rawGitHash, "blob %d%c", rawSize, 0)
	contentHash := sha256.New()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return entry, err
	}
	stats := &contentStatsReader{reader: f}
	if _, err := io.Copy(io.MultiWriter(rawGitHash, contentHash), stats); err != nil {
		return entry, err
	}
	if stats.size != rawSize {
		return entry, errors.New("workspace file changed during inspection")
	}
	copy(entry.contentHash[:], contentHash.Sum(nil))
	entry.rawContentHash = entry.contentHash
	rawOID := hex.EncodeToString(rawGitHash.Sum(nil))
	entry.oid = rawOID

	// Accept only the standard CRLF-to-LF checkout transform, and only if it
	// reproduces this file's immutable candidate blob. Raw bytes remain the
	// source for the report digest. This handles autocrlf and text/eol attributes
	// without consulting global configuration or executing filters.
	if candidateOID == "" || candidateOID == rawOID || stats.hasNUL || stats.crlfs == 0 {
		return entry, nil
	}
	normalizedSize := rawSize - stats.crlfs
	normalizedHash := newGitHash(oidLength)
	_, _ = fmt.Fprintf(normalizedHash, "blob %d%c", normalizedSize, 0)
	normalizedContentHash := sha256.New()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return entry, err
	}
	n, err := io.Copy(io.MultiWriter(normalizedHash, normalizedContentHash), &lfReader{reader: bufio.NewReader(f)})
	if err != nil {
		return entry, err
	}
	if hex.EncodeToString(normalizedHash.Sum(nil)) == candidateOID {
		if n != normalizedSize {
			return entry, errors.New("workspace file changed during CRLF normalization")
		}
		entry.oid = candidateOID
		entry.normalized = true
		entry.size = normalizedSize
		copy(entry.contentHash[:], normalizedContentHash.Sum(nil))
	}
	return entry, nil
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
	return digestFiles(working, false)
}

func workspaceFingerprint(working map[string]workFile) string {
	return digestFiles(working, true)
}

func digestFiles(working map[string]workFile, raw bool) string {
	paths := make([]string, 0, len(working))
	for path := range working {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	h := sha256.New()
	var number [8]byte
	for _, path := range paths {
		entry := working[path]
		size, contentHash := entry.size, entry.contentHash
		if raw {
			size, contentHash = entry.rawSize, entry.rawContentHash
		}
		binary.BigEndian.PutUint64(number[:], uint64(len(path)))
		_, _ = h.Write(number[:])
		_, _ = h.Write([]byte(path))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(entry.mode))
		_, _ = h.Write([]byte{0})
		binary.BigEndian.PutUint64(number[:], uint64(size))
		_, _ = h.Write(number[:])
		_, _ = h.Write(contentHash[:])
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
			if err := verifyGitObject(old.oid, "blob", oldData); err != nil {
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
				if current.normalized {
					newData = bytes.ReplaceAll(newData, []byte("\r\n"), []byte("\n"))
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
