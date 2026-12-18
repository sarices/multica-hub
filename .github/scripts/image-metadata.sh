#!/usr/bin/env bash
set -euo pipefail

# Compute image tags and the VERSION build-arg for publish-image.yml.
# Usage: IMAGE_NAME=ghcr.io/sarices/multica-hub image-metadata.sh <ref> <sha>
# Output uses GitHub Actions $GITHUB_OUTPUT syntax so the same command works
# as a local dry run (stdout) and as a workflow step (appended to output file).

IMAGE_NAME="${IMAGE_NAME:-ghcr.io/sarices/multica-hub}"
REF="${1:-}"
SHA="${2:-}"

fail() {
  echo "error: $*" >&2
  exit 1
}

[ -n "$REF" ] || fail "missing git ref argument"
[[ "$SHA" =~ ^[0-9a-fA-F]{40}$ ]] || fail "missing or invalid commit SHA: '$SHA'"

short_sha="$(printf '%s' "$SHA" | cut -c1-7 | tr '[:upper:]' '[:lower:]')"
tags=()
version=""

case "$REF" in
  refs/heads/main)
    version="$short_sha"
    tags=("latest" "sha-${short_sha}")
    ;;
  refs/tags/v*)
    tag="${REF#refs/tags/}"
    [[ "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] || \
      fail "tag '$tag' is not a semantic version (expected vMAJOR.MINOR.PATCH)"
    major="${BASH_REMATCH[1]}"
    minor="${BASH_REMATCH[2]}"
    version="$tag"
    tags=("$tag" "v${major}.${minor}" "latest")
    ;;
  *)
    version="$short_sha"
    tags=("sha-${short_sha}")
    ;;
esac

echo "version=${version}"
echo "tags<<__EOF__"
for tag in "${tags[@]}"; do
  echo "${IMAGE_NAME}:${tag}"
done
echo "__EOF__"
