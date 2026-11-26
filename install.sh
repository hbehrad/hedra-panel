#!/bin/bash
# Auto-installer for 3x-ui with traffic multiplier feature
# Usage: curl -sL https://raw.githubusercontent.com/hbehrad/3x-ui-trafic-multiplier/main/install.sh | bash
# Or: wget -qO- https://raw.githubusercontent.com/hbehrad/3x-ui-trafic-multiplier/main/install.sh | bash

set -e

REPO="hbehrad/3x-ui-trafic-multiplier"
BRANCH="main"
INSTALL_DIR="/usr/local/x-ui"
DB_DIR="/etc/x-ui"
BIN_DIR="${INSTALL_DIR}/bin"
LOG_DIR="/var/log/x-ui"

GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
NC='\033[0m'

log() { echo -e "${GREEN}[+]${NC} $1"; }
warn() { echo -e "${YELLOW}[!]${NC} $1"; }
err() { echo -e "${RED}[x]${NC} $1"; exit 1; }

check_root() {
    [[ $EUID -eq 0 ]] || err "Must run as root"
}

install_deps() {
    log "Installing dependencies..."
    apt-get update -qq
    apt-get install -y -qq curl wget git build-essential gcc g++ make \
        nodejs npm postgresql-client sqlite3 2>/dev/null || true
}

install_go() {
    if ! command -v go &>/dev/null || [[ "$(go version | grep -oE 'go1\.[0-9]+' | cut -d. -f2)" -lt 21 ]]; then
        log "Installing Go 1.22+..."
        GO_VER="1.22.5"
        wget -q "https://go.dev/dl/go${GO_VER}.linux-amd64.tar.gz" -O /tmp/go.tar.gz
        rm -rf /usr/local/go
        tar -C /usr/local -xzf /tmp/go.tar.gz
        export PATH=$PATH:/usr/local/go/bin
        echo 'export PATH=$PATH:/usr/local/go/bin' >> /etc/profile
    fi
    export PATH=$PATH:/usr/local/go/bin
    log "Go version: $(go version)"
}

clone_repo() {
    log "Cloning repository..."
    rm -rf /tmp/3x-ui-build
    git clone --branch "$BRANCH" --depth 1 "https://github.com/$REPO.git" /tmp/3x-ui-build
    cd /tmp/3x-ui-build
}

build_frontend() {
    log "Building frontend..."
    cd /tmp/3x-ui-build/frontend
    npm ci --no-audit --no-fund 2>/dev/null
    npm run build 2>/dev/null
    mkdir -p ../internal/web/dist
    cp -r dist/* ../internal/web/dist/
}

build_backend() {
    log "Building backend..."
    cd /tmp/3x-ui-build
    export PATH=$PATH:/usr/local/go/bin
    CGO_ENABLED=1 CGO_CFLAGS="-D_LARGEFILE64_SOURCE" go build -ldflags "-w -s" -o x-ui main.go
}

install_panel() {
    log "Installing panel..."
    systemctl stop x-ui 2>/dev/null || true
    pkill -f "x-ui" 2>/dev/null || true
    sleep 2

    # Backup existing
    [[ -f "${INSTALL_DIR}/x-ui" ]] && cp "${INSTALL_DIR}/x-ui" "${INSTALL_DIR}/x-ui.bak.$(date +%s)"
    [[ -f "${DB_DIR}/x-ui.db" ]] && cp "${DB_DIR}/x-ui.db" "${DB_DIR}/x-ui.db.bak.$(date +%s)"

    # Create dirs
    mkdir -p "$INSTALL_DIR" "$DB_DIR" "$BIN_DIR" "$LOG_DIR"

    # Copy binary
    cp /tmp/3x-ui-build/x-ui "$INSTALL_DIR/x-ui"
    chmod 755 "$INSTALL_DIR/x-ui"

    # Copy xray and geo files if not exist
    [[ -f "$BIN_DIR/xray-linux-amd64" ]] || {
        log "Downloading Xray core..."
        XRAY_VER=$(curl -s https://api.github.com/repos/XTLS/Xray-core/releases/latest | grep tag_name | cut -d'"' -f4)
        wget -q "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VER}/Xray-linux-64.zip" -O /tmp/xray.zip
        unzip -q /tmp/xray.zip -d "$BIN_DIR"
        chmod +x "$BIN_DIR/xray"
        mv "$BIN_DIR/xray" "$BIN_DIR/xray-linux-amd64"
        rm /tmp/xray.zip
    }

    # Download geo files
    for f in geoip.dat geosite.dat; do
        [[ -f "$BIN_DIR/$f" ]] || wget -q "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/$f" -O "$BIN_DIR/$f"
    done

    # Create systemd service
    cat > /etc/systemd/system/x-ui.service << 'EOF'
[Unit]
Description=x-ui Service
After=network.target
Wants=network.target

[Service]
Type=simple
WorkingDirectory=/usr/local/x-ui/
ExecStart=/usr/local/x-ui/x-ui
Restart=on-failure
RestartSec=5s
KillMode=mixed
NoNewPrivileges=yes
ProtectSystem=full
PrivateTmp=yes

[Install]
WantedBy=multi-user.target
EOF

    systemctl daemon-reload
    systemctl enable x-ui
    systemctl start x-ui
    sleep 3

    if systemctl is-active --quiet x-ui; then
        log "x-ui service started successfully"
    else
        err "Failed to start x-ui service. Check: journalctl -u x-ui -n 20"
    fi
}

setup_nginx() {
    if command -v nginx &>/dev/null; then
        log "Nginx detected, you may want to configure reverse proxy manually"
        warn "Panel runs on port 2053 (or 8181 direct). Configure nginx to proxy to it."
    fi
}

main() {
    check_root
    log "Starting 3x-ui Traffic Multiplier installation..."
    install_deps
    install_go
    clone_repo
    build_frontend
    build_backend
    install_panel
    setup_nginx
    log "Installation complete!"
    echo ""
    echo "Panel URL: http://YOUR_SERVER_IP:2053/  (or 8181 direct)"
    echo "Default login will be shown in: journalctl -u x-ui -n 10"
    echo ""
    echo "To use traffic multiplier:"
    echo "  1. Login to panel"
    echo "  2. Go to Inbounds → Edit any inbound"
    echo "  3. Basic tab → 'Traffic multiplier' field"
    echo "  4. Set 2.0 for 2x, 0.5 for half, etc."
}

main "$@"