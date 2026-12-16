#!/usr/bin/env bash
set -euo pipefail

# Deploy Multica Hub to atelier (same host as the demo Multica instance).
# Usage: deploy/deploy-to-atelier.sh [ssh-host]
HOST="${1:-atelier}"
REMOTE_DIR="/data/docker/multica-hub"
REPO_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

echo "==> Syncing source to ${HOST}:${REMOTE_DIR}/src"
ssh "$HOST" "rm -rf ${REMOTE_DIR}/src && mkdir -p ${REMOTE_DIR}/src ${REMOTE_DIR}/data"
tar -C "$REPO_DIR" \
  --exclude './.git' \
  --exclude './web/node_modules' \
  --exclude './web/dist' \
  --exclude './backend/data' \
  --exclude './data' \
  --exclude './bin' \
  --exclude './.env' \
  -czf - . | ssh "$HOST" "tar -xzf - -C ${REMOTE_DIR}/src"

ssh "$HOST" "cp ${REMOTE_DIR}/src/deploy/atelier/docker-compose.yml ${REMOTE_DIR}/docker-compose.yml"

echo "==> Building and starting multica-hub"
ssh "$HOST" "set -e
cd ${REMOTE_DIR}
test -f docker-compose.yml || { echo 'missing ${REMOTE_DIR}/docker-compose.yml'; exit 1; }
test -f .env || { echo 'missing ${REMOTE_DIR}/.env'; exit 1; }
docker compose build
docker compose up -d --remove-orphans
for i in \$(seq 1 60); do
  if curl -fsS http://100.79.24.69:3100/healthz >/dev/null 2>&1 && curl -fsS http://100.79.24.69:3100/api/health >/dev/null 2>&1; then
    echo 'healthz OK'
    exit 0
  fi
  sleep 1
done
echo 'healthz did not become ready' >&2
docker compose logs --tail 50 >&2
exit 1
"

echo "==> Deployed: http://100.79.24.69:3100"
