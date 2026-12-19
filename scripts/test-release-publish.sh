#!/usr/bin/env bash
set -euo pipefail

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
temporary_root=$(mktemp -d)
trap 'rm -rf "$temporary_root"' EXIT

mkdir -p "$temporary_root/bin" "$temporary_root/checkout-free"
cat >"$temporary_root/bin/gh" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$@" >"$GH_CAPTURE"
STUB
chmod +x "$temporary_root/bin/gh"

export PATH="$temporary_root/bin:$PATH"
export GH_CAPTURE="$temporary_root/arguments"
export GH_TOKEN=not-a-real-token
export GITHUB_REPOSITORY=Lephiziel/altruforge
export GITHUB_REF_NAME=v0.1.0-test

cd "$temporary_root/checkout-free"
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  echo "test directory unexpectedly has a Git checkout" >&2
  exit 1
fi

bash "$repo_root/scripts/release-publish.sh" \
  dist/altruforge_linux_amd64.zip \
  dist/altruforge_linux_amd64.zip.sha256

cat >"$temporary_root/expected" <<'EXPECTED'
release
create
v0.1.0-test
dist/altruforge_linux_amd64.zip
dist/altruforge_linux_amd64.zip.sha256
--repo
Lephiziel/altruforge
--verify-tag
--generate-notes
EXPECTED

if ! diff -u "$temporary_root/expected" "$GH_CAPTURE"; then
  echo "release publisher did not pass the expected checkout-free arguments" >&2
  exit 1
fi

echo "release publisher arguments verified; stub gh prevented network publication"
