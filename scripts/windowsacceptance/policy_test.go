package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Lephiziel/altruforge/internal/manifest"
)

// These are the public instruction blobs at the frozen fixtureBase.
func TestFixturePinnedPolicyLineEndings(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".altruforge"), 0700); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"README.md":                   "# Altruforge MVP-12 publication integration fixture\n\nThis public repository is a dedicated test target for Draft PR publication and idempotent reconciliation. Only README.md is an allowed change path.\n",
		".altruforge/instructions.md": "# Integration fixture instructions\n\nThis repository exists only to validate the Altruforge Draft PR publication protocol. Keep test changes limited to README.md. Do not add credentials or enable auto-merge.\n",
	}
	write := func(crlf bool) {
		t.Helper()
		for path, content := range files {
			if crlf {
				content = strings.ReplaceAll(content, "\n", "\r\n")
			}
			if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(path)), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	source := "schema_version: '0.1'\nenabled: true\nproject:\n  repository: SkinyFlash/test\n  default_branch: main\ntasks:\n  source: github_issues\n  required_labels:\n    - agent-ready\n  excluded_labels:\n    - security\n  selection: agent_ranked\n  max_active_leases: 1\n  max_open_pull_requests: 2\ninstructions:\n  - README.md\n  - .altruforge/instructions.md\npolicy:\n  allowed_paths:\n    - README.md\n  denied_paths:\n    - .github/**\n    - .altruforge/**\nagent:\n  backend: codex\n  independent_review: true\nexecution:\n  backend: docker\n  image: docker.io/library/golang:1.27\n  platform: linux/amd64\n  network:\n    mode: allowlist\n    allow_hosts:\n      - proxy.golang.org\n      - sum.golang.org\n  cpus: 2\n  memory_mb: 2048\nchecks:\n  - id: fixture-check\n    argv: [go, version]\n    timeout_seconds: 30\n    required: true\nlimits:\n  max_duration_seconds: 1800\n  max_attempts: 2\npublication:\n  draft: true\n  auto_merge: false\n  branch_prefix: altruforge/\n"
	write(false)
	lf, err := manifest.Load(strings.NewReader(source), root, fixtureBase, manifest.ContributorLimits{})
	if err != nil {
		t.Fatal(err)
	}
	write(true)
	crlf, err := manifest.Load(strings.NewReader(source), root, fixtureBase, manifest.ContributorLimits{})
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("fixture LF sha256:%s\nfixture CRLF sha256:%s\n", lf.PolicyDigest, crlf.PolicyDigest)
	if "sha256:"+lf.PolicyDigest != fixturePolicy {
		t.Fatal("LF fixture no longer matches pinned coordinator")
	}
	if lf.PolicyDigest == crlf.PolicyDigest {
		t.Fatal("probe did not distinguish changed instruction bytes")
	}
}
