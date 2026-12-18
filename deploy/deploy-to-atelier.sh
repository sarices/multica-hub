#!/usr/bin/env bash
set -euo pipefail

# Deploy Multica Hub to atelier (same host as the demo Multica instance).
# atelier keeps /data/docker/multica-hub as plain files rather than a git
# checkout. The complete image (frontend + backend) is pulled from GitHub
# Container Registry by immutable tag, and the existing top-level .env and
# data/ directory are left untouched. Nothing is built on atelier.
# Usage: deploy/deploy-to-atelier.sh [ssh-host] [image-tag]
#   image-tag may also be provided via HUB_IMAGE_TAG.
HOST="${1:-atelier}"
IMAGE_TAG="${2:-${HUB_IMAGE_TAG:-}}"
REMOTE_DIR="/data/docker/multica-hub"
IMAGE_REPO="ghcr.io/sarices/multica-hub"
HEALTH_URL="${HUB_HEALTH_URL:-http://100.79.24.69:3100}"
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

fail() {
  echo "error: $*" >&2
  exit 1
}

test -n "$IMAGE_TAG" || fail "image tag is required (pass [image-tag] or set HUB_IMAGE_TAG)"
if [[ "$IMAGE_TAG" == "latest" ]]; then
  fail "refusing to deploy 'latest' to production; use an immutable tag such as sha-<short sha> or vX.Y.Z"
fi
printf '%s' "$IMAGE_TAG" | grep -Eq '^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$' || fail "invalid image tag: '$IMAGE_TAG'"

test -f "${REPO_DIR}/deploy/atelier/docker-compose.yml" || fail "deploy/atelier/docker-compose.yml is missing"

echo "==> Checking prerequisites on ${HOST}"
ssh -o ConnectTimeout=15 "$HOST" "set -eu
  test -f '${REMOTE_DIR}/.env' || { echo 'error: ${REMOTE_DIR}/.env is missing; refusing to deploy without existing .env' >&2; exit 1; }
  command -v docker >/dev/null 2>&1 || { echo 'error: docker is not installed on atelier' >&2; exit 1; }
  docker compose version >/dev/null 2>&1 || { echo 'error: docker compose plugin is not installed on atelier' >&2; exit 1; }
  mkdir -p '${REMOTE_DIR}/data'
"

ENV_HASH_BEFORE="$(ssh -o ConnectTimeout=15 "$HOST" "sha256sum '${REMOTE_DIR}/.env' | awk '{print \$1}'")"

echo "==> Installing atelier compose file"
ssh -o ConnectTimeout=15 "$HOST" "set -eu
  tmp=\"\$(mktemp '${REMOTE_DIR}/docker-compose.yml.XXXXXX')\"
  cat > \"\$tmp\"
  chmod 644 \"\$tmp\"
  mv \"\$tmp\" '${REMOTE_DIR}/docker-compose.yml'
" < "${REPO_DIR}/deploy/atelier/docker-compose.yml"

echo "==> Pulling ${IMAGE_REPO}:${IMAGE_TAG} and restarting multica-hub on ${HOST}"
ssh -o ConnectTimeout=15 "$HOST" "IMAGE_TAG=$(printf '%q' "$IMAGE_TAG") IMAGE_REPO=$(printf '%q' "$IMAGE_REPO") HEALTH_URL=$(printf '%q' "$HEALTH_URL") bash -s" <<'REMOTE'
set -euo pipefail
cd /data/docker/multica-hub

image="${IMAGE_REPO}:${IMAGE_TAG}"
deploy_env=".deploy-env"

compose() {
  if [[ -f "${deploy_env}" ]]; then
    docker compose --env-file "${deploy_env}" "$@"
  else
    HUB_IMAGE_TAG="${IMAGE_TAG}" docker compose "$@"
  fi
}

if ! docker pull "${image}"; then
  echo "error: failed to pull image ${image}" >&2
  compose ps >&2 || true
  compose logs --tail 100 >&2 || true
  exit 1
fi

tmp_env="${deploy_env}.tmp"
printf 'HUB_IMAGE_TAG=%s\n' "${IMAGE_TAG}" > "${tmp_env}"
chmod 644 "${tmp_env}"
mv "${tmp_env}" "${deploy_env}"

if ! compose up -d --remove-orphans; then
  echo "error: docker compose up failed" >&2
  compose ps >&2 || true
  compose logs --tail 100 >&2 || true
  exit 1
fi

echo "==> Waiting for Hub health checks at ${HEALTH_URL}"
health=""
for attempt in $(seq 1 90); do
  health="$(curl -fsS --max-time 3 "${HEALTH_URL}/api/health" 2>/dev/null || true)"
  if [[ "$health" == *'"status":"ok"'* ]] && [[ "$health" == *'"service":"multica-hub"'* ]]; then
    overview_code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "${HEALTH_URL}/api/overview" 2>/dev/null || true)"
    page_code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "${HEALTH_URL}/" 2>/dev/null || true)"
    # In non-demo mode /api/overview requires a session cookie and returns 401
    # without one; that still proves the API and auth middleware are serving.
    if [[ ( "$overview_code" == "200" || "$overview_code" == "401" ) && "$page_code" == "200" ]]; then
      echo "health OK: ${HEALTH_URL}/api/health -> ${health}; /api/overview -> ${overview_code}; / -> ${page_code}"
      exit 0
    fi
  fi
  sleep 1
done

echo "error: Hub did not pass health checks within 90s (${HEALTH_URL})" >&2
echo "last /api/health response: ${health:-<empty>}" >&2
compose ps >&2 || true
compose logs --tail 100 >&2 || true
exit 1
REMOTE

ENV_HASH_AFTER="$(ssh -o ConnectTimeout=15 "$HOST" "sha256sum '${REMOTE_DIR}/.env' | awk '{print \$1}'")"
if [[ "$ENV_HASH_BEFORE" != "$ENV_HASH_AFTER" ]]; then
  fail "${REMOTE_DIR}/.env changed during deployment"
fi

echo "==> Deployed Multica Hub ${IMAGE_REPO}:${IMAGE_TAG} to ${HOST} (${HEALTH_URL})"
