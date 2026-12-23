#!/usr/bin/env bash
set -euo pipefail

: "${GITHUB_REF_NAME:?release tag is required}"
: "${GITHUB_REPOSITORY:?repository is required}"
: "${GITHUB_SHA:?release revision is required}"

# ADR 0005 keeps the complete CI matrix, with one public runtime target.
if [[ ! "$GITHUB_REF_NAME" =~ ^v[0-9][0-9A-Za-z.+_-]*$ ]]; then
  echo "expected a version tag" >&2
  exit 1
fi
archive="altruforge_${GITHUB_REF_NAME}_linux_amd64.zip"
assets=("dist/$archive" "dist/$archive.sha256" "dist/$archive.provenance.json")
for required in "${assets[@]}"; do
  count=0
  for candidate in "$@"; do
    if [[ "$candidate" == "$required" ]]; then
      count=$((count + 1))
    fi
  done
  if [[ "$count" != 1 || ! -f "$required" || -L "$required" ]]; then
    echo "expected one regular release asset at $required" >&2
    exit 1
  fi
done

checksum=$(cd dist && sha256sum "$archive")
if ! printf '%s\n' "$checksum" | cmp -s - "dist/$archive.sha256"; then
  echo "checksum mismatch for $archive" >&2
  exit 1
fi
if ! jq -e -s --arg file "$archive" --arg revision "$GITHUB_SHA" '
  length == 1 and (.[0] | .artifact == $file and .source_revision == $revision
    and .target_os == "linux" and .target_arch == "amd64")
' "dist/$archive.provenance.json" >/dev/null; then
  echo "provenance mismatch for $archive at $GITHUB_SHA" >&2
  exit 1
fi

gh release create \
  "$GITHUB_REF_NAME" \
  "${assets[@]}" \
  --repo "$GITHUB_REPOSITORY" \
  --verify-tag \
  --generate-notes
