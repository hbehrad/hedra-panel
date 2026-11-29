#!/bin/bash
# Auto-update script for HEDRA Panel — pulls latest from GitHub and restarts.
# Usage: curl -sL https://raw.githubusercontent.com/hbehrad/hedra-panel/main/update.sh | bash
# Or run via cron: 0 */6 * * * root curl -sL https://raw.githubusercontent.com/hbehrad/hedra-panel/main/update.sh | bash >> /var/log/x-ui/update.log 2>&1

set -e

REPO="hbehrad/hedra-panel"
BRANCH="main"
INSTALL_DIR="/usr/local/x-ui"
LOG_FILE="/var/log/x-ui/auto-update.log"

log() { echo "[$(date '+%Y-%m-%d %H:%M:%S')] $1" | tee -a "$LOG_FILE" 2>/dev/null || echo "[$(date '+%Y-%m-%d %H:%M:%S')] $1"; }

mkdir -p /var/log/x-ui

# Get latest commit SHA from GitHub
REMOTE_SHA=$(curl -sL "https://api.github.com/repos/${REPO}/commits/${BRANCH}" | grep '"sha"' | head -1 | cut -d'"' -f4)
if [[ -z "$REMOTE_SHA" ]]; then
    log "ERROR: Could not fetch remote SHA, skipping update"
    exit 0
fi

# Get local installed SHA (stored by install.sh / update.sh)
LOCAL_SHA=""
if [[ -f "${INSTALL_DIR}/.commit-sha" ]]; then
    LOCAL_SHA=$(cat "${INSTALL_DIR}/.commit-sha")
fi

log "Remote SHA: ${REMOTE_SHA:0:8}  Local SHA: ${LOCAL_SHA:0:8:-none}"

if [[ "$REMOTE_SHA" == "$LOCAL_SHA" ]]; then
    log "Already up to date, nothing to do"
    exit 0
fi

log "New version available, updating from GitHub..."

# Download and run the installer (it handles backup, stop, install, start, rollback)
if curl -sL "https://raw.githubusercontent.com/${REPO}/${BRANCH}/install.sh" -o /tmp/hedra-install.sh && [[ -s /tmp/hedra-install.sh ]]; then
    log "Running installer..."
    bash /tmp/hedra-install.sh >> "$LOG_FILE" 2>&1
    # Store the SHA after successful install
    echo "$REMOTE_SHA" > "${INSTALL_DIR}/.commit-sha"
    log "Update complete! Now on ${REMOTE_SHA:0:8}"
else
    log "ERROR: Failed to download install.sh"
    exit 1
fi
