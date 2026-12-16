#!/usr/bin/env bash
set -euo pipefail

# Deploy Multica Hub to atelier (same host as the demo Multica instance).
# atelier keeps /data/docker/multica-hub as plain files rather than a git
# checkout, so the source tree is synced to src/ and the existing top-level
# .env and data/ directory are left untouched.
# Usage: deploy/deploy-to-atelier.sh [ssh-host]
HOST="${1:-atelier}"
REMOTE_DIR="/data/docker/multica-hub"
HEALTH_URL="${HUB_HEALTH_URL:-http://100.79.24.69:3100}"
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

VERSION="${VERSION:-$(git -C "$REPO_DIR" rev-parse --short HEAD 2>/dev/null || echo dev)}"

fail() {
  echo "error: $*" >&2
  exit 1
}

echo "==> Checking prerequisites on ${HOST}"
ssh -o ConnectTimeout=15 "$HOST" "set -eu
  test -f '${REMOTE_DIR}/.env' || { echo 'error: ${REMOTE_DIR}/.env is missing; refusing to deploy without existing .env' >&2; exit 1; }
  command -v docker >/dev/null 2>&1 || { echo 'error: docker is not installed on atelier' >&2; exit 1; }
  docker compose version >/dev/null 2>&1 || { echo 'error: docker compose plugin is not installed on atelier' >&2; exit 1; }
  mkdir -p '${REMOTE_DIR}/src' '${REMOTE_DIR}/data'
"

ENV_HASH_BEFORE="$(ssh -o ConnectTimeout=15 "$HOST" "sha256sum '${REMOTE_DIR}/.env' | awk '{print \$1}'")"

echo "==> Syncing repository to ${HOST}:${REMOTE_DIR}/src (VERSION=${VERSION})"
if ssh -o ConnectTimeout=15 "$HOST" 'command -v rsync >/dev/null 2>&1'; then
  echo "    using rsync"
  rsync -az --delete \
    --exclude '.git' \
    --exclude '.github' \
    --exclude '.DS_Store' \
    --exclude 'node_modules' \
    --exclude 'dist' \
    --exclude 'bin' \
    --exclude 'data' \
    --exclude 'coverage' \
    --exclude '.env' \
    --exclude '*.log' \
    -e "ssh -o BatchMode=yes -o ConnectTimeout=15" \
    "${REPO_DIR}/" "${HOST}:${REMOTE_DIR}/src/"
else
  echo "    rsync not available on ${HOST}; falling back to tar over ssh"
  tar -C "${REPO_DIR}" \
    --exclude './.git' \
    --exclude './.github' \
    --exclude './web/node_modules' \
    --exclude './web/dist' \
    --exclude './backend/data' \
    --exclude './data' \
    --exclude './bin' \
    --exclude './.env' \
    -czf - . | ssh -o ConnectTimeout=15 "$HOST" "rm -rf '${REMOTE_DIR}/src' && mkdir -p '${REMOTE_DIR}/src' && tar -xzf - -C '${REMOTE_DIR}/src'"
fi

echo "==> Installing atelier compose file"
ssh -o ConnectTimeout=15 "$HOST" "install -m 644 '${REMOTE_DIR}/src/deploy/atelier/docker-compose.yml' '${REMOTE_DIR}/docker-compose.yml'"

echo "==> Building and restarting multica-hub"
ssh -o ConnectTimeout=15 "$HOST" "VERSION=$(printf '%q' "$VERSION") HEALTH_URL=$(printf '%q' "$HEALTH_URL") bash -s" <<'REMOTE'
set -euo pipefail
cd /data/docker/multica-hub

if ! VERSION="$VERSION" docker compose build; then
  echo "error: docker compose build failed" >&2
  exit 1
fi
if ! VERSION="$VERSION" docker compose up -d --remove-orphans; then
  echo "error: docker compose up failed" >&2
  docker compose logs --tail 100 >&2 || true
  exit 1
fi

echo "==> Waiting for Hub health checks at ${HEALTH_URL}"
health=""
for attempt in $(seq 1 90); do
  health="$(curl -fsS --max-time 3 "${HEALTH_URL}/api/health" 2>/dev/null || true)"
  if [[ "$health" == *'"status":"ok"'* ]] && [[ "$health" == *"\"version\":\"${VERSION}\""* ]]; then
    overview_code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "${HEALTH_URL}/api/overview" 2>/dev/null || true)"
    page_code="$(curl -sS -o /dev/null -w '%{http_code}' --max-time 5 "${HEALTH_URL}/" 2>/dev/null || true)"
    if [[ "$overview_code" == "200" && "$page_code" == "200" ]]; then
      echo "health OK: ${HEALTH_URL}/api/health -> ${health}; /api/overview -> ${overview_code}; / -> ${page_code}"
      exit 0
    fi
  fi
  sleep 1
done

echo "error: Hub did not pass health checks within 90s (${HEALTH_URL})" >&2
echo "last /api/health response: ${health:-<empty>}" >&2
docker compose ps >&2 || true
docker compose logs --tail 100 >&2 || true
exit 1
REMOTE

ENV_HASH_AFTER="$(ssh -o ConnectTimeout=15 "$HOST" "sha256sum '${REMOTE_DIR}/.env' | awk '{print \$1}'")"
if [[ "$ENV_HASH_BEFORE" != "$ENV_HASH_AFTER" ]]; then
  fail "${REMOTE_DIR}/.env changed during deployment"
fi

echo "==> Deployed Multica Hub ${VERSION} to ${HOST} (${HEALTH_URL})"
