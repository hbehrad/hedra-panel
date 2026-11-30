#!/bin/bash
# Auto-installer for 3x-ui with traffic multiplier feature
# Usage: curl -sL https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh | bash
# Or: wget -qO- https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh | bash

set -e

REPO="hbehrad/hedra-panel"
BRANCH="main"
INSTALL_DIR="/usr/local/x-ui"
DB_DIR="/etc/x-ui"
BIN_DIR="${INSTALL_DIR}/bin"
LOG_DIR="/var/log/x-ui"

GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
BLUE='\033[0;34m'
NC='\033[0m'

log() { echo -e "${GREEN}[+]${NC} $1"; }
warn() { echo -e "${YELLOW}[!]${NC} $1"; }
err() { echo -e "${RED}[x]${NC} $1"; exit 1; }
info() { echo -e "${BLUE}[i]${NC} $1"; }

check_root() {
    [[ $EUID -eq 0 ]] || err "Must run as root"
}

detect_existing() {
    log "Detecting existing installation..."
    
    if systemctl list-unit-files | grep -q "^x-ui.service"; then
        info "Found existing x-ui service"
        EXISTING_SERVICE=1
    else
        EXISTING_SERVICE=0
    fi
    
    if [[ -f "${INSTALL_DIR}/x-ui" ]]; then
        info "Found existing binary at ${INSTALL_DIR}/x-ui"
        EXISTING_BINARY=1
        # Check version
        "${INSTALL_DIR}/x-ui" -v 2>&1 | head -2 || true
    else
        EXISTING_BINARY=0
    fi
    
    # Check PostgreSQL config FIRST - takes precedence over leftover SQLite file
    # Supports: DATABASE_TYPE=postgres, DATABASE=postgres, DB_TYPE=postgres,
    # XUI_DB_TYPE=postgres, XUI_DB_DSN=postgres://...
    IS_POSTGRES=0
    if [[ -f /etc/default/x-ui ]]; then
        if grep -qiE '(DATABASE_TYPE|DATABASE|DB_TYPE|XUI_DB_TYPE)\s*=\s*postgres' /etc/default/x-ui 2>/dev/null \
           || grep -qiE 'XUI_DB_DSN\s*=.*postgres' /etc/default/x-ui 2>/dev/null; then
            IS_POSTGRES=1
        fi
    fi
    
    if [[ $IS_POSTGRES -eq 1 ]]; then
        info "PostgreSQL database detected (configured in /etc/default/x-ui)"
        EXISTING_DB=2
    elif [[ -f "${DB_DIR}/x-ui.db" ]]; then
        info "Found SQLite database at ${DB_DIR}/x-ui.db"
        EXISTING_DB=1
    else
        EXISTING_DB=0
    fi
}

install_deps() {
    log "Installing dependencies..."
    apt-get update -qq
    apt-get install -y -qq curl wget git unzip 2>/dev/null
}

download_binary() {
    log "Downloading pre-built binary..."
    mkdir -p /tmp/3x-ui-build
    rm -rf /tmp/3x-ui-build/x-ui /tmp/x-ui /tmp/x-ui.tar.gz

    # Get latest release tag + its commit SHA
    RELEASE_URL="https://api.github.com/repos/${REPO}/releases/latest"
    RELEASE_JSON=$(curl -sL "${RELEASE_URL}")
    RELEASE_TAG=$(echo "$RELEASE_JSON" | grep '"tag_name"' | head -1 | cut -d'"' -f4)
    RELEASE_SHA=$(echo "$RELEASE_JSON" | grep '"target_commitish"' | head -1 | cut -d'"' -f4)
    DOWNLOAD_URL=$(echo "$RELEASE_JSON" | grep '"browser_download_url"' | grep 'x-ui-linux' | head -1 | cut -d'"' -f4)

    # Compare release SHA with latest main SHA — if main is ahead, the release
    # is stale and we must build from source to get the newest code.
    MAIN_SHA=$(curl -sL "https://api.github.com/repos/${REPO}/commits/${BRANCH}" | grep '"sha"' | head -1 | cut -d'"' -f4)
    if [[ -n "$MAIN_SHA" && -n "$RELEASE_SHA" && "$MAIN_SHA" != "$RELEASE_SHA" ]]; then
        # Release tag's commit != main HEAD → release is behind main
        warn "Release ${RELEASE_TAG} (${RELEASE_SHA:0:8}) is behind main (${MAIN_SHA:0:8}) — building from source"
        build_from_source
        return
    fi

    if [[ -z "${DOWNLOAD_URL}" ]]; then
        warn "No pre-built release found, falling back to build from source..."
        build_from_source
        return
    fi

    info "Downloading from: ${DOWNLOAD_URL}"
    wget -q --show-progress "${DOWNLOAD_URL}" -O /tmp/x-ui-release.tar.gz

    if [[ ! -f /tmp/x-ui-release.tar.gz ]] || [[ ! -s /tmp/x-ui-release.tar.gz ]]; then
        err "Failed to download binary"
    fi

    # Extract into its own directory so a stray /tmp/x-ui never shadows ours.
    mkdir -p /tmp/3x-ui-build/extract
    tar -xzf /tmp/x-ui-release.tar.gz -C /tmp/3x-ui-build/extract
    rm -f /tmp/x-ui-release.tar.gz

    EXTRACTED=$(find /tmp/3x-ui-build/extract -type f -name x-ui -perm -u+x | head -1)
    if [[ -z "${EXTRACTED}" ]]; then
        EXTRACTED=$(find /tmp/3x-ui-build/extract -type f -name x-ui | head -1)
    fi
    if [[ -z "${EXTRACTED}" ]]; then
        err "Binary not found in archive"
    fi

    chmod +x "${EXTRACTED}"
    mv "${EXTRACTED}" /tmp/3x-ui-build/x-ui
    rm -rf /tmp/3x-ui-build/extract

    # A truncated or wrong-arch binary is worse than a failed install. Only the
    # exit status decides: `-v` prints just the version ("3.11.0") on this build.
    if ! /tmp/3x-ui-build/x-ui -v >/dev/null 2>&1; then
        err "Downloaded binary is not executable on this host"
    fi

    log "Binary downloaded successfully"
}

build_from_source() {
    log "Building from source (this may take 2-5 minutes)..."
    
    # Install Go if needed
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
    
    # Install Node if needed — the repo's .nvmrc pins the required major
    # (frontend needs type-stripping, which landed in Node 22; .nvmrc says 26).
    NODE_MAJOR=$(cat /root/hedra-panel/.nvmrc 2>/dev/null || echo 26)
    [[ "$NODE_MAJOR" =~ ^[0-9]+$ ]] || NODE_MAJOR=26
    if ! command -v node &>/dev/null || [[ "$(node -v | cut -d. -f1 | sed 's/v//')" -lt "$NODE_MAJOR" ]]; then
        log "Installing Node.js ${NODE_MAJOR}.x..."
        curl -fsSL "https://deb.nodesource.com/setup_${NODE_MAJOR}.x" | bash -
        apt-get install -y nodejs
    fi
    
    log "Cloning repository..."
    rm -rf /tmp/3x-ui-build
    git clone --branch "${BRANCH}" --depth 1 "https://github.com/${REPO}.git" /tmp/3x-ui-build
    cd /tmp/3x-ui-build
    
    log "Building frontend..."
    cd /tmp/3x-ui-build/frontend
    npm ci --no-audit --no-fund
    npm run build
    mkdir -p ../internal/web/dist
    cp -r dist/* ../internal/web/dist/
    
    log "Building backend..."
    cd /tmp/3x-ui-build
    CGO_ENABLED=1 CGO_CFLAGS="-D_LARGEFILE64_SOURCE" go build -ldflags "-w -s" -o x-ui main.go
    
    if [[ ! -f x-ui ]]; then
        err "Build failed - binary not created"
    fi
    log "Build completed successfully"
}

backup_existing() {
    log "Creating backups..."
    TIMESTAMP=$(date +%s)
    
    if [[ -f "${INSTALL_DIR}/x-ui" ]]; then
        cp "${INSTALL_DIR}/x-ui" "${INSTALL_DIR}/x-ui.bak.${TIMESTAMP}"
        info "Binary backed up to ${INSTALL_DIR}/x-ui.bak.${TIMESTAMP}"
    fi
    
    if [[ -f "${DB_DIR}/x-ui.db" ]]; then
        cp "${DB_DIR}/x-ui.db" "${DB_DIR}/x-ui.db.bak.${TIMESTAMP}"
        info "Database backed up to ${DB_DIR}/x-ui.db.bak.${TIMESTAMP}"
    fi

    # PostgreSQL: dump the DB if pg_dump is available and a DSN is configured
    if [[ "${IS_POSTGRES:-0}" == "1" ]] && command -v pg_dump >/dev/null 2>&1; then
        DSN=$(grep -E '^XUI_DB_DSN=' /etc/default/x-ui 2>/dev/null | cut -d= -f2- | tr -d '"' || true)
        if [[ -n "$DSN" ]]; then
            if pg_dump "$DSN" > "${DB_DIR}/xui-postgres.bak.${TIMESTAMP}.sql" 2>/dev/null; then
                info "PostgreSQL dump saved to ${DB_DIR}/xui-postgres.bak.${TIMESTAMP}.sql"
            else
                warn "pg_dump failed (non-fatal) - config is backed up, data lives in PostgreSQL"
            fi
        fi
    fi
    
    if [[ -f /etc/default/x-ui ]]; then
        cp /etc/default/x-ui /etc/default/x-ui.bak.${TIMESTAMP}
        info "Config backed up to /etc/default/x-ui.bak.${TIMESTAMP}"
    fi
    
    # Backup service file
    if [[ -f /etc/systemd/system/x-ui.service ]]; then
        cp /etc/systemd/system/x-ui.service /etc/systemd/system/x-ui.service.bak.${TIMESTAMP}
        info "Service file backed up"
    fi
}

stop_service() {
    log "Stopping x-ui service..."
    systemctl stop x-ui 2>/dev/null || true
    pkill -f "x-ui" 2>/dev/null || true
    sleep 3
    
    # Double check
    if pgrep -f "x-ui" >/dev/null; then
        warn "Force killing remaining processes..."
        pkill -9 -f "x-ui" 2>/dev/null || true
        sleep 1
    fi
    info "Service stopped"
}

install_binary() {
    log "Installing new binary..."

    # Refuse to proceed without a working binary: stopping the service first
    # and failing here leaves the panel down.
    if [[ ! -f /tmp/3x-ui-build/x-ui ]]; then
        err "New binary is missing - aborting before touching the running service. Rollback not needed."
    fi
    if ! /tmp/3x-ui-build/x-ui -v >/dev/null 2>&1; then
        err "New binary failed to run - aborting before touching the running service."
    fi

    mkdir -p "${INSTALL_DIR}" "${DB_DIR}" "${BIN_DIR}" "${LOG_DIR}"

    # Stage the binary next to the target, then swap atomically.
    cp /tmp/3x-ui-build/x-ui "${INSTALL_DIR}/x-ui.new"
    chmod 755 "${INSTALL_DIR}/x-ui.new"
    mv -f "${INSTALL_DIR}/x-ui.new" "${INSTALL_DIR}/x-ui"
    info "Binary installed and verified"
}

install_assets() {
    log "Installing Xray core and geo files..."
    
    mkdir -p "${BIN_DIR}"
    
    # Xray core
    if [[ ! -f "${BIN_DIR}/xray-linux-amd64" ]]; then
        info "Downloading Xray core..."
        XRAY_VER=$(curl -s https://api.github.com/repos/XTLS/Xray-core/releases/latest | grep tag_name | cut -d'"' -f4)
        wget -q "https://github.com/XTLS/Xray-core/releases/download/${XRAY_VER}/Xray-linux-64.zip" -O /tmp/xray.zip
        unzip -q /tmp/xray.zip -d "${BIN_DIR}"
        chmod +x "${BIN_DIR}/xray"
        mv "${BIN_DIR}/xray" "${BIN_DIR}/xray-linux-amd64"
        rm /tmp/xray.zip
    fi
    
    # Geo files
    for f in geoip.dat geosite.dat; do
        if [[ ! -f "${BIN_DIR}/${f}" ]]; then
            wget -q "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/${f}" -O "${BIN_DIR}/${f}"
        fi
    done
    info "Assets installed"
}

setup_service() {
    log "Setting up systemd service..."
    
    if [[ -f /etc/systemd/system/x-ui.service ]]; then
        # EXISTING install: never replace the unit. An older official 3x-ui
        # unit carries sandbox hardening and drop-ins that this template does
        # not know about; replacing it loses those. We only make sure ExecStart
        # still points at the binary we just installed.
        info "Existing service unit found - preserving it (sandbox drop-ins intact)"
        sed -i "s|^ExecStart=.*|ExecStart=${INSTALL_DIR}/x-ui|" /etc/systemd/system/x-ui.service
        grep -q '^EnvironmentFile=' /etc/systemd/system/x-ui.service || \
            sed -i "/^\[Service\]/a EnvironmentFile=-/etc/default/x-ui" /etc/systemd/system/x-ui.service
    else
        cat > /etc/systemd/system/x-ui.service << 'UNITEOF'
[Unit]
Description=x-ui Service
After=network.target
Wants=network.target
StartLimitIntervalSec=180
StartLimitBurst=10

[Service]
EnvironmentFile=-/etc/default/x-ui
Environment="XRAY_VMESS_AEAD_FORCED=false"
Type=simple
WorkingDirectory=/usr/local/x-ui/
ExecStart=/usr/local/x-ui/x-ui
ExecReload=/bin/kill -USR1 $MAINPID
Restart=on-failure
RestartSec=5s
KillMode=mixed
NoNewPrivileges=yes
ProtectSystem=full

# The panel intentionally stays root: it supervises the Xray child processes,
# edits netfilter state and reads TLS private keys.
PrivateTmp=yes
UNITEOF
    fi
    
    systemctl daemon-reload
    systemctl enable x-ui
    info "Service configured"
}

start_service() {
    log "Starting x-ui service..."
    systemctl start x-ui
    sleep 5
    
    # Wait for service to be ready
    for i in {1..10}; do
        if systemctl is-active --quiet x-ui; then
            log "x-ui service started successfully!"
            return 0
        fi
        sleep 1
    done
    
    err "Service failed to start. Check: journalctl -u x-ui -n 30"
}

verify_installation() {
    log "Verifying installation..."
    
    # Check binary version
    info "Binary version:"
    "${INSTALL_DIR}/x-ui" -v 2>&1 | head -3 || true
    
    # Check service status
    info "Service status:"
    systemctl status x-ui --no-pager | head -10
    
    # Check database
    if [[ -f /etc/default/x-ui ]] && grep -q 'XUI_DB_TYPE=postgres' /etc/default/x-ui 2>/dev/null; then
        info "PostgreSQL mode detected (existing config preserved)"
        grep -E 'XUI_DB_(TYPE|DSN)' /etc/default/x-ui | sed 's/PASSWORD=.*/PASSWORD=***hidden***/' || true
        info "Backup of the old config: /etc/default/x-ui.bak.${TIMESTAMP} (if a config existed)"
    elif [[ -f "${DB_DIR}/x-ui.db" ]]; then
        info "SQLite database found"
        sqlite3 "${DB_DIR}/x-ui.db" "PRAGMA table_info(inbounds);" 2>/dev/null | grep -E "traffic_ratio|tag" || true
    fi
    
    # Check if panel responds (try both HTTP and HTTPS on common ports)
    sleep 2
    local PANEL_PORT="${XUI_WEB_PORT:-8181}"
    local panel_reached=false
    for proto in https http; do
        for port in 2053 "${PANEL_PORT}"; do
            if curl -sk -o /dev/null -w "%{http_code}" -m 5 "${proto}://127.0.0.1:${port}/" | grep -q "200\|302\|404"; then
                log "Panel is responding on ${proto}://127.0.0.1:${port}"
                panel_reached=true
            fi
        done
    done
    if [[ "${panel_reached}" == false ]]; then
        warn "Panel not responding on common ports yet (may need more time)"
    fi
}

print_summary() {
    echo ""
    echo "=========================================="
    echo "  Installation Complete!"
    echo "=========================================="
    echo ""
    echo "Panel URL (adjust IP accordingly):"
    echo "  https://YOUR_SERVER_IP:2053/  (via nginx/proxy)"
    echo "  http://YOUR_SERVER_IP:8181/   (direct, default port)"
    echo ""
    echo "Default login (first run only):"
    echo "  journalctl -u x-ui -n 10"
    echo ""
    echo "Useful commands:"
    echo "  systemctl status x-ui        # Check status"
    echo "  systemctl restart x-ui       # Restart"
    echo "  journalctl -u x-ui -f        # Follow logs"
    echo "  ${INSTALL_DIR}/x-ui -v       # Check version"
    echo ""
    echo "New features:"
    echo "  - Traffic multiplier in Inbound > Basic tab"
    echo "  - Inbound Groups menu for bulk client assignment"
    echo ""
    echo "Backups saved with timestamp: ${TIMESTAMP}"
    echo "  Binary:   ${INSTALL_DIR}/x-ui.bak.${TIMESTAMP}"
    if [[ -f "${DB_DIR}/x-ui.db" ]]; then
        echo "  Database: ${DB_DIR}/x-ui.db.bak.${TIMESTAMP} (SQLite)"
    fi
    if [[ -f /etc/default/x-ui ]]; then
        echo "  Config:   /etc/default/x-ui.bak.${TIMESTAMP} (PostgreSQL DSN or other env)"
    fi
    if [[ -f /etc/systemd/system/x-ui.service.bak.${TIMESTAMP} ]]; then
        echo "  Service:  /etc/systemd/system/x-ui.service.bak.${TIMESTAMP}"
    fi
    echo ""
    echo "Your clients, inbounds and settings are untouched - only the binary"
    echo "was replaced. The panel auto-adds the new tables/columns on start."
    echo ""
    echo "Rollback: stop x-ui, restore x-ui.bak.${TIMESTAMP}, start x-ui again."
    echo ""
}

# If anything fails after the service has been stopped, bring it back with
# the binary that was working. A half-finished install must never leave the
# panel down.
SERVICE_WAS_STOPPED=0
on_failure() {
    local code=$?
    if [[ "${SERVICE_WAS_STOPPED}" -eq 1 ]]; then
        echo ""
        err_note "Install failed (exit ${code}). Restarting the original x-ui service..."
        systemctl start x-ui 2>/dev/null || true
        if systemctl is-active --quiet x-ui; then
            info "x-ui is back up with the previous binary. Nothing was lost."
            info "Backups are timestamped; rollback is a no-op unless the copy half-applied."
        else
            echo -e "${RED}[x]${NC} Could not restart x-ui automatically. Run: systemctl start x-ui"
        fi
    fi
    exit "${code}"
}
err_note() { echo -e "${RED}[!]${NC} $1"; }

main() {
    check_root
    echo "=========================================="
    echo "      HEDRA Panel Installer"
    echo "  Repo: ${REPO}"
    echo "=========================================="
    echo ""
    trap on_failure EXIT

    detect_existing
    install_deps

    # Try download first, fallback to build
    if ! download_binary; then
        build_from_source
    fi

    backup_existing
    stop_service
    SERVICE_WAS_STOPPED=1
    install_binary
    install_assets
    setup_service
    start_service
    if systemctl is-active --quiet x-ui; then
        SERVICE_WAS_STOPPED=0
    fi
    verify_installation
    print_summary

    # Store commit SHA for auto-update tracking
    REMOTE_SHA=$(curl -sL "https://api.github.com/repos/${REPO}/commits/${BRANCH}" | grep '"sha"' | head -1 | cut -d'"' -f4 2>/dev/null || true)
    if [[ -n "$REMOTE_SHA" ]]; then
        echo "$REMOTE_SHA" > "${INSTALL_DIR}/.commit-sha"
    fi

    # Set up auto-update cron (every 6 hours) unless disabled
    if [[ "${AUTO_UPDATE:-0}" == "1" ]]; then
        setup_auto_update
    fi

    trap - EXIT
}

setup_auto_update() {
    log "Setting up auto-update from GitHub (every 6 hours)..."
    mkdir -p /var/log/x-ui
    # Remove old entries first
    crontab -l 2>/dev/null | grep -v "hedra-panel/main/update.sh" | crontab - 2>/dev/null || true
    # Add new cron entry
    (crontab -l 2>/dev/null; echo "0 */6 * * * root curl -sL https://raw.githubusercontent.com/${REPO}/${BRANCH}/update.sh | bash >> /var/log/x-ui/auto-update.log 2>&1") | crontab -
    info "Auto-update cron installed: every 6 hours from GitHub ${BRANCH}"
    info "To disable: AUTO_UPDATE=0 bash install.sh  OR  crontab -e and remove the update.sh line"
}

main "$@"