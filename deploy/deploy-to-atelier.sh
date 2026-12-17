#!/usr/bin/env bash
set -euo pipefail

# Deploy Multica Hub to atelier (same host as the demo Multica instance).
# atelier keeps /data/docker/multica-hub as plain files rather than a git
# checkout, so the source tree is synced to src/ and the existing top-level
# .env and data/ directory are left untouched. The frontend must already be
# built (web/dist) before running this script; only web/dist is synced to
# atelier and the backend image is built there from deploy/atelier/Dockerfile.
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

test -f "${REPO_DIR}/web/dist/index.html" || fail "frontend build output web/dist/index.html is missing; run 'cd web && npm ci && npm run build' before deploying"
command -v rsync >/dev/null 2>&1 || fail "rsync is required locally to deploy"

echo "==> Checking prerequisites on ${HOST}"
ssh -o ConnectTimeout=15 "$HOST" "set -eu
  test -f '${REMOTE_DIR}/.env' || { echo 'error: ${REMOTE_DIR}/.env is missing; refusing to deploy without existing .env' >&2; exit 1; }
  command -v docker >/dev/null 2>&1 || { echo 'error: docker is not installed on atelier' >&2; exit 1; }
  docker compose version >/dev/null 2>&1 || { echo 'error: docker compose plugin is not installed on atelier' >&2; exit 1; }
  command -v rsync >/dev/null 2>&1 || { echo 'error: rsync is not installed on atelier' >&2; exit 1; }
  mkdir -p '${REMOTE_DIR}/src' '${REMOTE_DIR}/data'
"

ENV_HASH_BEFORE="$(ssh -o ConnectTimeout=15 "$HOST" "sha256sum '${REMOTE_DIR}/.env' | awk '{print \$1}'")"

echo "==> Syncing repository to ${HOST}:${REMOTE_DIR}/src (VERSION=${VERSION})"
rsync -az --delete \
  --include '/web/dist/' \
  --include '/web/dist/***' \
  --exclude '/web/*' \
  --exclude '.git' \
  --exclude '.github' \
  --exclude '.DS_Store' \
  --exclude 'node_modules' \
  --exclude 'bin' \
  --exclude 'data' \
  --exclude 'coverage' \
  --exclude '.env' \
  --exclude '*.log' \
  -e "ssh -o BatchMode=yes -o ConnectTimeout=15" \
  "${REPO_DIR}/" "${HOST}:${REMOTE_DIR}/src/"

echo "==> Verifying only built frontend assets are present on ${HOST}"
ssh -o ConnectTimeout=15 "$HOST" "set -eu
  test -f '${REMOTE_DIR}/src/web/dist/index.html' || { echo 'error: web/dist/index.html missing on atelier' >&2; exit 1; }
  find '${REMOTE_DIR}/src/web' -mindepth 1 -maxdepth 1 ! -name dist -exec rm -rf {} +
  if find '${REMOTE_DIR}/src/web' -mindepth 1 -maxdepth 1 ! -name dist | grep -q .; then
    echo 'error: unexpected frontend source files present on atelier' >&2
    exit 1
  fi
  test -f '${REMOTE_DIR}/src/deploy/atelier/Dockerfile' || { echo 'error: atelier backend Dockerfile missing' >&2; exit 1; }
"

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
docker compose ps >&2 || true
docker compose logs --tail 100 >&2 || true
exit 1
REMOTE

ENV_HASH_AFTER="$(ssh -o ConnectTimeout=15 "$HOST" "sha256sum '${REMOTE_DIR}/.env' | awk '{print \$1}'")"
if [[ "$ENV_HASH_BEFORE" != "$ENV_HASH_AFTER" ]]; then
  fail "${REMOTE_DIR}/.env changed during deployment"
fi

echo "==> Deployed Multica Hub ${VERSION} to ${HOST} (${HEALTH_URL})"
