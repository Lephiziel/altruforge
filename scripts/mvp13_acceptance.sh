#!/usr/bin/env bash
set -euo pipefail

repo_root=$(git rev-parse --show-toplevel)
cd "$repo_root"

evidence_root=$(mktemp -d "${HOME}/.cache/opencode/mvp13-acceptance.XXXXXX")
echo "Acceptance artifacts: $evidence_root"

go test ./internal/cli -run '^TestProcessAcceptance' -count=1 -v
go test ./internal/orchestrator -run '^(TestStartCompletesBoundedFlowAndPersistsHandoffCheckpoint|TestNoWorkIsDurablyTerminal|TestQuotaDuringSelectionPausesInsteadOfFailingRun)$' -count=1 -v
go test ./... -count=1
go vet ./...
go build -o "$evidence_root/altruforge" ./cmd/altruforge

export XDG_CONFIG_HOME="$evidence_root/config"
mkdir -m 700 -p "$XDG_CONFIG_HOME"
project="$evidence_root/project Ω with spaces"
"$evidence_root/altruforge" init --path "$project"
"$evidence_root/altruforge" validate --path "$project" --json >"$evidence_root/validate.json"
"$evidence_root/altruforge" status --json >"$evidence_root/status.json"
cat "$evidence_root/validate.json"
cat "$evidence_root/status.json"
