#!/usr/bin/env bash
# Razad one-command installer.
#
# Usage:
#   curl -fsSL https://github.com/halimdirgantara/razad/raw/main/scripts/install.sh | sudo bash
#
# Environment overrides:
#   RAZAD_VERSION   git tag/ref to download (default: latest)
#   RAZAD_PORT      listen port (default: 8080)
#   RAZAD_HOST      listen host (default: 0.0.0.0)
#   RAZAD_DATA_DIR  data directory (default: /var/lib/razad)
#   RAZAD_NO_SERVICE set to 1 to skip systemd unit creation
set -euo pipefail

REPO="halimdirgantara/razad"
BINARY_NAME="razad-daemon"
INSTALL_BIN="/usr/local/bin/${BINARY_NAME}"
SERVICE_NAME="razad"
DATA_DIR="${RAZAD_DATA_DIR:-/var/lib/razad}"
CONFIG_PATH="/etc/razad/razad.yaml"
PORT="${RAZAD_PORT:-8080}"
HOST="${RAZAD_HOST:-0.0.0.0}"
NO_SERVICE="${RAZAD_NO_SERVICE:-0}"

log() { printf '\033[1;34m[razad]\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m[razad]\033[0m %s\n' "$*" >&2; }
die() { printf '\033[1;31m[razad]\033[0m %s\n' "$*" >&2; exit 1; }

require_root() {
    if [ "$(id -u)" -ne 0 ]; then
        die "must be run as root (try: sudo bash install.sh)"
    fi
}

detect_os() {
    if [ -f /etc/os-release ]; then
        . /etc/os-release
        OS_ID="${ID:-unknown}"
        OS_VERSION="${VERSION_ID:-}"
    else
        OS_ID="unknown"
        OS_VERSION=""
    fi

    case "${OS_ID}" in
        ubuntu|debian) ;;
        *)
            warn "unsupported distro: ${OS_ID} ${OS_VERSION} (continuing anyway)"
            ;;
    esac

    if ! command -v systemctl >/dev/null 2>&1; then
        warn "systemd not detected — service management will be skipped"
        NO_SERVICE=1
    fi
}

install_dependencies() {
    log "installing OS dependencies"
    if command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update -qq
        apt-get install -y -qq curl ca-certificates sqlite3 >/dev/null
    elif command -v dnf >/dev/null 2>&1; then
        dnf install -y curl ca-certificates sqlite
    elif command -v yum >/dev/null 2>&1; then
        yum install -y curl ca-certificates sqlite
    else
        warn "no supported package manager found — please ensure curl, ca-certificates, and sqlite are installed"
    fi
}

detect_arch() {
    local arch
    arch="$(uname -m)"
    case "${arch}" in
        x86_64)            echo "amd64" ;;
        aarch64|arm64)     echo "arm64" ;;
        armv7l)            echo "armv7" ;;
        *) die "unsupported architecture: ${arch}" ;;
    esac
}

resolve_version() {
    if [ -n "${RAZAD_VERSION:-}" ]; then
        echo "${RAZAD_VERSION}"
        return
    fi
    # Try the latest GitHub release; fall back to "main".
    if command -v curl >/dev/null 2>&1; then
        local latest
        latest="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
            | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n1 || true)"
        if [ -n "${latest}" ]; then
            echo "${latest}"
            return
        fi
    fi
    echo "main"
}

download_binary() {
    local version="$1"
    local arch="$2"
    local tmp
    tmp="$(mktemp -d)"
    trap 'rm -rf "${tmp}"' EXIT

    log "downloading razad-daemon ${version} (${arch})"
    local url="https://github.com/${REPO}/raw/${version}/razad-daemon"
    if ! curl -fL --retry 3 -o "${tmp}/${BINARY_NAME}" "${url}"; then
        die "failed to download ${url}"
    fi
    chmod +x "${tmp}/${BINARY_NAME}"
    install -m 0755 "${tmp}/${BINARY_NAME}" "${INSTALL_BIN}"
}

run_daemon_install() {
    log "generating systemd unit and config"
    "${INSTALL_BIN}" -install \
        -data-dir "${DATA_DIR}" \
        -config "${CONFIG_PATH}" \
        -host "${HOST}" \
        -port "${PORT}" \
        -service-name "${SERVICE_NAME}"
}

post_install_message() {
    cat <<EOF

  \033[1;32mRazad installed successfully.\033[0m

  Binary:    ${INSTALL_BIN}
  Config:    ${CONFIG_PATH}
  Data dir:  ${DATA_DIR}

  Next steps:
    sudo systemctl status ${SERVICE_NAME}
    sudo systemctl logs -f ${SERVICE_NAME}
    open http://<server>:${PORT}

  Default admin (created on first start):
    email:    admin@razad.local
    password: razadadmin
    \033[1;31mchange this password immediately\033[0m

EOF
}

main() {
    require_root
    detect_os
    install_dependencies

    local arch version
    arch="$(detect_arch)"
    version="$(resolve_version)"

    download_binary "${version}" "${arch}"

    if [ "${NO_SERVICE}" = "1" ]; then
        log "skipping service creation (NO_SERVICE=1)"
        exit 0
    fi

    run_daemon_install
    post_install_message
}

main "$@"
