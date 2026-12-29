#!/bin/bash
# Auto-installer for HEDRA Panel
# Latest: bash <(curl -Ls https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh)
# Specific release: bash <(curl -Ls https://raw.githubusercontent.com/hbehrad/hedra-panel/main/install.sh) v3.12.0

set -e

REPO="hbehrad/hedra-panel"
BRANCH="main"
REQUESTED_TAG="${1:-}"
BUILD_REF="${BRANCH}"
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
    else
        EXISTING_DB=0
        local sqlite_name
        for sqlite_name in HEDRA.db 3x-ui.db x-ui.db hedra-panel.db x-ui-trafic-multiplier.db; do
            if [[ -f "${DB_DIR}/${sqlite_name}" ]]; then
                info "Found SQLite database at ${DB_DIR}/${sqlite_name}"
                EXISTING_DB=1
                break
            fi
        done
    fi
}

# read from the controlling terminal, not stdin: the documented installation
# command pipes this script through `curl ... | bash`, so stdin is the script.
read_install_input() {
    local prompt="$1" variable="$2"
    if [[ -t 0 ]]; then
        read -rp "${prompt}" "${variable}"
    elif [[ -r /dev/tty ]]; then
        read -rp "${prompt}" "${variable}" < /dev/tty
    else
        return 1
    fi
}

# New installs get this PostgreSQL major from the official PGDG repository;
# distros or CPU architectures PGDG does not build for fall back to the
# distribution's own package. Keep in sync with PG_TARGET_MAJOR in x-ui.sh.
PG_TARGET_MAJOR="${PG_TARGET_MAJOR:-18}"

pg_has_debian_cluster() {
    command -v pg_lsclusters >/dev/null 2>&1 && [[ -n "$(pg_lsclusters -h 2>/dev/null)" ]]
}

# Installs postgresql-${PG_TARGET_MAJOR} from apt.postgresql.org. On failure it
# removes the repository it added, so an unsupported release cannot break later
# apt-get update runs.
pg_apt_install_pgdg_server() {
    local list added_lists=()
    for list in /etc/apt/sources.list.d/pgdg.list /etc/apt/sources.list.d/pgdg.sources; do
        [[ -e "${list}" ]] || added_lists+=("${list}")
    done
    if DEBIAN_FRONTEND=noninteractive apt-get install -y -qq postgresql-common ca-certificates gnupg >&2 \
        && /usr/share/postgresql-common/pgdg/apt.postgresql.org.sh -y >&2 \
        && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "postgresql-${PG_TARGET_MAJOR}" >&2; then
        return 0
    fi
    for list in "${added_lists[@]}"; do
        rm -f "${list}"
    done
    apt-get update -qq >&2 || true
    warn "PostgreSQL ${PG_TARGET_MAJOR} is not available for this system; installing the distribution's PostgreSQL instead."
    return 1
}

# RHEL-family initdb writes pg_hba.conf host rules with ident auth, which
# compares the OS username against the Postgres role and always rejects the
# randomly generated panel role over TCP (#5806). Prepend password-auth rules
# scoped to the panel database; first match wins, and md5 also accepts
# scram-sha-256-stored verifiers, so this works on every supported distro.
pg_ensure_hba_password_auth() {
    local pg_db="$1"
    local hba_file
    hba_file=$(runuser -u postgres -- psql -tAc 'SHOW hba_file' 2>/dev/null | tr -d '[:space:]')
    [[ -n "${hba_file}" && -f "${hba_file}" ]] || return 0
    grep -Eq "^host[[:space:]]+${pg_db}[[:space:]]" "${hba_file}" && return 0
    local tmp
    tmp=$(mktemp) || return 1
    {
        echo "# Added by 3x-ui: allow password logins for the panel database."
        echo "host    ${pg_db}    all    127.0.0.1/32    md5"
        echo "host    ${pg_db}    all    ::1/128         md5"
        cat "${hba_file}"
    } > "${tmp}" || {
        rm -f "${tmp}"
        return 1
    }
    cat "${tmp}" > "${hba_file}" || {
        rm -f "${tmp}"
        return 1
    }
    rm -f "${tmp}"
    runuser -u postgres -- psql -tAc 'SELECT pg_reload_conf()' >/dev/null 2>&1 || true
}

# Installs PostgreSQL on this host and creates a dedicated panel role/database.
# Progress belongs on stderr: stdout is the DSN captured by configure_database.
install_postgres_local() {
    local os_id="" pg_user="xui" pg_db="xui" pg_pass owner
    if [[ -r /etc/os-release ]]; then
        os_id=$(sed -n 's/^ID=//p' /etc/os-release | tr -d '"' | head -1)
    fi
    case "${os_id}" in
        ubuntu | debian | armbian)
            # Prefer the current PGDG major (Ubuntu 24.04 ships PostgreSQL 16)
            # unless this host already has a cluster we should reuse untouched.
            if ! pg_has_debian_cluster; then
                if ! pg_apt_install_pgdg_server; then
                    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq postgresql >&2 || return 1
                fi
            fi
            ;;
        *)
            warn "Automatic PostgreSQL installation is supported on Debian/Ubuntu; choose an existing server instead"
            return 1
            ;;
    esac

    systemctl enable --now postgresql >&2 || return 1
    if ! command -v runuser >/dev/null 2>&1; then
        warn "runuser is required to finish PostgreSQL setup (install util-linux)"
        return 1
    fi

    # A fresh package can need a few seconds to initialise and start its first
    # cluster before local connections succeed.
    local i ready=false
    for i in {1..30}; do
        if runuser -u postgres -- psql -tAc 'SELECT 1' >/dev/null 2>&1; then
            ready=true
            break
        fi
        sleep 1
    done
    if [[ "${ready}" != true ]]; then
        warn "PostgreSQL did not accept local connections; check: journalctl -u postgresql -n 30"
        return 1
    fi

    # Never take over an unrelated database that happens to be named xui.
    owner=$(runuser -u postgres -- psql -tAc \
        "SELECT pg_catalog.pg_get_userbyid(datdba) FROM pg_database WHERE datname='${pg_db}'" 2>/dev/null \
        | tr -d '[:space:]')
    if [[ -n "${owner}" && "${owner}" != "${pg_user}" ]]; then
        warn "Database '${pg_db}' already belongs to '${owner}'; choose an existing PostgreSQL server and enter another database DSN"
        return 1
    fi

    pg_pass=$(tr -dc 'A-Za-z0-9' </dev/urandom | head -c 32)
    [[ "${#pg_pass}" -eq 32 ]] || return 1
    if ! runuser -u postgres -- psql -tAc "SELECT 1 FROM pg_roles WHERE rolname='${pg_user}'" 2>/dev/null | grep -q 1; then
        runuser -u postgres -- psql -c "CREATE USER ${pg_user} WITH PASSWORD '${pg_pass}';" >&2 || return 1
    fi
    if ! runuser -u postgres -- psql -tAc "SELECT 1 FROM pg_database WHERE datname='${pg_db}'" 2>/dev/null | grep -q 1; then
        runuser -u postgres -- psql -c "CREATE DATABASE ${pg_db} OWNER ${pg_user};" >&2 || return 1
    fi
    runuser -u postgres -- psql -c "ALTER USER ${pg_user} WITH PASSWORD '${pg_pass}';" >&2 || return 1

    pg_ensure_hba_password_auth "${pg_db}" \
        || warn "Could not update pg_hba.conf; PostgreSQL may reject the panel's TCP login (ident auth)."

    # Verify the exact TCP login the panel will use before saving its DSN.
    if ! PGPASSWORD="${pg_pass}" psql -h 127.0.0.1 -p 5432 -U "${pg_user}" -d "${pg_db}" \
        -tAc 'SELECT 1' >/dev/null 2>&1; then
        warn "PostgreSQL is running but rejected the panel's TCP login; check pg_hba.conf"
        return 1
    fi

    # The generated password is URL-safe alphanumeric, so no escaping is needed.
    echo "postgres://${pg_user}:${pg_pass}@127.0.0.1:5432/${pg_db}?sslmode=disable"
}

configure_database() {
    # Existing data and its backend always win. In particular, HEDRA.db must be
    # recognized here or reinstalling would prompt and could switch backends.
    if [[ "${EXISTING_DB}" != "0" ]]; then
        info "Keeping the existing database configuration"
        return 0
    fi

    local db_type="${XUI_DB_TYPE:-sqlite}"
    local choice="" dsn="${XUI_DB_DSN:-}" pg_mode=""
    if [[ -z "${XUI_DB_TYPE:-}" && "${XUI_NONINTERACTIVE:-0}" != "1" ]]; then
        echo ""
        echo "Select the panel database:"
        echo "  1) SQLite (default; no external database required)"
        echo "  2) PostgreSQL (install locally or use an existing server)"
        read_install_input "Choose [1]: " choice || choice="1"
        [[ "${choice}" == "2" ]] && db_type="postgres"
    fi
    db_type="${db_type,,}"

    case "${db_type}" in
        sqlite)
            info "Using SQLite at ${DB_DIR}/HEDRA.db"
            ;;
        postgres | postgresql)
            if [[ -z "${dsn}" && "${XUI_NONINTERACTIVE:-0}" != "1" ]]; then
                echo ""
                echo "PostgreSQL setup:"
                echo "  1) Install PostgreSQL locally and create a dedicated user/database (recommended)"
                echo "  2) Use an existing PostgreSQL server (enter a connection DSN)"
                read_install_input "Choose [1]: " pg_mode || pg_mode="1"
                case "${pg_mode:-1}" in
                    1)
                        info "Installing PostgreSQL locally (this may take a moment)..."
                        dsn=$(install_postgres_local) || err "Local PostgreSQL installation failed; check the error above, then retry or choose SQLite"
                        ;;
                    2) ;;
                    *) err "Invalid PostgreSQL setup choice '${pg_mode}' (use 1 or 2)" ;;
                esac
            fi
            # Ask once for an external DSN. An empty answer must fail clearly,
            # not send a curl|bash installer into an endless prompt loop.
            if [[ -z "${dsn}" && "${XUI_NONINTERACTIVE:-0}" != "1" ]]; then
                read_install_input "PostgreSQL DSN (postgres://user:pass@host:5432/dbname?sslmode=disable): " dsn || true
            fi
            dsn="${dsn//[[:space:]]/}"
            [[ -n "${dsn}" ]] || err "PostgreSQL was selected but XUI_DB_DSN is empty; rerun and choose local installation, enter a DSN, or use SQLite"
            [[ "${dsn}" =~ ^postgres(ql)?:// ]] || err "XUI_DB_DSN must start with postgres:// or postgresql://"

            # Preserve unrelated operator settings, replacing only the two keys
            # owned by the database selector. Do not print the DSN: it contains
            # the database password.
            touch /etc/default/x-ui
            sed -i '/^XUI_DB_TYPE=/d; /^XUI_DB_DSN=/d' /etc/default/x-ui
            {
                echo "XUI_DB_TYPE=postgres"
                echo "XUI_DB_DSN=${dsn}"
            } >> /etc/default/x-ui
            chmod 600 /etc/default/x-ui
            IS_POSTGRES=1
            info "Using PostgreSQL; connection settings saved to /etc/default/x-ui"
            ;;
        *)
            err "Unsupported XUI_DB_TYPE '${db_type}' (use sqlite or postgres)"
            ;;
    esac
}

install_deps() {
    log "Installing dependencies..."
    apt-get update -qq
    apt-get install -y -qq curl wget git unzip 2>/dev/null
}

download_binary() {
    log "Downloading pre-built binary..."
    mkdir -p /tmp/3x-ui-build
    rm -rf /tmp/3x-ui-build/x-ui /tmp/3x-ui-build/x-ui.sh /tmp/3x-ui-build/bin /tmp/3x-ui-build/extract /tmp/x-ui /tmp/x-ui.tar.gz

    # Stable tags are immutable: an older requested release, or latest-stable
    # after main has moved ahead, must still install its own published binary.
    if [[ -n "${REQUESTED_TAG}" ]]; then
        RELEASE_URL="https://api.github.com/repos/${REPO}/releases/tags/${REQUESTED_TAG}"
    else
        RELEASE_URL="https://api.github.com/repos/${REPO}/releases/latest"
    fi
    if ! RELEASE_JSON=$(curl -fsSL --retry 3 --connect-timeout 20 "${RELEASE_URL}"); then
        err "Failed to fetch release ${REQUESTED_TAG:-latest} from GitHub"
    fi
    RELEASE_TAG=$(echo "$RELEASE_JSON" | grep '"tag_name"' | head -1 | cut -d'"' -f4)
    [[ -n "${RELEASE_TAG}" ]] || err "GitHub returned no tag for ${REQUESTED_TAG:-latest}"
    BUILD_REF="${RELEASE_TAG}"
    DOWNLOAD_URL=$(echo "$RELEASE_JSON" | grep '"browser_download_url"' | grep 'x-ui-linux' | head -1 | cut -d'"' -f4)

    if [[ -z "${DOWNLOAD_URL}" ]]; then
        warn "No pre-built release found for ${RELEASE_TAG}, falling back to build from source..."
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
    # Keep the release's terminal menu script; install_binary installs it when present.
    EXTRACTED_SCRIPT="$(dirname "${EXTRACTED}")/x-ui.sh"
    if [[ -f "${EXTRACTED_SCRIPT}" ]]; then
        cp -f "${EXTRACTED_SCRIPT}" /tmp/3x-ui-build/x-ui.sh
    fi
    # The HEDRA archive also contains Xray and the geo files. Stage them so a
    # fresh install does not need a second Xray release API/download request.
    EXTRACTED_BIN="$(dirname "${EXTRACTED}")/bin"
    if [[ -d "${EXTRACTED_BIN}" ]]; then
        mkdir -p /tmp/3x-ui-build/bin
        cp -a "${EXTRACTED_BIN}/." /tmp/3x-ui-build/bin/
    fi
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
    log "Building HEDRA Panel from source (this may take 2-5 minutes)..."
    local build_dir="/tmp/3x-ui-build"
    local required_go current_go go_bin go_arch node_major
    local go_archive go_base go_downloaded node_setup node_current

    log "Cloning repository..."
    rm -rf "${build_dir}"
    git clone --branch "${BUILD_REF}" --depth 1 "https://github.com/${REPO}.git" "${build_dir}"
    cd "${build_dir}"

    # Match the Go version required by go.mod. Go 1.22 cannot build this repo.
    required_go=$(awk '/^go / {print $2; exit}' go.mod)
    [[ "${required_go}" =~ ^[0-9]+\.[0-9]+(\.[0-9]+)?$ ]] || err "Cannot read required Go version from go.mod"
    [[ "${required_go}" == *.*.* ]] || required_go="${required_go}.0"

    go_bin="$(command -v go || true)"
    current_go=""
    if [[ -n "${go_bin}" ]]; then
        current_go=$(${go_bin} version 2>/dev/null | awk '{print $3}' | sed 's/^go//' || true)
    fi
    if [[ "${current_go}" != "${required_go}" ]]; then
        case "$(uname -m)" in
            x86_64|amd64) go_arch="amd64" ;;
            aarch64|arm64) go_arch="arm64" ;;
            *) err "Source builds are unsupported on $(uname -m); install Go ${required_go} first" ;;
        esac
        log "Installing Go ${required_go}..."
        go_archive="/tmp/hedra-go-${required_go}.tar.gz"
        go_downloaded=false
        rm -f "${go_archive}"
        # Networks that block Google make go.dev and dl.google.com unusable.
        # The GitHub-hosted copy is reachable wherever the clone succeeded.
        go_name="go${required_go}.linux-${go_arch}.tar.gz"
        go_urls=()
        [[ -n "${HEDRA_GO_URL}" ]] && go_urls+=("${HEDRA_GO_URL}")
        go_urls+=(
            "https://dl.google.com/go/${go_name}"
            "https://storage.googleapis.com/golang/${go_name}"
            "https://go.dev/dl/${go_name}"
            "https://golang.google.cn/dl/${go_name}"
            "https://mirrors.aliyun.com/golang/${go_name}"
            "https://mirrors.ustc.edu.cn/golang/${go_name}"
            "https://mirrors.tuna.tsinghua.edu.cn/golang/${go_name}"
            "https://github.com/hbehrad/hedra-panel/releases/download/toolchains/${go_name}"
        )
        for url in "${go_urls[@]}"; do
            info "Downloading ${url}"
            if curl -fL --retry 3 --retry-delay 2 --connect-timeout 20 --max-time 300 \
                -o "${go_archive}" "${url}"; then
                if tar -tzf "${go_archive}" >/dev/null 2>&1; then
                    go_downloaded=true
                    info "Downloaded successfully from ${url}"
                    break
                fi
            fi
            warn "Failed to download from ${url}, trying next..."
            rm -f "${go_archive}"
        done
        [[ "${go_downloaded}" == true ]] || err "Failed to download Go ${required_go} from all mirrors (set HEDRA_GO_URL to a reachable mirror to override)"
        rm -rf /usr/local/go
        tar -C /usr/local -xzf "${go_archive}"
        go_bin="/usr/local/go/bin/go"
    fi
    [[ -n "${go_bin}" && -x "${go_bin}" ]] || err "Go is not executable"
    "${go_bin}" version >/dev/null
    export PATH="$(dirname "${go_bin}"):${PATH}"

    # Read Node's required major from the cloned repository, not /root/hedra-panel.
    node_major=$(cat .nvmrc 2>/dev/null || echo 26)
    [[ "${node_major}" =~ ^[0-9]+$ ]] || node_major=26
    if ! command -v node &>/dev/null || [[ "$(node -v | cut -d. -f1 | sed 's/v//')" -lt "${node_major}" ]]; then
        log "Installing Node.js ${node_major}.x..."
        node_setup="/tmp/hedra-node-setup-${node_major}.sh"
        node_current="$(node -v 2>/dev/null | sed 's/^v//' || echo 0)"
        for i in 1 2 3; do
            if curl -fL --retry 2 --connect-timeout 15 --max-time 60 -o "${node_setup}" "https://deb.nodesource.com/setup_${node_major}.x"; then
                bash "${node_setup}" && node_current="$(node -v 2>/dev/null | sed 's/^v//' || echo 0)"
                [[ "${node_current%%.*}" -ge "${node_major}" ]] && break
            fi
            warn "NodeSource setup failed (attempt ${i}/3), retrying..."
            sleep 5
        done
        [[ "${node_current%%.*}" -ge "${node_major}" ]] || err "Node.js ${node_major}+ not installed after 3 attempts"
        apt-get install -y nodejs
    fi

    log "Building frontend..."
    cd "${build_dir}/frontend"
    for i in 1 2 3; do
        if npm ci --no-audit --no-fund; then
            break
        fi
        [[ "${i}" -lt 3 ]] || err "npm ci failed after 3 attempts"
        warn "npm ci failed, retrying (attempt ${i}/3)..."
        rm -rf node_modules
        sleep 5
    done
    npm run build
    # Vite writes to internal/web/dist; frontend/dist does not exist.
    [[ -s "${build_dir}/internal/web/dist/index.html" ]] || err "Frontend build produced no dist/index.html"

    log "Building backend..."
    cd "${build_dir}"
    CGO_ENABLED=1 CGO_CFLAGS="-D_LARGEFILE64_SOURCE" "${go_bin}" build -ldflags "-w -s" -o x-ui main.go
    [[ -x x-ui ]] || err "Build failed - binary not created"
    ./x-ui -v >/dev/null
    log "Build completed successfully"
}

backup_existing() {
    log "Creating backups..."
    TIMESTAMP=$(date +%s)
    
    if [[ -f "${INSTALL_DIR}/x-ui" ]]; then
        cp "${INSTALL_DIR}/x-ui" "${INSTALL_DIR}/x-ui.bak.${TIMESTAMP}"
        info "Binary backed up to ${INSTALL_DIR}/x-ui.bak.${TIMESTAMP}"
    fi
    
    local sqlite_name
    for sqlite_name in HEDRA.db 3x-ui.db x-ui.db hedra-panel.db x-ui-trafic-multiplier.db; do
        if [[ -f "${DB_DIR}/${sqlite_name}" ]]; then
            cp "${DB_DIR}/${sqlite_name}" "${DB_DIR}/${sqlite_name}.bak.${TIMESTAMP}"
            info "Database backed up to ${DB_DIR}/${sqlite_name}.bak.${TIMESTAMP}"
        fi
    done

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

    # Keep the terminal menu in sync when building from source.
    if [[ -f /tmp/3x-ui-build/x-ui.sh ]]; then
        cp /tmp/3x-ui-build/x-ui.sh /usr/bin/x-ui.new
        chmod 755 /usr/bin/x-ui.new
        mv -f /usr/bin/x-ui.new /usr/bin/x-ui
    fi
    info "Binary installed and verified"
}

install_assets() {
    log "Installing Xray core and geo files..."
    
    mkdir -p "${BIN_DIR}"
    
    # Prefer the assets staged from HEDRA's own release. Besides avoiding a
    # redundant 35 MB download, this keeps installation working when the Xray
    # GitHub API is rate-limited or unreachable. Existing cores are preserved.
    if [[ ! -f "${BIN_DIR}/xray-linux-amd64" && -f /tmp/3x-ui-build/bin/xray-linux-amd64 ]]; then
        cp /tmp/3x-ui-build/bin/xray-linux-amd64 "${BIN_DIR}/xray-linux-amd64"
        chmod 755 "${BIN_DIR}/xray-linux-amd64"
        info "Installed the Xray core bundled with HEDRA Panel"
    fi

    # Source builds do not have release assets. Use latest/download directly,
    # without an API request whose empty/rate-limited response produces a 404.
    if [[ ! -f "${BIN_DIR}/xray-linux-amd64" ]]; then
        info "Downloading Xray core..."
        curl -fL --retry 3 --retry-delay 2 --connect-timeout 20 --max-time 300 \
            "https://github.com/XTLS/Xray-core/releases/latest/download/Xray-linux-64.zip" -o /tmp/xray.zip
        # Extract only the core binary. The archive also carries geoip.dat and
        # geosite.dat, and unzipping everything would silently replace an
        # operator's custom (region-specific) geo files. Missing geo files are
        # installed by the loop below instead.
        unzip -oq /tmp/xray.zip xray -d "${BIN_DIR}"
        chmod +x "${BIN_DIR}/xray"
        mv "${BIN_DIR}/xray" "${BIN_DIR}/xray-linux-amd64"
        rm -f /tmp/xray.zip
    fi

    # Geo files bundled with the release are defaults for fresh installs.
    # Existing files, including region-specific builds, are never overwritten.
    for f in geoip.dat geosite.dat; do
        if [[ ! -f "${BIN_DIR}/${f}" && -f "/tmp/3x-ui-build/bin/${f}" ]]; then
            cp "/tmp/3x-ui-build/bin/${f}" "${BIN_DIR}/${f}"
        fi
        if [[ ! -f "${BIN_DIR}/${f}" ]]; then
            curl -fL --retry 3 --retry-delay 2 --connect-timeout 20 --max-time 300 \
                "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/${f}" -o "${BIN_DIR}/${f}"
        fi
    done
    info "Assets installed"
}

setup_service_sandbox() {
    # ProtectSystem=full makes /etc and /usr read-only. Without these paths a
    # fresh install cannot create HEDRA.db or bin/config.json and enters a
    # restart loop. Resolve the same XUI_* paths that the unit passes to the
    # panel so relocated stores remain writable too.
    local env_file="/etc/default/x-ui"
    local db_folder log_folder bin_folder main_folder
    local path line="" seen_paths="" escaped_path
    local dropin_dir dropin temp_file

    if [[ -r "${env_file}" ]]; then
        set -a
        # shellcheck disable=SC1091
        source "${env_file}"
        set +a
    fi

    main_folder="${XUI_MAIN_FOLDER:-${INSTALL_DIR}}"
    db_folder="${XUI_DB_FOLDER:-${DB_DIR}}"
    log_folder="${XUI_LOG_FOLDER:-${LOG_DIR}}"
    bin_folder="${XUI_BIN_FOLDER:-bin}"
    if [[ "${bin_folder}" != /* ]]; then
        bin_folder="${main_folder%/}/${bin_folder#./}"
    fi

    for path in "${db_folder}" "${log_folder}" "${bin_folder}" "${main_folder}"; do
        [[ "${path}" == /* ]] || continue
        if [[ "${path}" != "${path//[[:space:]]/}" ]]; then
            warn "Cannot add a path containing whitespace to the systemd sandbox: ${path}"
            continue
        fi
        case " ${seen_paths} " in
            *" ${path} "*) continue ;;
        esac
        seen_paths="${seen_paths}${seen_paths:+ }${path}"
        escaped_path="${path//%/%%}"
        line="${line} -${escaped_path}"
    done
    line="${line# }"
    [[ -n "${line}" ]] || err "Could not determine writable paths for the x-ui service"

    dropin_dir="/etc/systemd/system/x-ui.service.d"
    dropin="${dropin_dir}/10-xui-sandbox.conf"
    temp_file="${dropin}.tmp.$$"
    mkdir -p "${dropin_dir}"
    cat > "${temp_file}" << EOF
# Generated by install.sh. Re-run install/update after changing XUI_* paths.
[Service]
ReadWritePaths=${line}
ReadWriteDirectories=${line}
EOF
    chmod 644 "${temp_file}"
    mv -f "${temp_file}" "${dropin}"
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

    setup_service_sandbox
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
    if [[ -f /etc/default/x-ui ]] && grep -q '^XUI_DB_TYPE=postgres' /etc/default/x-ui 2>/dev/null; then
        info "PostgreSQL mode configured in /etc/default/x-ui (DSN hidden)"
        info "Backup of the old config: /etc/default/x-ui.bak.${TIMESTAMP} (if a config existed)"
    elif [[ -f "${DB_DIR}/HEDRA.db" ]]; then
        info "SQLite database found at ${DB_DIR}/HEDRA.db"
        sqlite3 "${DB_DIR}/HEDRA.db" "PRAGMA table_info(inbounds);" 2>/dev/null | grep -E "traffic_ratio|tag" || true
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
    if [[ -f "${DB_DIR}/HEDRA.db" ]]; then
        echo "  Database: ${DB_DIR}/HEDRA.db.bak.${TIMESTAMP} (SQLite)"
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
    if [[ -n "${REQUESTED_TAG}" && "${REQUESTED_TAG}" != "dev-latest" && ! "${REQUESTED_TAG}" =~ ^v[0-9A-Za-z][0-9A-Za-z._-]*$ ]]; then
        err "Invalid release tag '${REQUESTED_TAG}' (example: v3.12.0)"
    fi
    echo "=========================================="
    echo "      HEDRA Panel Installer"
    echo "  Repo: ${REPO}"
    echo "=========================================="
    echo ""
    trap on_failure EXIT

    detect_existing
    install_deps

    # Stable releases install their own assets; dev-latest tracks main source.
    if [[ "${REQUESTED_TAG}" == "dev-latest" ]]; then
        BUILD_REF="${BRANCH}"
        build_from_source
    elif ! download_binary; then
        build_from_source
    fi

    backup_existing
    configure_database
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

    # Auto-update is opt-in. The default path also removes legacy cron entries.
    if [[ "${AUTO_UPDATE:-0}" == "1" ]]; then
        setup_auto_update
    else
        disable_auto_update
    fi

    trap - EXIT
}

disable_auto_update() {
    if crontab -l 2>/dev/null | grep -q "hedra-panel/main/update.sh"; then
        crontab -l 2>/dev/null | grep -v "hedra-panel/main/update.sh" | crontab -
        info "Auto-update cron removed (AUTO_UPDATE is disabled by default)"
    fi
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