#!/usr/bin/env bash
set -euo pipefail

repo_root=$(git rev-parse --show-toplevel)
cd "$repo_root"

evidence_parent="${XDG_CACHE_HOME:-${HOME}/.cache}/altruforge/acceptance"
mkdir -p "$evidence_parent"
chmod 700 "$evidence_parent"
evidence_root=$(mktemp -d "$evidence_parent/mvp13.XXXXXX")
echo "Acceptance artifacts: $evidence_root"

go test ./internal/cli -run '^TestProcessAcceptance' -count=1 -v
go test ./internal/orchestrator -run '^(TestStartCompletesBoundedFlowAndPersistsHandoffCheckpoint|TestNoWorkIsDurablyTerminal|TestQuotaDuringSelectionPausesInsteadOfFailingRun)$' -count=1 -v
go test ./... -count=1
go vet ./...
go build -o "$evidence_root/altruforge" ./cmd/altruforge

export XDG_CONFIG_HOME="$evidence_root/config"
export GH_CONFIG_DIR="${GH_CONFIG_DIR:-$HOME/.config/gh}"
mkdir -m 700 -p "$XDG_CONFIG_HOME"
project="$evidence_root/project Ω with spaces"
"$evidence_root/altruforge" init --path "$project" --repository acme/widgets --default-branch main
"$evidence_root/altruforge" validate --path "$project" --json >"$evidence_root/validate.json"
"$evidence_root/altruforge" status --json >"$evidence_root/status.json"
cat "$evidence_root/validate.json"
cat "$evidence_root/status.json"

if [[ $# -gt 1 ]]; then
  echo "Usage: $0 [owner/repository-for-live-no-work-check]" >&2
  exit 2
fi

if [[ $# -eq 1 ]]; then
  repository=$1
  if [[ ! "$repository" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then
    echo "Repository must be owner/name" >&2
    exit 2
  fi
  set +e
  "$evidence_root/altruforge" run "$repository" \
    --max-duration=60s --max-attempts=1 --json \
    >"$evidence_root/live-no-work.stdout" \
    2>"$evidence_root/live-no-work.stderr"
  run_exit=$?
  set -e
  if [[ $run_exit -ne 3 ]]; then
    echo "Expected no-work exit code 3, got $run_exit" >&2
    cat "$evidence_root/live-no-work.stdout" "$evidence_root/live-no-work.stderr" >&2
    exit 1
  fi
  grep -q '"reason":"no_work"' "$evidence_root/live-no-work.stdout"
  grep -q 'Progress: No eligible work was found\.' "$evidence_root/live-no-work.stderr"
  "$evidence_root/altruforge" status --json >"$evidence_root/live-no-work.status.json"
  cat "$evidence_root/live-no-work.stdout"
  cat "$evidence_root/live-no-work.stderr"
  cat "$evidence_root/live-no-work.status.json"
fi
