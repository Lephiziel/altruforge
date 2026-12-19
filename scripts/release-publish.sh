#!/usr/bin/env bash
set -euo pipefail

: "${GITHUB_REF_NAME:?release tag is required}"
: "${GITHUB_REPOSITORY:?repository is required}"

gh release create \
  "$GITHUB_REF_NAME" \
  "$@" \
  --repo "$GITHUB_REPOSITORY" \
  --verify-tag \
  --generate-notes
