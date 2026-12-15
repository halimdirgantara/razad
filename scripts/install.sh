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
APPCTL_BIN="/usr/local/libexec/razad-appctl"
APPCTL_SOCKET="/run/razad/appctl.sock"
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

ensure_service_users() {
    if ! getent group razad-db >/dev/null 2>&1; then
        groupadd --system razad-db 2>/dev/null || true
    fi
    if ! id -u razad-db >/dev/null 2>&1; then
        useradd --system --no-create-home --shell /usr/sbin/nologin --gid razad-db razad-db 2>/dev/null || true
    fi
}

install_dependencies() {
    log "installing OS dependencies"
    if command -v apt-get >/dev/null 2>&1; then
        export DEBIAN_FRONTEND=noninteractive
        apt-get update -qq
        apt-get install -y -qq curl ca-certificates sqlite3 nftables nginx >/dev/null
        systemctl enable --now nginx >/dev/null 2>&1 || warn "nginx installed but not started"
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

    local ver="${version#v}"
    local asset="razad-daemon_${ver}_linux_${arch}.tar.gz"
    local base="https://github.com/${REPO}/releases/download/${version}"
    log "downloading ${asset}"
    if ! curl -fL --retry 3 -o "${tmp}/${asset}" "${base}/${asset}"; then
        die "failed to download ${base}/${asset}"
    fi
    if ! curl -fsSL -o "${tmp}/SHA256SUMS" "${base}/SHA256SUMS"; then
        die "failed to download ${base}/SHA256SUMS"
    fi
    if ! grep -F " ${asset}" "${tmp}/SHA256SUMS" > "${tmp}/asset.sum"; then
        die "${asset} is not listed in SHA256SUMS"
    fi
    ( cd "${tmp}" && sha256sum -c asset.sum ) || die "checksum verification failed for ${asset}"
    tar -xzf "${tmp}/${asset}" -C "${tmp}"
    local binary
    binary="$(find "${tmp}" -type f -name "${BINARY_NAME}" | head -n 1)"
    if [[ -z "${binary}" ]]; then
        die "${BINARY_NAME} not found inside ${asset}"
    fi
    install -m 0755 "${binary}" "${INSTALL_BIN}"
    local helper
    helper="$(find "${tmp}" -type f -name "razad-appctl" | head -n 1)"
    if [[ -n "${helper}" ]]; then
        install -d -m 0755 "$(dirname "${APPCTL_BIN}")"
        install -m 0755 "${helper}" "${APPCTL_BIN}"
    else
        warn "razad-appctl not found in ${asset}; app isolation helper not installed"
    fi
    rm -rf "${tmp}"
    trap - EXIT
}

install_appctl_unit() {
    if [[ ! -x "${APPCTL_BIN}" ]]; then
        warn "skipping appctl unit: ${APPCTL_BIN} is missing"
        return
    fi
    log "installing appctl socket and service"
    install -d -m 0755 /run/razad
    cat > /etc/systemd/system/razad-appctl.socket <<'EOF'
[Unit]
Description=Razad app supervisor socket
PartOf=razad-appctl.service

[Socket]
ListenStream=/run/razad/appctl.sock
SocketMode=0660
SocketUser=root
SocketGroup=razad
RemoveOnStop=yes

[Install]
WantedBy=sockets.target
EOF
    cat > /etc/systemd/system/razad-appctl.service <<EOF
[Unit]
Description=Razad app supervisor
Requires=razad-appctl.socket
After=razad-appctl.socket

[Service]
Type=simple
ExecStart=${APPCTL_BIN} -root ${DATA_DIR} -socket ${APPCTL_SOCKET} -nginx /etc/nginx
Restart=on-failure
RestartSec=2
NoNewPrivileges=no

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable --now razad-appctl.socket

    # Point the daemon at the helper now that the socket exists. Without this
    # drop-in the daemon silently runs apps under its own UID (`local` runner).
    install -d -m 0755 /etc/systemd/system/razad.service.d
    cat > /etc/systemd/system/razad.service.d/10-appctl.conf <<EOF
[Service]
Environment=RAZAD_APPCTL_SOCKET=${APPCTL_SOCKET}
EOF
    systemctl daemon-reload
    if systemctl is-active --quiet "${SERVICE_NAME}"; then
        systemctl restart "${SERVICE_NAME}"
    fi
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

  Razad installed successfully.

  Binary:    ${INSTALL_BIN}
  Config:    ${CONFIG_PATH}
  Data dir:  ${DATA_DIR}

  Next steps:
    sudo systemctl status ${SERVICE_NAME}
    sudo journalctl -u ${SERVICE_NAME} -f
    open http://<server>:${PORT}

  Default admin (created on first start):
    email:    admin@razad.local
    password: set RAZAD_ADMIN_PASSWORD before the first start, or read
              ${DATA_DIR}/initial-admin-password.txt (0600).
    change this password after the first login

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
    if [ "${NO_SERVICE}" != "1" ]; then
        install_appctl_unit
    fi
    post_install_message
}

main "$@"
