#!/bin/bash
# Reverses setup.sh/server --setup: stops and removes the running
# service (systemd unit or Docker container+compose), removes swcp and
# the cloudflared service setup.sh's tunnel step installed.
# Destructive extras are opt-in and separate from the base teardown:
# --purge-data wipes the data directory (every user's blobs/indexes),
# --remove-user deletes the admin sudo user setup-ssh.sh created.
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

readonly UNIT_PATH="/etc/systemd/system/wcp-server.service"
readonly SWCP_PATH="/usr/local/bin/swcp"
readonly DEFAULT_DATA_DIR="/var/lib/wcp"
readonly TUNNEL_CONFIG="/etc/cloudflared/config.yml"
readonly TUNNEL_MARK="# Written by wcp's setup.sh"

MODE=""
ADMIN_USER=""
DATA_DIR="$DEFAULT_DATA_DIR"
CONTAINER="wcp"
PURGE_DATA=""
REMOVE_USER=""


# Usage

usage() {
    cat << 'USAGE'
Usage: sudo bash teardown.sh --mode bare|docker [options]

Required:
  --mode MODE          bare or docker — which setup.sh mode to tear down

Optional:
  --data-dir DIR       Bare metal data directory (default: /var/lib/wcp)
  --container NAME     Docker mode: container name (default: wcp)
  --purge-data         Also delete the data directory (every user's
                       blobs/indexes — irreversible)
  --user NAME          Admin sudo user setup-ssh.sh created, for --remove-user
  --remove-user        Also delete --user and its home directory
                       (irreversible)
  -h, --help           Show this help and exit
USAGE
}


# Steps

step_stop_bare() {
    local enabled active
    enabled="$(systemctl is-enabled wcp-server 2> /dev/null || true)"
    active="$(systemctl is-active wcp-server 2> /dev/null || true)"
    if [ -n "$enabled" ] || [ "$active" = "active" ]; then
        systemctl disable --now wcp-server
        print_info "stopped and disabled wcp-server.service"
    fi
    rm -f "$UNIT_PATH"
    systemctl daemon-reload
}

step_stop_docker() {
    local down=(down)
    if [ -n "$PURGE_DATA" ]; then
        down+=(-v)
    fi
    if [ -f "$SCRIPT_DIR/docker-compose.yml" ]; then
        # A host data folder, when setup mounted one instead of a volume
        local host_dir
        host_dir="$(sed -n 's#^ *- \(/[^:]*\):/data$#\1#p' "$SCRIPT_DIR/docker-compose.yml")"
        docker compose -f "$SCRIPT_DIR/docker-compose.yml" "${down[@]}"
        print_info "stopped and removed the $CONTAINER container"
        if [ -n "$PURGE_DATA" ] && [ -n "$host_dir" ]; then
            rm -rf "$host_dir"
            print_info "removed the data folder $host_dir"
        fi
    elif docker inspect "$CONTAINER" &> /dev/null; then
        docker rm -f "$CONTAINER"
        print_info "removed container $CONTAINER"
    fi
}

step_remove_swcp() {
    rm -f "$SWCP_PATH"
    print_info "removed $SWCP_PATH"
}

step_purge_data() {
    if [ -z "$PURGE_DATA" ]; then
        return
    fi
    if [ "$MODE" = "docker" ]; then
        # compose down -v already removed it under its project-prefixed name
        docker volume rm wcp-data 2> /dev/null || true
        print_info "removed the wcp-data Docker volume"
    else
        # DynamicUser keeps the data in /var/lib/private behind a symlink
        rm -rf "$(readlink -f "$DATA_DIR")" "$DATA_DIR"
        print_info "deleted $DATA_DIR"
    fi
}

# step_remove_tunnel stops the cloudflared that setup.sh's tunnel step set
# up. A cloudflared configured some other way is left running. The tunnel
# and its DNS record stay in the Cloudflare account, so a rebuilt box
# can take them back; it prints how to delete them.
step_remove_tunnel() {
    if [ ! -f "$TUNNEL_CONFIG" ] || ! grep -qF "$TUNNEL_MARK" "$TUNNEL_CONFIG"; then
        return
    fi
    local host
    host="$(sed -n 's/^ *- hostname: *//p' "$TUNNEL_CONFIG" | head -1)"
    cloudflared service uninstall 2> /dev/null || systemctl disable --now cloudflared
    rm -f "$TUNNEL_CONFIG"
    print_info "stopped cloudflared and removed $TUNNEL_CONFIG"
    print_info "to delete the tunnel too:"
    print_info "  sudo cloudflared tunnel delete wcp-$(hostname -s)"
    print_info "and remove the DNS record for $host in the Cloudflare dashboard"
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
        --mode) MODE="$2"; shift 2 ;;
        --data-dir) DATA_DIR="$2"; shift 2 ;;
        --container) CONTAINER="$2"; shift 2 ;;
        --purge-data) PURGE_DATA="1"; shift ;;
        --user) ADMIN_USER="$2"; shift 2 ;;
        --remove-user) REMOVE_USER="1"; shift ;;
        -h|--help) usage; exit 0 ;;
        *) print_error "unknown flag: $1"; usage; exit 1 ;;
    esac
done

require_root || { usage; exit 1; }

if [ "$MODE" != "bare" ] && [ "$MODE" != "docker" ]; then
    print_error "--mode must be bare or docker"
    usage
    exit 1
fi


# Run

if [ "$MODE" = "bare" ]; then
    step_stop_bare
else
    step_stop_docker
fi
step_remove_swcp
step_remove_tunnel
step_purge_data
step_remove_user

print_info "done."
