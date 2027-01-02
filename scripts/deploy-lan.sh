#!/usr/bin/env bash
set -euo pipefail

if [ -f .env.lan ]; then
  set -a
  # shellcheck disable=SC1091
  source .env.lan
  set +a
fi

TARGET="${1:-${GOPOD_LAN_HOST:-}}"
if [ -z "${TARGET}" ]; then
  echo "Usage: GOPOD_LAN_HOST=user@host ./scripts/deploy-lan.sh" >&2
  echo "   or: ./scripts/deploy-lan.sh user@host" >&2
  echo "   or: create gitignored .env.lan with GOPOD_LAN_HOST=user@host" >&2
  exit 1
fi
LOCAL_IMAGE="${GOPOD_LOCAL_IMAGE:-localhost/gopod:edge}"
REMOTE_IMAGE="${GOPOD_REMOTE_IMAGE:-ghcr.io/ijon6k/gopod:edge}"
SERVICE="${GOPOD_SYSTEMD_SERVICE:-}"
if [ -z "${SERVICE}" ]; then
  SERVICE="$(ssh "${TARGET}" "for u in gopod-server.service gopod-pod.service; do if systemctl --user list-unit-files \"\$u\" --no-legend 2>/dev/null | grep -q \"^\$u\"; then echo \"\$u\"; break; fi; done" 2>/dev/null || true)"
  SERVICE="${SERVICE:-gopod-server.service}"
fi
HEALTH_URL="${GOPOD_HEALTH_URL:-http://127.0.0.1:8085/api/health}"
ZSTD_LEVEL="${GOPOD_ZSTD_LEVEL:-3}"

START_TS="$(date +%s)"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo dev)"
BUILD_DATE="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"

echo "==> Building ${LOCAL_IMAGE} (commit: ${COMMIT})..."
BUILD_START="$(date +%s)"
podman build \
  -t "${LOCAL_IMAGE}" \
  --build-arg "GOPOD_COMMIT=${COMMIT}" \
  --build-arg "GOPOD_BUILD_DATE=${BUILD_DATE}" \
  -f Dockerfile .
BUILD_END="$(date +%s)"
echo "==> Build completed in $((BUILD_END - BUILD_START))s"

REMOTE_CMD="podman load && podman tag '${LOCAL_IMAGE}' '${REMOTE_IMAGE}' && systemctl --user restart '${SERVICE}'"
TRANSFER_START="$(date +%s)"
if command -v zstd >/dev/null 2>&1 && ssh "${TARGET}" 'command -v zstd >/dev/null 2>&1'; then
  echo "==> Streaming compressed image via zstd -T0 -${ZSTD_LEVEL} to ${TARGET}..."
  podman save "${LOCAL_IMAGE}" \
    | zstd -T0 "-${ZSTD_LEVEL}" -c \
    | ssh "${TARGET}" "zstd -d -c | ${REMOTE_CMD}"
else
  echo "==> zstd unavailable on host or remote; streaming via gzip -1 to ${TARGET}..."
  podman save "${LOCAL_IMAGE}" \
    | gzip -1 -c \
    | ssh "${TARGET}" "gzip -d -c | ${REMOTE_CMD}"
fi
TRANSFER_END="$(date +%s)"
echo "==> Transfer, load, and restart completed in $((TRANSFER_END - TRANSFER_START))s"

echo "==> Waiting for health check at ${HEALTH_URL}..."
HEALTH_JSON=""
for i in $(seq 1 15); do
  if HEALTH_JSON="$(ssh "${TARGET}" "curl -fsS '${HEALTH_URL}'" 2>/dev/null)"; then
    END_TS="$(date +%s)"
    echo "==> Healthy on attempt ${i}/15: ${HEALTH_JSON}"
    echo "==> Total deploy-lan time: $((END_TS - START_TS))s"
    exit 0
  fi
  sleep 1
done

echo "==> ERROR: Health check failed after 15 attempts (${HEALTH_URL})" >&2
exit 1
