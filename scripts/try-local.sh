#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cli=${1:-"$root/dist/altruforge"}
if [[ $# -gt 1 || ! -x "$cli" || ! -f "$cli" ]]; then
  echo "Build dist/altruforge first or run bash scripts/try-local.sh /path/to/altruforge" >&2
  exit 2
fi

demo=$(mktemp -d)
trap 'rm -rf -- "$demo"' EXIT
project="$demo/Example project Ω"
manifest="$project/.altruforge/project.yaml"

echo "1. Generate a local policy and coordinator for a fictional Go project."
"$cli" init --path "$project" --repository acme/widgets --default-branch main --coordinator
test -s "$project/.github/workflows/altruforge-coordinator.yml"

echo "2. Check that the generated project starts disabled."
"$cli" validate --path "$project"
grep -qx 'enabled: false' "$manifest"

echo "3. Try to allow automatic merging in the temporary policy."
sed -i 's/^  auto_merge: false$/  auto_merge: true/' "$manifest"
grep -qx '  auto_merge: true' "$manifest"
status=0
result=$("$cli" validate --path "$project" 2>&1) || status=$?
if [[ $status != 2 || "$result" != "invalid publication configuration" ]]; then
  printf 'Unexpected validation result (exit %s)\n%s\n' "$status" "$result" >&2
  exit 1
fi
echo "Blocked as expected. The maintainer keeps the merge decision."
