package workspace

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	gh "github.com/Lephiziel/altruforge/internal/forge/github"
	"github.com/Lephiziel/altruforge/internal/manifest"
)

type forgeFixture struct{ account, upstream, fork string }

func (f forgeFixture) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	if name != "gh" {
		return nil, fmt.Errorf("unexpected command %s", name)
	}
	switch {
	case strings.Join(args, " ") == "auth status --hostname github.com":
		return []byte("ok"), nil
	case strings.Join(args, " ") == "api user --jq .login":
		return []byte(f.account), nil
	case strings.HasPrefix(strings.Join(args, " "), "api repos/org/source/forks --paginate --jq "):
		return nil, nil
	case strings.Join(args, " ") == "repo fork org/source --clone=false":
		return []byte("forked"), nil
	case strings.Join(args, " ") == "api repos/org/source":
		return []byte(f.upstream), nil
	case strings.Join(args, " ") == "api repos/contributor/source":
		return []byte(f.fork), nil
	default:
		return nil, fmt.Errorf("unexpected gh call: %s", strings.Join(args, " "))
	}
}

type existingForkForge struct{ forgeFixture }

func (f existingForkForge) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	joined := strings.Join(args, " ")
	if strings.HasPrefix(joined, "api repos/org/source/forks --paginate --jq ") {
		return []byte(`{"full_name":"contributor/renamed-source","fork":true,"owner":{"login":"contributor"}}`), nil
	}
	if joined == "api repos/contributor/renamed-source" {
		return []byte(f.fork), nil
	}
	return f.forgeFixture.Run(ctx, name, args...)
}

type ownerForgeFixture struct{ identityMismatch, noPush bool }

func (f ownerForgeFixture) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	joined := strings.Join(args, " ")
	switch joined {
	case "auth status --hostname github.com":
		return []byte("ok"), nil
	case "api user --jq .login":
		return []byte("owner"), nil
	case "api user --jq {login: .login, id: .id}":
		return []byte(`{"login":"owner","id":123}`), nil
	case "api repos/org/source":
		id := int64(123)
		if f.identityMismatch {
			id = 456
		}
		push := !f.noPush
		data, _ := json.Marshal(map[string]any{
			"full_name": "org/source", "visibility": "public",
			"clone_url": "https://github.com/org/source.git", "default_branch": "main",
			"owner":       map[string]any{"login": "owner", "id": id},
			"permissions": map[string]bool{"push": push},
		})
		return data, nil
	default:
		return nil, fmt.Errorf("unexpected gh call: %s", joined)
	}
}

type localGit struct{ source string }

func (g localGit) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	if name == "git" && len(args) >= 3 && args[0] == "clone" && args[len(args)-3] == "--" {
		args = append([]string(nil), args...)
		args[len(args)-2] = g.source
	}
	return gh.ExecRunner{}.Run(ctx, name, args...)
}

func TestInspectLoadsPinnedPolicyWithoutForkMutation(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "trusted source")
	if err := os.MkdirAll(filepath.Join(source, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	manifestData, err := os.ReadFile("../../examples/project.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(manifestData), "enabled: false", "enabled: true", 1)
	text = strings.Replace(text, "repository: example/project", "repository: org/source", 1)
	if err = os.WriteFile(filepath.Join(source, ".altruforge", "project.yaml"), []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"AGENTS.md", ".altruforge/instructions.md"} {
		full := filepath.Join(source, filepath.FromSlash(path))
		if err = os.MkdirAll(filepath.Dir(full), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(full, []byte("trusted instruction\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, source, "init", "-b", "main")
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "trusted base")
	base := strings.TrimSpace(git(t, source, "rev-parse", "HEAD"))
	limits := manifest.ContributorLimits{MaxDurationSeconds: 900, MaxAttempts: 1}
	expected, err := manifest.Load(strings.NewReader(text), source, base, limits)
	if err != nil {
		t.Fatal(err)
	}
	configureCRLFHost(t, root)
	upstream, _ := json.Marshal(map[string]any{"full_name": "org/source", "visibility": "public", "clone_url": "https://github.com/org/source.git", "default_branch": "main"})
	fixture := forgeFixture{"contributor", string(upstream), ""}
	project, err := (Preparer{Git: localGit{source}, GitHub: gh.Client{Runner: fixture}}).Inspect(
		context.Background(), "org/source", limits)
	if err != nil {
		t.Fatal(err)
	}
	if project.Account != "contributor" || project.Effective == nil || project.Effective.BaseCommit != base {
		t.Fatalf("unexpected trusted preflight result: account=%q policy=%+v", project.Account, project.Effective)
	}
	if !project.Effective.CanStartContribution() || project.Effective.Manifest.Project.Repository != "org/source" {
		t.Fatalf("project opt-in or repository identity was not validated: %+v", project.Effective.Manifest)
	}
	if project.Effective.Manifest.Limits.MaxDurationSeconds != 900 || project.Effective.Manifest.Limits.MaxAttempts != 1 {
		t.Fatalf("contributor limits were not applied: %+v", project.Effective.Manifest.Limits)
	}
	if project.Effective.PolicyDigest != expected.PolicyDigest {
		t.Fatalf("host line-ending conversion changed pinned policy digest: got %s, want %s", project.Effective.PolicyDigest, expected.PolicyDigest)
	}
}

func TestPrepareClonesPinsOptedInBaseAndHandlesUnicodePath(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source repo")
	if err := os.MkdirAll(filepath.Join(source, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, ".altruforge", "project.yaml"), []byte("enabled: true\nproject:\n  repository: org/source\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "README.md"), []byte("pinned instruction\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, source, "init", "-b", "main")
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")
	commit := strings.TrimSpace(git(t, source, "rev-parse", "HEAD"))
	configureCRLFHost(t, root)
	upstream, _ := json.Marshal(map[string]any{"full_name": "org/source", "visibility": "public", "clone_url": "https://github.com/org/source.git", "default_branch": "main"})
	fork, _ := json.Marshal(map[string]any{"full_name": "contributor/source", "visibility": "public", "clone_url": "https://github.com/contributor/source.git", "default_branch": "main", "fork": true, "owner": map[string]string{"login": "contributor"}, "parent": map[string]string{"full_name": "org/source"}})
	path := filepath.Join(root, "work space", "café")
	result, err := (Preparer{Git: localGit{source}, GitHub: gh.Client{Runner: forgeFixture{"contributor", string(upstream), string(fork)}}}).Prepare(context.Background(), "org/source", path, "altruforge/task-1")
	if err != nil {
		t.Fatal(err)
	}
	if result.BaseCommit != commit || result.Path != path || result.Fork != "contributor/source" {
		t.Fatalf("unexpected result: %#v", result)
	}
	if got := git(t, path, "rev-parse", "HEAD"); strings.TrimSpace(got) != commit {
		t.Fatalf("HEAD = %q, want %q", got, commit)
	}
	if got := git(t, path, "branch", "--show-current"); strings.TrimSpace(got) != "altruforge/task-1" {
		t.Fatalf("branch = %q", got)
	}
	if got := git(t, path, "remote", "get-url", "contributor"); strings.TrimSpace(got) != "https://github.com/contributor/source.git" {
		t.Fatalf("fork remote = %q", got)
	}
	if err := os.Remove(filepath.Join(path, "README.md")); err != nil {
		t.Fatal(err)
	}
	git(t, path, "checkout", "--", "README.md")
	content, err := os.ReadFile(filepath.Join(path, "README.md"))
	if err != nil || string(content) != "pinned instruction\n" {
		t.Fatalf("later owned-workspace checkout changed pinned instruction bytes: %q, %v", content, err)
	}
}

func TestPrepareOwnerRouteUsesSameRepoWithoutForkMutation(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "owner source")
	if err := os.MkdirAll(filepath.Join(source, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	manifest := "enabled: true\nproject:\n  repository: org/source\npublication:\n  target: owner\n  branch_prefix: altruforge/\n"
	if err := os.WriteFile(filepath.Join(source, ".altruforge", "project.yaml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, source, "init", "-b", "main")
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")
	client := gh.Client{Runner: ownerForgeFixture{}}
	result, err := (Preparer{Git: localGit{source}, GitHub: client}).Prepare(
		context.Background(), "org/source", filepath.Join(root, "work space"), "altruforge/run_abc")
	if err != nil {
		t.Fatal(err)
	}
	if result.Target != "owner" || result.Fork != "org/source" || result.OwnerAccountID != 123 {
		t.Fatalf("owner route was not pinned to resolved repository/account: %+v", result)
	}
	if got := strings.TrimSpace(git(t, result.Path, "remote", "get-url", "owner-publication")); got != "https://github.com/org/source.git" {
		t.Fatalf("owner remote = %q", got)
	}
	if _, err := gitOutput(context.Background(), result.Path, "remote", "get-url", "contributor"); err == nil {
		t.Fatal("owner mode silently configured a contributor fork")
	}
}

func TestPrepareTargetRejectsPolicyRouteChangeBeforeRemoteMutation(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "owner source")
	if err := os.MkdirAll(filepath.Join(source, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	manifest := "enabled: true\nproject:\n  repository: org/source\npublication:\n  target: owner\n  branch_prefix: altruforge/\n"
	if err := os.WriteFile(filepath.Join(source, ".altruforge", "project.yaml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, source, "init", "-b", "main")
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")
	commit := strings.TrimSpace(git(t, source, "rev-parse", "HEAD"))
	client := gh.Client{Runner: ownerForgeFixture{}}
	_, err := (Preparer{Git: localGit{source}, GitHub: client}).PrepareTarget(
		context.Background(), "org/source", filepath.Join(root, "workspace"), "altruforge/run_abc",
		"fork", "altruforge/", commit)
	if err == nil || !strings.Contains(err.Error(), "route or branch prefix changed") {
		t.Fatalf("changed publication route was allowed to reach remote setup: %v", err)
	}
}

func configureCRLFHost(t *testing.T, root string) {
	t.Helper()
	config := filepath.Join(root, "host-gitconfig")
	if err := os.WriteFile(config, []byte("[core]\n\tautocrlf = true\n\teol = crlf\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", config)
}

func TestPrepareReusesExistingForkWithFullParentMetadata(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(filepath.Join(source, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, ".altruforge", "project.yaml"), []byte("enabled: true\nproject:\n  repository: org/source\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, source, "init", "-b", "main")
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-m", "base")
	upstream, _ := json.Marshal(map[string]any{"full_name": "org/source", "visibility": "public", "clone_url": "https://github.com/org/source.git", "default_branch": "main"})
	fork, _ := json.Marshal(map[string]any{"full_name": "contributor/renamed-source", "visibility": "public", "clone_url": "https://github.com/contributor/renamed-source.git", "default_branch": "main", "fork": true, "owner": map[string]string{"login": "contributor"}, "parent": map[string]string{"full_name": "org/source"}})
	client := gh.Client{Runner: existingForkForge{forgeFixture{"contributor", string(upstream), string(fork)}}}
	result, err := (Preparer{Git: localGit{source}, GitHub: client}).Prepare(context.Background(), "org/source", filepath.Join(root, "workspace"), "topic")
	if err != nil {
		t.Fatal(err)
	}
	if !result.ExistingFork || result.Fork != "contributor/renamed-source" {
		t.Fatalf("existing fork was not reused: %#v", result)
	}
	if got := strings.TrimSpace(git(t, result.Path, "remote", "get-url", "contributor")); got != "https://github.com/contributor/renamed-source.git" {
		t.Fatalf("contributor remote = %q", got)
	}
}

func TestPrepareRequiresOptInAndDoesNotOverwriteExistingDirectory(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(source, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, ".altruforge", "project.yaml"), []byte("enabled: false\nproject:\n  repository: org/source\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, source, "init", "-b", "main")
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=T", "-c", "user.email=t@invalid", "commit", "-m", "base")
	upstream, _ := json.Marshal(map[string]any{"full_name": "org/source", "visibility": "public", "clone_url": "https://github.com/org/source.git", "default_branch": "main"})
	fork, _ := json.Marshal(map[string]any{"full_name": "contributor/source", "visibility": "public", "clone_url": "https://github.com/contributor/source.git", "default_branch": "main", "fork": true, "owner": map[string]string{"login": "contributor"}, "parent": map[string]string{"full_name": "org/source"}})
	p := Preparer{Git: localGit{source}, GitHub: gh.Client{Runner: forgeFixture{"contributor", string(upstream), string(fork)}}}
	path := filepath.Join(root, "workspace")
	if _, err := p.Prepare(context.Background(), "org/source", path, "topic"); err == nil {
		t.Fatal("disabled project accepted")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("workspace retained after rejected opt-in: %v", err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Prepare(context.Background(), "org/source", path, "topic"); err == nil {
		t.Fatal("existing directory accepted")
	}
}

func TestPrepareRejectsSymlinkManifestAndWrongForkParent(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "src")
	if err := os.MkdirAll(filepath.Join(source, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	external := filepath.Join(root, "external.yaml")
	if err := os.WriteFile(external, []byte("enabled: true\nproject:\n  repository: org/source\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, filepath.Join(source, ".altruforge", "project.yaml")); err != nil {
		t.Fatal(err)
	}
	git(t, source, "init", "-b", "main")
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=T", "-c", "user.email=t@invalid", "commit", "-m", "base")
	upstream, _ := json.Marshal(map[string]any{"full_name": "org/source", "visibility": "public", "clone_url": "https://github.com/org/source.git", "default_branch": "main"})
	fork, _ := json.Marshal(map[string]any{"full_name": "contributor/source", "visibility": "public", "clone_url": "https://github.com/contributor/source.git", "default_branch": "main", "fork": true, "owner": map[string]string{"login": "contributor"}, "parent": map[string]string{"full_name": "other/source"}})
	p := Preparer{Git: localGit{source}, GitHub: gh.Client{Runner: forgeFixture{"contributor", string(upstream), string(fork)}}}
	if _, err := p.Prepare(context.Background(), "org/source", filepath.Join(root, "symlink-work"), "topic"); err == nil {
		t.Fatal("symlink opt-in accepted")
	}
	if _, err := os.Stat(filepath.Join(root, "symlink-work")); !os.IsNotExist(err) {
		t.Fatalf("workspace retained: %v", err)
	}

	if err := os.Remove(filepath.Join(source, ".altruforge", "project.yaml")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, ".altruforge", "project.yaml"), []byte("enabled: true\nproject:\n  repository: org/source\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, source, "add", ".")
	git(t, source, "-c", "user.name=T", "-c", "user.email=t@invalid", "commit", "-m", "trusted opt-in")
	if _, err := p.Prepare(context.Background(), "org/source", filepath.Join(root, "wrong-fork"), "topic"); err == nil {
		t.Fatal("fork with unrelated parent accepted")
	}
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}
