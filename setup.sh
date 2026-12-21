#!/bin/bash
# Run second (after setup-ssh.sh), as the admin user it created: installs
# whatever the chosen deployment style needs (Docker, Tailscale), then
# fetches the wcp-server release binary if none is present, runs its own
# --setup to generate the systemd unit / Docker files, starts the server,
# and checks that it answers; with --public-host it also publishes wcp
# through a Cloudflare Tunnel. WCP_VERSION pins the release (default:
# latest; --beta for the newest beta). User creation and SSH hardening
# are setup-ssh.sh's job, not this script's -- see --help there.
set -euo pipefail

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly REPO="dhavids/wcp"
readonly SERVER_REPO_URL="https://github.com/dhavids/server.git"
# Where setup clones the server repo when the admin has no checkout
readonly SERVER_REPO_HOME="/opt/wcp/server"
source "$SCRIPT_DIR/utils/sh/print.sh"
source "$SCRIPT_DIR/utils/sh/guard.sh"

MODE=""
NETWORK=""
ADDR=""
CONTAINER=""
DATA_DIR=""
BUILD=""
TAILNET_PORT=""
PUBLIC_HOST=""
SERVER_REPO=""
CF_TOKEN=""
OVERWRITE_DNS=""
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
  --network STYLE      tailscale or domain (passed to server
                       --setup, see its --help for what each needs)
  --addr ADDR          Listen address override (passed to server --setup)
  --container NAME     Docker mode: container name
  --data-dir DIR       Bare metal mode: data directory
  --beta               Use the newest beta release (a test build)
  --build              Docker mode: build the image from source instead of
                       pulling the release image
  --tailnet-port PORT  Also serve wcp to the tailnet over HTTPS on PORT
                       with Tailscale Serve, e.g. when it listens on
                       127.0.0.1 behind a tunnel
  --public-host HOST   Publish wcp at https://HOST through a Cloudflare
                       Tunnel (the tunnel step) and check it answers
  --server-repo DIR    The server repo checkout the tunnel step uses
                       (default: ~/server, else a clone in /opt/wcp/server)
  --overwrite-dns      Point --public-host at this box's tunnel even if
                       its DNS record routes somewhere else today
  --cloudflare-token T Use a tunnel made in the Cloudflare dashboard
                       instead of the server repo; T is its token, or -
                       to paste it at a prompt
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
  up            Start the server from the files generate wrote
  serve         Tailscale Serve on --tailnet-port (skipped without it)
  tunnel        Publish --public-host through a Cloudflare Tunnel (skipped
                without it)
  routes        Tell the server its public and tailnet addresses, so
                devices can pick the tailnet one when they are on it
  verify        Check the server answers locally, on the tailnet and at
                --public-host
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
    if [ "$tag" = "beta" ]; then
        # GitHub lists releases newest first, betas (pre-releases) included
        tag="$(curl -fsSL "https://api.github.com/repos/$REPO/releases?per_page=1" |
            sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -1)"
    fi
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
    [ -n "$ADDR" ] && args+=(-addr "$ADDR")
    [ -n "$CONTAINER" ] && args+=(-container "$CONTAINER")
    [ -n "$DATA_DIR" ] && args+=(-data-dir "$DATA_DIR")
    [ -n "$BUILD" ] && args+=(-build)
    "$server_bin" "${args[@]}"
}

step_up() {
    if [ "$MODE" = "docker" ]; then
        local build=()
        [ -f Dockerfile ] && build=(--build)
        docker compose up -d "${build[@]}"
        print_info "docker: wcp started"
        return
    fi
    cp wcp-server.service /etc/systemd/system/
    systemctl daemon-reload
    systemctl enable --now wcp-server
    print_info "systemd: wcp-server enabled and started"
}

step_serve() {
    if [ -z "$TAILNET_PORT" ]; then
        print_info "serve: no --tailnet-port, skipping"
        return
    fi
    tailscale serve --bg --https="$TAILNET_PORT" "http://$(local_addr)"
    print_info "serve: https://$(tailnet_name):$TAILNET_PORT -> $(local_addr)"
}

step_tunnel() {
    if [ -z "$PUBLIC_HOST" ]; then
        print_info "tunnel: no --public-host, skipping"
        return
    fi
    if [ -n "$CF_TOKEN" ]; then
        tunnel_with_token
    else
        tunnel_with_server_repo
    fi
}

step_routes() {
    local args=()
    [ -n "$PUBLIC_HOST" ] && args+=(-public "https://$PUBLIC_HOST")
    [ -n "$TAILNET_PORT" ] && args+=(-tailnet "https://$(tailnet_name):$TAILNET_PORT")
    if [ "${#args[@]}" -eq 0 ]; then
        print_info "routes: no --public-host or --tailnet-port, skipping"
        return
    fi
    if [ "$MODE" = "docker" ]; then
        local name
        name="$(sed -n 's/^ *container_name: *//p' docker-compose.yml | head -1)"
        docker exec "${name:-wcp}" /wcp-server --set-routes -data-dir /data "${args[@]}" ||
            print_warn "routes: the server image is too old to record routes"
        return
    fi
    # The unit's ExecStart names the binary and data folder the service uses
    local unit_exec server_bin dir
    unit_exec="$(sed -n 's/^ExecStart=//p' wcp-server.service | head -1)"
    server_bin="${unit_exec%% *}"
    dir="$(sed -n 's/.*-data-dir \([^ ]*\).*/\1/p' <<< "$unit_exec")"
    dir="${dir:-/var/lib/wcp}"
    "$server_bin" --set-routes -data-dir "$dir" "${args[@]}"
    # The service reads routes.json as whoever owns its data folder
    chown --reference="$dir" "$dir/routes.json"
}

step_verify() {
    local url code
    url="http://$(local_addr)/"
    for _ in $(seq 1 10); do
        code="$(curl -s -o /dev/null -w '%{http_code}' "$url" || true)"
        [ "$code" = "200" ] && break
        sleep 1
    done
    if [ "$code" != "200" ]; then
        print_error "verify: no answer at $url (last code: ${code:-none})"
        exit 1
    fi
    print_info "verify: $url answers"
    [ -n "$TAILNET_PORT" ] && check_url "https://$(tailnet_name):$TAILNET_PORT/"
    # A new tunnel hostname can take a moment to resolve, and a local
    # resolver may still hold the "not found" from before it existed
    [ -n "$PUBLIC_HOST" ] && check_url "https://$PUBLIC_HOST/" 12 \
        --doh-url https://1.1.1.1/dns-query
    return 0
}


# Helpers

# local_addr is where the generated files tell wcp to listen, with an
# empty host meaning this machine.
local_addr() {
    local addr
    addr="$(grep -ho -- '-addr[", ]*[^" ]*' docker-compose.yml wcp-server.service \
        2>/dev/null | head -1 | sed 's/^-addr[", ]*//')"
    [ "${addr:0:1}" = ":" ] && addr="127.0.0.1$addr"
    echo "${addr:-127.0.0.1:8081}"
}

tailnet_name() {
    tailscale status --json | sed -n 's/.*"DNSName": *"\([^"]*\)\.".*/\1/p' | head -1
}

# tunnel_with_server_repo adds wcp's hostname to this box's own tunnel,
# run by the server repo's cloudflared scripts. Any other wcp hostname
# on the box is dropped, since a box runs one wcp.
tunnel_with_server_repo() {
    local repo name fragment
    repo="$(server_repo)"
    name="${PUBLIC_HOST%%.*}"
    fragment="$repo/wcp/cloudflared.ingress.$name.yml"
    find "$repo/wcp" -maxdepth 1 -name 'cloudflared.ingress*.yml' \
        ! -path "$fragment" -print -delete |
        sed 's/^/[INFO] tunnel: removed /'
    printf '  - hostname: %s\n    service: http://%s\n' \
        "$PUBLIC_HOST" "$(local_addr)" > "$fragment"
    chown --reference="$repo" "$fragment"
    print_info "tunnel: $PUBLIC_HOST -> http://$(local_addr)"

    if [ -f "$repo/cloudflared/.env" ]; then
        bash "$repo/cloudflared/reconfigure.sh"
    else
        bash "$repo/cloudflared/start.sh" -t "$(hostname -s)" -s wcp
    fi
    local tunnel
    tunnel="$(sed -n 's/^CF_TUNNEL_NAME="\{0,1\}\([^"]*\)"\{0,1\}$/\1/p' \
        "$repo/cloudflared/.env")"
    local route=(cloudflared tunnel route dns)
    [ -n "$OVERWRITE_DNS" ] && route+=(--overwrite-dns)
    if "${route[@]}" "$tunnel" "$PUBLIC_HOST" 2>&1 |
        sed 's/^/[INFO] tunnel: /'; then
        return
    fi
    print_warn "tunnel: could not add the DNS record; if $PUBLIC_HOST already"
    print_warn "points elsewhere, rerun with --overwrite-dns"
}

# server_repo prints the server repo checkout to use, updating it, or
# cloning one into SERVER_REPO_HOME when the admin has none.
server_repo() {
    local owner="${SUDO_USER:-root}" home repo
    home="$(getent passwd "$owner" | cut -d: -f6)"
    repo="$SERVER_REPO"
    if [ -z "$repo" ]; then
        for repo in "$home/server" "$SERVER_REPO_HOME" ""; do
            [ -f "$repo/cloudflared/lib.sh" ] && break
        done
    fi
    if [ -z "$repo" ]; then
        if ! command -v git &> /dev/null; then
            print_error "tunnel: git is needed to fetch the server repo; or use"
            print_error "--cloudflare-token with a tunnel made in the dashboard"
            exit 1
        fi
        print_info "tunnel: cloning the server repo into $SERVER_REPO_HOME" >&2
        mkdir -p "$(dirname "$SERVER_REPO_HOME")"
        git clone -q "$SERVER_REPO_URL" "$SERVER_REPO_HOME" >&2
        echo "$SERVER_REPO_HOME"
        return
    fi
    if [ ! -f "$repo/cloudflared/lib.sh" ]; then
        print_error "tunnel: $repo is not a server repo checkout" >&2
        exit 1
    fi
    local repo_owner
    repo_owner="$(stat -c %U "$repo")"
    if sudo -u "$repo_owner" git -C "$repo" pull -q --ff-only >&2; then
        print_info "tunnel: updated the server repo in $repo" >&2
    else
        print_warn "tunnel: could not update $repo; using it as it is" >&2
    fi
    echo "$repo"
}

# tunnel_with_token runs cloudflared for a tunnel made in the Cloudflare
# dashboard, which keeps its hostnames there too.
tunnel_with_token() {
    if [ "$CF_TOKEN" = "-" ]; then
        read -rsp "Paste the tunnel token: " CF_TOKEN
        echo
    fi
    if [ -f /etc/systemd/system/cloudflared.service ]; then
        print_error "tunnel: this box already runs a cloudflared service; add"
        print_error "$PUBLIC_HOST to that tunnel instead (or drop --cloudflare-token)"
        exit 1
    fi
    if ! command -v cloudflared &> /dev/null; then
        install_cloudflared
    fi
    cloudflared service install "$CF_TOKEN"
    systemctl enable --now cloudflared
    print_info "tunnel: cloudflared is running with your tunnel's token"
    print_info "tunnel: in the dashboard, give the tunnel the public hostname"
    print_info "        $PUBLIC_HOST with the service http://$(local_addr)"
}

install_cloudflared() {
    local arch deb
    case "$(uname -m)" in
        x86_64) arch="amd64" ;;
        aarch64|arm64) arch="arm64" ;;
        *) print_error "no cloudflared package for $(uname -m)"; exit 1 ;;
    esac
    deb="$(mktemp --suffix=.deb)"
    print_info "tunnel: installing cloudflared"
    local base="https://github.com/cloudflare/cloudflared/releases/latest/download"
    curl -fsSL -o "$deb" "$base/cloudflared-linux-$arch.deb"
    dpkg -i "$deb" > /dev/null
    rm -f "$deb"
}

# check_url reports whether $1 answers, trying up to $2 times 5s apart;
# any further arguments go to curl.
check_url() {
    local url="$1" tries="${2:-1}" code
    shift; shift || true
    for _ in $(seq 1 "$tries"); do
        code="$(curl -s -o /dev/null -w '%{http_code}' "$@" "$url" || true)"
        [ "$code" = "200" ] && break
        sleep 5
    done
    if [ "$code" = "200" ]; then
        print_info "verify: $url answers"
    else
        print_warn "verify: $url gave ${code:-no answer}"
    fi
}


# Flag parsing

while [ $# -gt 0 ]; do
    case "$1" in
        --mode) MODE="$2"; shift 2 ;;
        --network) NETWORK="$2"; shift 2 ;;
        --addr) ADDR="$2"; shift 2 ;;
        --container) CONTAINER="$2"; shift 2 ;;
        --data-dir) DATA_DIR="$2"; shift 2 ;;
        --build) BUILD="1"; shift ;;
        --beta) export WCP_VERSION="beta"; shift ;;
        --tailnet-port) TAILNET_PORT="$2"; shift 2 ;;
        --public-host) PUBLIC_HOST="$2"; shift 2 ;;
        --server-repo) SERVER_REPO="$2"; shift 2 ;;
        --cloudflare-token) CF_TOKEN="$2"; shift 2 ;;
        --overwrite-dns) OVERWRITE_DNS="1"; shift ;;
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
should_run "up"           && step_up
should_run "serve"        && step_serve
should_run "tunnel"       && step_tunnel
should_run "routes"       && step_routes
should_run "verify"       && step_verify

print_info "done. Add users with the wcp client, as printed above."
