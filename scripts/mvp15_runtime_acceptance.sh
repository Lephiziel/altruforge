#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

if [[ "$(uname -s)" != "Linux" || "$(uname -m)" != "x86_64" ]]; then
  echo "MVP-15 Docker lifecycle acceptance requires Linux amd64." >&2
  exit 2
fi

command -v docker >/dev/null || {
  echo "Docker CLI is required." >&2
  exit 2
}
command -v go >/dev/null || {
  echo "Go is required." >&2
  exit 2
}

evidence_dir="${ALTRUFORGE_MVP15_EVIDENCE_DIR:-docs/evidence/artifacts/mvp15-runtime-acceptance}"
mkdir -p "$evidence_dir"
evidence_dir="$(cd "$evidence_dir" && pwd)"
log_file="$evidence_dir/validation.log"

{
  echo "scenario_suite=mvp15-runtime-acceptance"
  echo "go_version=$(go version)"
  echo "docker_client_server=$(docker version --format '{{.Client.Version}}|{{.Server.Version}}')"
  echo "docker_platform=$(docker info --format '{{.OSType}}/{{.Architecture}}')"
  echo "image=$(docker image inspect --format '{{json .RepoDigests}}|{{.Os}}/{{.Architecture}}' docker.io/library/golang:1.27)"
  echo "command=ALTRUFORGE_MVP15_DOCKER_ACCEPTANCE=1 ALTRUFORGE_MVP15_EVIDENCE_DIR=$evidence_dir go test ./internal/cli -run '^(TestMVP15DockerStopTerminatesActiveWorker|TestMVP15DockerCrashRecoveryAndExplicitResume|TestMVP15ControlledAuthenticationRejectionThroughCLI)$' -count=1 -v"
  ALTRUFORGE_MVP15_DOCKER_ACCEPTANCE=1 \
    ALTRUFORGE_MVP15_EVIDENCE_DIR="$evidence_dir" \
    go test ./internal/cli \
      -run '^(TestMVP15DockerStopTerminatesActiveWorker|TestMVP15DockerCrashRecoveryAndExplicitResume|TestMVP15ControlledAuthenticationRejectionThroughCLI)$' \
      -count=1 -v
} 2>&1 | tee "$log_file"
