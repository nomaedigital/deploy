#!/bin/sh
set -eu

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname "$0")" && pwd)"
VERSION="$(cat "${SCRIPT_DIR}/version")"
RELEASE_VERSION="${VERSION#v}"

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

ARCHIVE="deploy_${RELEASE_VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/nomaedigital/deploy/releases/download/${VERSION}"
TEMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TEMP_DIR"' EXIT HUP INT TERM

curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TEMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TEMP_DIR}/checksums.txt"
EXPECTED="$(awk -v file="$ARCHIVE" '$2 == file { print $1 }' "${TEMP_DIR}/checksums.txt")"

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TEMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
else
  ACTUAL="$(shasum -a 256 "${TEMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
fi
if [ -z "$EXPECTED" ] || [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "checksum verification failed for ${ARCHIVE}" >&2
  exit 1
fi

tar -xzf "${TEMP_DIR}/${ARCHIVE}" -C "$TEMP_DIR"
mkdir -p "${SCRIPT_DIR}/bin"
install -m 0755 "${TEMP_DIR}/deploy" "${SCRIPT_DIR}/bin/deploy"
echo "Installed deploy ${VERSION} to ${SCRIPT_DIR}/bin/deploy"
