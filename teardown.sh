#!/bin/bash
# Reverses setup.sh: hands over to wcp rm server, which stops and removes
# the server (systemd unit or Docker container), the tailnet port and the
# cloudflared service setup's tunnel step installed. Destructive extras
# are opt-in and separate from the base teardown: --purge-data wipes the
# data directory (every user's blobs/indexes), --remove-user deletes the
# admin sudo user setup-ssh.sh created.
set -euo pipefail

# Piped from curl (curl ... | sudo bash -s -- ...) there is no checkout
# beside the script: fetch wcp's scripts into /opt/wcp, keeping what
# earlier runs generated there, and run this one from that folder with
# the terminal as its input.
if [ ! -f "$(dirname "${BASH_SOURCE[0]:-}")/utils/sh/print.sh" ]; then
    if [ "$EUID" -ne 0 ]; then
        echo "[ERROR] run it as root: curl -fsSL <url> | sudo bash -s -- <options>" >&2
        exit 1
    fi
    mkdir -p /opt/wcp
    curl -fsSL https://github.com/dhavids/wcp/archive/refs/heads/dev.tar.gz |
        tar -xz -C /opt/wcp --strip-components=1
    cd /opt/wcp
    if { true < /dev/tty; } 2> /dev/null; then
        exec bash ./teardown.sh "$@" < /dev/tty
    fi
    exec bash ./teardown.sh "$@"
fi

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/utils/sh/print.sh"
source "$SCRIPT_DIR/utils/sh/guard.sh"

ADMIN_USER=""
PURGE_DATA=""
REMOVE_USER=""


# Usage

usage() {
    cat << 'USAGE'
Usage: sudo bash teardown.sh [options]

Optional:
  --purge-data         Also delete the data directory (every user's
                       blobs/indexes - irreversible)
  --user NAME          Admin sudo user setup-ssh.sh created, for --remove-user
  --remove-user        Also delete --user and its home directory
                       (irreversible)
  -h, --help           Show this help and exit

--mode, --data-dir and --container are still taken, and not needed: wcp
finds the server setup installed.
USAGE
}


# Steps

step_remove_server() {
    local wcp="" home=""
    [ -n "${SUDO_USER:-}" ] && home="$(getent passwd "$SUDO_USER" | cut -d: -f6)"
    for wcp in "$SCRIPT_DIR/bin/wcp" "$home/.local/bin/wcp" \
        "$(command -v wcp || true)"; do
        [ -x "$wcp" ] && "$wcp" setup server --list-steps &> /dev/null && break
        wcp=""
    done
    if [ -z "$wcp" ]; then
        print_error "no wcp here new enough to remove the server; fetch one with:"
        print_error "  sudo bash $SCRIPT_DIR/setup.sh --only fetch-server"
        exit 1
    fi
    local args=(rm server)
    [ -n "$PURGE_DATA" ] && args+=(--purge-data)
    "$wcp" "${args[@]}"
}

step_remove_user() {
    if [ -z "$REMOVE_USER" ]; then
        return
    fi
    if [ -z "$ADMIN_USER" ]; then
        print_error "--remove-user needs --user"
        exit 1
    fi
    if id "$ADMIN_USER" &> /dev/null; then
        userdel -r "$ADMIN_USER" 2> /dev/null || userdel "$ADMIN_USER"
        print_info "removed user $ADMIN_USER"
    fi
    rm -f "/etc/sudoers.d/$ADMIN_USER"
}


# Flag parsing

while [ $# -gt 0 ]; do
    case "$1" in
        --mode|--data-dir|--container) shift 2 ;;
        --purge-data) PURGE_DATA="1"; shift ;;
        --user) ADMIN_USER="$2"; shift 2 ;;
        --remove-user) REMOVE_USER="1"; shift ;;
        -h|--help) usage; exit 0 ;;
        *) print_error "unknown flag: $1"; usage; exit 1 ;;
    esac
done

require_root || { usage; exit 1; }


# Run

step_remove_server
step_remove_user

print_info "done."
