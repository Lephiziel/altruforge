package verify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// GitWorkspace extracts tracked/untracked paths and a bounded review diff from
// the immutable base. It never uses a shell and rejects symlinks escaping root.
type GitWorkspace struct {
	Dir          string
	Base         string
	MaxDiffBytes int
}

func (g GitWorkspace) validate() error {
	if g.Dir == "" || (len(g.Base) != 40 && len(g.Base) != 64) || strings.Trim(g.Base, "0123456789abcdef") != "" {
		return errors.New("workspace and full lowercase base SHA are required")
	}
	a, e := filepath.Abs(g.Dir)
	if e != nil {
		return e
	}
	i, e := os.Stat(a)
	if e != nil || !i.IsDir() {
		return errors.New("invalid workspace directory")
	}
	return nil
}
func (g GitWorkspace) git(ctx context.Context, args ...string) ([]byte, error) {
	return g.gitLimited(ctx, 16<<20, args...)
}
func (g GitWorkspace) gitLimited(ctx context.Context, limit int, args ...string) ([]byte, error) {
	a, _ := filepath.Abs(g.Dir)
	gitArgs := []string{"-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false", "--no-optional-locks", "--literal-pathspecs"}
	gitArgs = append(gitArgs, args...)
	c := exec.CommandContext(ctx, "git", gitArgs...)
	c.Dir = a
	// Do not let host/global Git configuration or attributes run arbitrary
	// helpers while inspecting a workspace controlled by an implementation.
	env := make([]string, 0, len(os.Environ())+3)
	for _, value := range os.Environ() {
		if !strings.HasPrefix(value, "GIT_CONFIG_NOSYSTEM=") &&
			!strings.HasPrefix(value, "GIT_CONFIG_GLOBAL=") &&
			!strings.HasPrefix(value, "GIT_ATTR_NOSYSTEM=") {
			env = append(env, value)
		}
	}
	c.Env = append(env,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_ATTR_NOSYSTEM=1",
	)
	var stderr cappedBuffer
	stderr.limit = 32 << 10
	var stdout cappedBuffer
	stdout.limit = limit
	c.Stderr = &stderr
	c.Stdout = &stdout
	e := c.Run()
	if e != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], e, strings.TrimSpace(stderr.data.String()))
	}
	if stdout.truncated {
		return nil, errors.New("git output exceeds verifier limit")
	}
	return stdout.data.Bytes(), nil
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
func (g GitWorkspace) Paths(ctx context.Context) ([]string, error) {
	if e := g.validate(); e != nil {
		return nil, e
	}
	tracked, e := g.git(ctx, "diff", "--name-only", "-z", "--no-renames", g.Base, "--")
	if e != nil {
		return nil, e
	}
	other, e := g.git(ctx, "ls-files", "--others", "-z")
	if e != nil {
		return nil, e
	}
	set := map[string]bool{}
	for _, raw := range [][]byte{tracked, other} {
		for _, p := range bytes.Split(raw, []byte{0}) {
			if len(p) == 0 {
				continue
			}
			path := filepath.ToSlash(string(p))
			if strings.HasPrefix(path, "/") || path == ".." || strings.Contains(path, "../") {
				return nil, errors.New("unsafe path from git")
			}
			set[path] = true
		}
	}
	out := make([]string, 0, len(set))
	for p := range set {
		out = append(out, p)
	}
	return out, nil
}
func (g GitWorkspace) Diff(ctx context.Context) (string, error) {
	if e := g.validate(); e != nil {
		return "", e
	}
	limit := g.MaxDiffBytes
	if limit <= 0 {
		limit = 2 << 20
	}
	tracked, e := g.gitLimited(ctx, limit+1, "-c", "core.attributesFile="+os.DevNull, "diff", "--binary", "--no-ext-diff", "--no-textconv", "--no-renames", g.Base, "--")
	if e != nil {
		return "", e
	}
	if len(tracked) > limit {
		return "", errors.New("review diff exceeds size limit")
	}
	other, e := g.git(ctx, "ls-files", "--others", "-z")
	if e != nil {
		return "", e
	}
	var out strings.Builder
	out.Write(tracked)
	root, _ := filepath.Abs(g.Dir)
	for _, raw := range bytes.Split(other, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		p := filepath.ToSlash(string(raw))
		full := filepath.Join(root, filepath.FromSlash(p))
		info, e := os.Lstat(full)
		if e != nil {
			return "", e
		}
		if info.Mode()&os.ModeSymlink != 0 {
			target, e := os.Readlink(full)
			if e != nil {
				return "", e
			}
			resolved, e := filepath.EvalSymlinks(full)
			if e != nil {
				return "", e
			}
			rel, e := filepath.Rel(root, resolved)
			if e != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("untracked path %q escapes workspace", p)
			}
			fmt.Fprintf(&out, "\n--- untracked symlink %s -> %s ---\n", p, target)
		} else if info.Mode().IsRegular() {
			remaining := limit - out.Len()
			if remaining <= 0 || info.Size() > int64(remaining) {
				return "", errors.New("review diff exceeds size limit")
			}
			f, e := os.Open(full)
			if e != nil {
				return "", e
			}
			data, re := io.ReadAll(io.LimitReader(f, int64(remaining)+1))
			ce := f.Close()
			if re != nil {
				return "", re
			}
			if ce != nil {
				return "", ce
			}
			if len(data) > remaining {
				return "", errors.New("review diff exceeds size limit")
			}
			fmt.Fprintf(&out, "\n--- untracked file %s (%d bytes) ---\n", p, len(data))
			out.Write(data)
			out.WriteByte('\n')
		} else {
			return "", fmt.Errorf("unsupported untracked file type: %s", p)
		}
		if out.Len() > limit {
			return "", errors.New("review diff exceeds size limit")
		}
	}
	return out.String(), nil
}
