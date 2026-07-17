#!/bin/sh
set -eu

REPOSITORY="nomaedigital/deploy"
VERSION="${DEPLOY_VERSION:-latest}"
INSTALL_DIR="${DEPLOY_INSTALL_DIR:-${HOME}/.local/bin}"

case "$(uname -s)" in
  Darwin) OS=darwin ;;
  Linux) OS=linux ;;
  *) echo "deploy supports macOS and Linux" >&2; exit 1 ;;
esac

case "$(uname -m)" in
  arm64|aarch64) ARCH=arm64 ;;
  x86_64|amd64) ARCH=amd64 ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 1 ;;
esac

if [ "$VERSION" = latest ]; then
  VERSION="$(curl -fsSL "https://api.github.com/repos/${REPOSITORY}/releases/latest" | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
fi
if [ -z "$VERSION" ]; then
  echo "could not resolve a deploy release" >&2
  exit 1
fi

RELEASE_VERSION="${VERSION#v}"
ARCHIVE="deploy_${RELEASE_VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPOSITORY}/releases/download/${VERSION}"
TEMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TEMP_DIR"' EXIT HUP INT TERM

curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TEMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TEMP_DIR}/checksums.txt"

EXPECTED="$(awk -v file="$ARCHIVE" '$2 == file { print $1 }' "${TEMP_DIR}/checksums.txt")"
if [ -z "$EXPECTED" ]; then
  echo "release checksum does not contain ${ARCHIVE}" >&2
  exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TEMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
else
  ACTUAL="$(shasum -a 256 "${TEMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
fi
if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "checksum verification failed for ${ARCHIVE}" >&2
  exit 1
fi

tar -xzf "${TEMP_DIR}/${ARCHIVE}" -C "$TEMP_DIR"
mkdir -p "$INSTALL_DIR"
install -m 0755 "${TEMP_DIR}/deploy" "${INSTALL_DIR}/deploy"
echo "Installed deploy ${VERSION} to ${INSTALL_DIR}/deploy"
