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
export GITHUB_SHA=0123456789abcdef0123456789abcdef01234567

cd "$temporary_root/checkout-free"
if git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  echo "test directory unexpectedly has a Git checkout" >&2
  exit 1
fi

publisher="$repo_root/scripts/release-publish.sh"
mkdir dist
archive=altruforge_v0.1.0-test_linux_amd64.zip
printf 'fixture\n' >"dist/$archive"
(cd dist && sha256sum "$archive" >"$archive.sha256")
provenance="dist/$archive.provenance.json"
cat >"$provenance" <<JSON
{"artifact":"$archive","source_revision":"$GITHUB_SHA","target_os":"linux","target_arch":"amd64"}
JSON

# The workflow passes a merged directory containing all five package jobs.
for target in linux_arm64 darwin_amd64 darwin_arm64 windows_amd64; do
  touch "dist/altruforge_v0.1.0-test_$target.zip"{,.sha256,.provenance.json}
done
touch dist/altruforge_v0.0.1_linux_amd64.zip
bash "$publisher" dist/*

cat >"$temporary_root/expected" <<'EXPECTED'
release
create
v0.1.0-test
dist/altruforge_v0.1.0-test_linux_amd64.zip
dist/altruforge_v0.1.0-test_linux_amd64.zip.sha256
dist/altruforge_v0.1.0-test_linux_amd64.zip.provenance.json
--repo
Lephiziel/altruforge
--verify-tag
--generate-notes
EXPECTED

if ! diff -u "$temporary_root/expected" "$GH_CAPTURE"; then
  echo "release publisher did not pass the expected checkout-free arguments" >&2
  exit 1
fi

expect_blocked() {
  rm -f "$GH_CAPTURE"
  if bash "$publisher" "$@" 2>"$temporary_root/error" || [[ -e "$GH_CAPTURE" ]]; then
    echo "expected publisher to stop before calling gh" >&2
    exit 1
  fi
}

expect_blocked "dist/$archive" "dist/$archive.sha256"
GITHUB_REF_NAME=v0.2.0-test expect_blocked dist/*
GITHUB_SHA=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa expect_blocked dist/*
expect_blocked dist/* "dist/$archive"
cp "$provenance" "$temporary_root/original.json"
for edit in '.target_os = "darwin"' '.target_arch = "arm64"' '.artifact = "other.zip"'; do
  jq "$edit" "$temporary_root/original.json" >"$provenance"
  expect_blocked dist/*
done
mv "$temporary_root/original.json" "$provenance"
printf 'changed\n' >>"dist/$archive"
expect_blocked dist/*

echo "Linux release asset selection verified offline with a stub gh"
