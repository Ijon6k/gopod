#!/usr/bin/env bash
set -euo pipefail

REPO="${GOPOD_REPO:-Ijon6k/gopod}"
VERSION="${GOPOD_VERSION:-latest}"
INSTALL_DIR="${GOPOD_INSTALL_DIR:-}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
  linux|darwin) ;;
  *)
    echo "Unsupported OS: $OS (use install-cli.ps1 on Windows)" >&2
    exit 1
    ;;
esac

case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *)
    echo "Unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

if [ "$OS" = "darwin" ] && [ "$ARCH" = "amd64" ]; then
  echo "Prebuilt macOS binaries target arm64; build from source on Intel macOS." >&2
  exit 1
fi

if [ -z "$INSTALL_DIR" ]; then
  if [ -w "/usr/local/bin" ]; then
    INSTALL_DIR="/usr/local/bin"
  else
    INSTALL_DIR="${HOME}/.local/bin"
  fi
fi

mkdir -p "$INSTALL_DIR"

ASSET="gopod-${OS}-${ARCH}"
if [ "$VERSION" = "latest" ]; then
  URL="https://github.com/${REPO}/releases/latest/download/${ASSET}"
else
  URL="https://github.com/${REPO}/releases/download/${VERSION}/${ASSET}"
fi

SUMS_URL="${URL%/${ASSET}}/SHA256SUMS.txt"

TMP_FILE="$(mktemp)"
SUMS_FILE="$(mktemp)"
trap 'rm -f "$TMP_FILE" "$SUMS_FILE"' EXIT

echo "Downloading ${URL}..."
curl -fsSL "$URL" -o "$TMP_FILE"

echo "Verifying SHA-256 checksum..."
if curl -fsSL "$SUMS_URL" -o "$SUMS_FILE" 2>/dev/null; then
  EXPECTED="$(awk -v asset="$ASSET" '$2 == asset || $2 == "*" asset { print tolower($1); exit }' "$SUMS_FILE")"
  if [ -z "$EXPECTED" ]; then
    echo "Error: SHA256SUMS.txt does not contain an entry for ${ASSET}" >&2
    exit 1
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    ACTUAL="$(sha256sum "$TMP_FILE" | awk '{ print tolower($1) }')"
  elif command -v shasum >/dev/null 2>&1; then
    ACTUAL="$(shasum -a 256 "$TMP_FILE" | awk '{ print tolower($1) }')"
  else
    echo "Error: neither sha256sum nor shasum is available to verify the download" >&2
    exit 1
  fi
  if [ "$ACTUAL" != "$EXPECTED" ]; then
    echo "Error: checksum mismatch for ${ASSET} (expected ${EXPECTED}, got ${ACTUAL})" >&2
    exit 1
  fi
else
  echo "Warning: SHA256SUMS.txt is not available for this release; skipping checksum verification." >&2
fi

chmod +x "$TMP_FILE"
mv "$TMP_FILE" "${INSTALL_DIR}/gopod"

echo "Installed gopod CLI to ${INSTALL_DIR}/gopod"
"${INSTALL_DIR}/gopod" --help >/dev/null 2>&1 || true

case ":$PATH:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo "Add ${INSTALL_DIR} to your PATH to run 'gopod' from anywhere:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
