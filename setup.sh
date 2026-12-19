#!/bin/bash
# Run second (after setup-ssh.sh), as the admin user it created: installs
# whatever the chosen deployment style needs (Docker, Tailscale), then
# runs the server binary's own --setup to generate the systemd unit /
# Docker files. User creation and SSH hardening are setup-ssh.sh's job,
# not this script's -- see --help there.
set -euo pipefail

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/utils/sh/print.sh"
source "$SCRIPT_DIR/utils/sh/guard.sh"

MODE=""
NETWORK=""
HOST_IP=""
ADDR=""
CONTAINER=""
DATA_DIR=""
ONLY=""
SKIP=""
START=""


# Usage

usage() {
    cat << 'USAGE'
Usage: sudo bash setup.sh --mode bare|docker [options]

Required:
  --mode MODE          bare or docker (passed through to server --setup)

Optional:
  --network STYLE      tailscale, direct, or domain (passed to server
                       --setup, see its --help for what each needs)
  --host-ip IP         network direct: this box's public IP
  --addr ADDR          Listen address override (passed to server --setup)
  --container NAME     Docker mode: container name
  --data-dir DIR       Bare metal mode: data directory
  --only STEPS         Run only these comma-separated steps
  --skip STEPS         Run all steps except these comma-separated ones
  --start STEP         Resume from this step onward
  --list-steps         Print available steps and exit
  -h, --help           Show this help and exit
USAGE
}

list_steps() {
    cat << 'STEPS'
Steps (run in this order by default):
  install-req   Install whatever --mode/--network need (docker, tailscale)
  generate      Run server --setup to write the systemd/Docker files
STEPS
}


# Step dispatch

should_run() {
    local step="$1"
    if [ -n "$ONLY" ]; then
        case ",$ONLY," in *",$step,"*) return 0 ;; *) return 1 ;; esac
    fi
    if [ -n "$START" ]; then
        if [ "$step" = "$START" ]; then STARTED="1"; fi
        [ "${STARTED:-}" = "1" ] && return 0 || return 1
    fi
    if [ -n "$SKIP" ]; then
        case ",$SKIP," in *",$step,"*) return 1 ;; *) return 0 ;; esac
    fi
    return 0
}


# Steps

step_install_req() {
    local reqs=()
    [ "$MODE" = "docker" ] && reqs+=(docker)
    [ "$NETWORK" = "tailscale" ] && reqs+=(tailscale)
    if [ "${#reqs[@]}" -eq 0 ]; then
        print_info "nothing extra to install for -mode $MODE -network ${NETWORK:-none}"
        return
    fi
    bash "$SCRIPT_DIR/utils/sh/install-req.sh" "${reqs[@]}"
}

step_generate() {
    local server_bin="$SCRIPT_DIR/wcp-server"
    if [ ! -f "$server_bin" ] || [ ! -x "$server_bin" ]; then
        if command -v wcp-server &> /dev/null; then
            server_bin="wcp-server"
        else
            print_error "no server binary found -- build it first:"
            print_error "  go build -o wcp-server ./server"
            exit 1
        fi
    fi

    local args=(--setup)
    [ -n "$MODE" ] && args+=(-mode "$MODE")
    [ -n "$NETWORK" ] && args+=(-network "$NETWORK")
    [ -n "$HOST_IP" ] && args+=(-host-ip "$HOST_IP")
    [ -n "$ADDR" ] && args+=(-addr "$ADDR")
    [ -n "$CONTAINER" ] && args+=(-container "$CONTAINER")
    [ -n "$DATA_DIR" ] && args+=(-data-dir "$DATA_DIR")
    "$server_bin" "${args[@]}"
}


# Flag parsing

while [ $# -gt 0 ]; do
    case "$1" in
        --mode) MODE="$2"; shift 2 ;;
        --network) NETWORK="$2"; shift 2 ;;
        --host-ip) HOST_IP="$2"; shift 2 ;;
        --addr) ADDR="$2"; shift 2 ;;
        --container) CONTAINER="$2"; shift 2 ;;
        --data-dir) DATA_DIR="$2"; shift 2 ;;
        --only) ONLY="$2"; shift 2 ;;
        --skip) SKIP="$2"; shift 2 ;;
        --start) START="$2"; shift 2 ;;
        --list-steps) list_steps; exit 0 ;;
        -h|--help) usage; exit 0 ;;
        *) print_error "unknown flag: $1"; usage; exit 1 ;;
    esac
done

require_root || { usage; exit 1; }

if [ -z "$MODE" ]; then
    print_error "--mode is required (bare or docker)"
    usage
    exit 1
fi


# Run

should_run "install-req" && step_install_req
should_run "generate"    && step_generate

print_info "done. See the printed next steps above to bring the server up."
