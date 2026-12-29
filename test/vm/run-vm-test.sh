#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

usage() {
    cat <<EOF
Usage: $(basename "$0") <debian|rhel> [OPTIONS]

Runs a disposable Lima VM smoke test for GOPOD.

Options:
  --root    Run installer check with --allow-root (rootful VPS simulation)
  --live    Run full live install and verify :8085 (control plane) and :80 (404)
  --keep    Keep the VM running after the test finishes
  -h, --help
EOF
}

if [ $# -lt 1 ]; then
    usage
    exit 1
fi

DISTRO="$1"
shift

ALLOW_ROOT=false
LIVE=false
KEEP=false

while [ $# -gt 0 ]; do
    case "$1" in
        --root) ALLOW_ROOT=true ;;
        --live) LIVE=true ;;
        --keep) KEEP=true ;;
        -h|--help) usage; exit 0 ;;
        *) echo "Unknown option: $1" >&2; usage; exit 2 ;;
    esac
    shift
done

case "$DISTRO" in
    debian) TEMPLATE="${SCRIPT_DIR}/debian.yaml" ;;
    rhel)   TEMPLATE="${SCRIPT_DIR}/rhel.yaml" ;;
    *) echo "Invalid distro: $DISTRO (expected debian or rhel)" >&2; exit 2 ;;
esac

if ! command -v limactl >/dev/null 2>&1; then
    echo "Error: limactl is not installed or not in PATH." >&2
    exit 1
fi

VM_NAME="gopod-test-${DISTRO}"

cleanup() {
    if [ "$KEEP" = false ]; then
        echo "==> Cleaning up VM ${VM_NAME}..."
        limactl delete -f "$VM_NAME" >/dev/null 2>&1 || true
    else
        echo "==> Keeping VM ${VM_NAME} running (delete with: limactl delete -f ${VM_NAME})"
    fi
}
trap cleanup EXIT

if ! limactl list -q | grep -qx "$VM_NAME"; then
    echo "==> Starting Lima VM ${VM_NAME} (${TEMPLATE})..."
    limactl start -y --name="$VM_NAME" --set ".param.repoDir=\"${REPO_ROOT}\"" "$TEMPLATE"
else
    echo "==> Reusing existing Lima VM ${VM_NAME}..."
    limactl start "$VM_NAME" >/dev/null 2>&1 || true
fi

echo "==> Inspecting OS, SELinux, and Podman environment..."
limactl shell "$VM_NAME" -- bash -lc '
    set -e
    . /etc/os-release && echo "OS: ${PRETTY_NAME}"
    command -v getenforce >/dev/null 2>&1 && echo "SELinux: $(getenforce)" || echo "SELinux: not present"
    podman --version
    systemctl --user is-active podman.socket || echo "podman.socket: inactive"
'

INSTALL_ARGS="-y --channel=edge"
if [ "$ALLOW_ROOT" = true ]; then
    INSTALL_ARGS="${INSTALL_ARGS} --allow-root"
fi

if [ "$LIVE" = true ]; then
    echo "==> Running live install.sh inside ${VM_NAME}..."
    if [ "$ALLOW_ROOT" = true ]; then
        limactl shell "$VM_NAME" -- sudo bash /workspace/scripts/install.sh ${INSTALL_ARGS}
    else
        limactl shell "$VM_NAME" -- bash /workspace/scripts/install.sh ${INSTALL_ARGS}
    fi

    echo "==> Verifying :8085 control plane responds and :80 catch-all returns 404..."
    limactl shell "$VM_NAME" -- bash -lc '
        set -e
        code_panel=$(curl -sS -o /dev/null -w "%{http_code}" http://127.0.0.1:8085/api/auth/status)
        echo "GET :8085/api/auth/status -> ${code_panel}"
        test "$code_panel" -eq 200

        code_catchall=$(curl -sS -o /dev/null -w "%{http_code}" http://127.0.0.1:80/)
        echo "GET :80/ -> ${code_catchall}"
        test "$code_catchall" -eq 404
    '
else
    echo "==> Running install.sh --dry-run inside ${VM_NAME}..."
    if [ "$ALLOW_ROOT" = true ]; then
        limactl shell "$VM_NAME" -- sudo bash /workspace/scripts/install.sh ${INSTALL_ARGS} --dry-run
    else
        limactl shell "$VM_NAME" -- bash /workspace/scripts/install.sh ${INSTALL_ARGS} --dry-run
    fi
fi

echo "==> VM test (${DISTRO}) passed!"
