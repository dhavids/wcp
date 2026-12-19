#!/bin/bash
# Run second (after setup-ssh.sh), as the admin user it created: installs
# whatever the chosen deployment style needs (Docker, Tailscale), then
# fetches the wcp-server release binary if none is present, then runs
# its own --setup to generate the systemd unit / Docker files.
# WCP_VERSION pins the release (default: latest). User creation and SSH
# hardening are setup-ssh.sh's job, not this script's -- see --help there.
set -euo pipefail

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly REPO="dhavids/wcp"
source "$SCRIPT_DIR/utils/sh/print.sh"
source "$SCRIPT_DIR/utils/sh/guard.sh"

MODE=""
NETWORK=""
HOST_IP=""
ADDR=""
CONTAINER=""
DATA_DIR=""
BUILD=""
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
  --build              Docker mode: build the image from source instead of
                       pulling the release image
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
  fetch-server  Download the wcp-server release binary unless one is present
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

step_fetch_server() {
    if [ -x "$SCRIPT_DIR/wcp-server" ] || command -v wcp-server &> /dev/null; then
        print_info "wcp-server binary already present, not downloading"
        return
    fi
    local arch tag target base workdir expected
    case "$(uname -m)" in
        x86_64) arch="amd64" ;;
        aarch64|arm64) arch="arm64" ;;
        *) print_error "no wcp-server release for $(uname -m)"; exit 1 ;;
    esac
    tag="${WCP_VERSION:-}"
    if [ -z "$tag" ]; then
        # /releases/latest redirects to /releases/tag/<tag>
        target="$(curl -fsSI -o /dev/null -w '%{redirect_url}' \
            "https://github.com/$REPO/releases/latest")"
        tag="${target##*/releases/tag/}"
        if [ "$tag" = "$target" ] || [ -z "$tag" ]; then
            print_error "no published release found for $REPO"
            exit 1
        fi
    fi

    local asset="wcp-server_linux_$arch"
    base="https://github.com/$REPO/releases/download/$tag"
    workdir="$(mktemp -d)"
    print_info "downloading $asset @ $tag"
    curl -fsSL -o "$workdir/$asset" "$base/$asset"
    curl -fsSL -o "$workdir/checksums.txt" "$base/checksums.txt"
    expected="$(grep " $asset\$" "$workdir/checksums.txt" | cut -d' ' -f1)"
    if [ -z "$expected" ] ||
        [ "$(sha256sum "$workdir/$asset" | cut -d' ' -f1)" != "$expected" ]; then
        print_error "checksum mismatch for $asset"
        rm -rf "$workdir"
        exit 1
    fi
    install -m 755 "$workdir/$asset" "$SCRIPT_DIR/wcp-server"
    rm -rf "$workdir"
    print_info "installed $SCRIPT_DIR/wcp-server ($tag)"
}

step_generate() {
    local server_bin="$SCRIPT_DIR/wcp-server"
    if [ ! -f "$server_bin" ] || [ ! -x "$server_bin" ]; then
        if command -v wcp-server &> /dev/null; then
            server_bin="wcp-server"
        else
            print_error "no server binary found -- run the fetch-server step, or:"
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
    [ -n "$BUILD" ] && args+=(-build)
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
        --build) BUILD="1"; shift ;;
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

should_run "install-req"  && step_install_req
should_run "fetch-server" && step_fetch_server
should_run "generate"     && step_generate

print_info "done. See the printed next steps above to bring the server up."
