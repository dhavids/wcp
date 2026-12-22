#!/bin/bash
# Run second (after setup-ssh.sh), as the admin user it created: installs
# whatever the chosen deployment style needs (Docker, Tailscale), then
# fetches the wcp-server release binary (again on a rerun if the release
# changed), runs its own --setup to generate the systemd unit / Docker
# files, starts the server, and checks that it answers; with
# --public-host it also publishes wcp through a Cloudflare Tunnel.
# WCP_VERSION pins the release (default: latest; --beta for the newest
# beta). User creation and SSH hardening are setup-ssh.sh's job, not
# this script's -- see --help there.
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
        exec bash ./setup.sh "$@" < /dev/tty
    fi
    exec bash ./setup.sh "$@"
fi

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly REPO="dhavids/wcp"
# TUNNEL_MARK heads the cloudflared config setup writes, so a rerun knows
# the file is its own to rewrite
readonly TUNNEL_MARK="# Written by wcp's setup.sh"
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
  --network STYLE      tailscale: listen on this box's tailnet IP (passed
                       to server --setup)
  --addr ADDR          Listen address override (passed to server --setup;
                       default :8081, or 127.0.0.1:8081 with --public-host,
                       so only the tunnel reaches it)
  --container NAME     Docker mode: container name
  --data-dir DIR       Bare metal mode: data directory
  --beta               Use the newest beta release (a test build)
  --build              Docker mode: build the image from source instead of
                       pulling the release image
  --tailnet-port PORT  Also serve wcp to the tailnet over HTTPS on PORT
                       with Tailscale Serve, or none to not. With
                       --public-host it is picked on its own: 443, else
                       8443, once this box is on a tailnet with HTTPS on
  --public-host HOST   Publish wcp at https://HOST through a Cloudflare
                       Tunnel (the tunnel step) and check it answers
  --overwrite-dns      Point --public-host at this box's tunnel even if
                       its DNS record routes somewhere else today
  --cloudflare-token T Use a tunnel made in the Cloudflare dashboard
                       instead of logging in; T is its token, or -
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
  fetch-server  Download the wcp-server release binary, again if it changed
  generate      Run server --setup to write the systemd/Docker files
  up            Start the server from the files generate wrote
  adopt         Offer to move the users of a server wcp serve runs on this
                box into this one
  serve         Tailscale Serve on --tailnet-port, picked on its own with
                --public-host (skipped without either)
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

# release_tag prints the release tag to install: WCP_VERSION, the newest
# beta for --beta, else the latest release; nothing when GitHub can't say.
release_tag() {
    local tag="${WCP_VERSION:-}" target
    if [ "$tag" = "beta" ]; then
        # GitHub lists releases newest first, betas (pre-releases) included
        tag="$(curl -fsSL "https://api.github.com/repos/$REPO/releases?per_page=1" |
            sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -1 || true)"
    elif [ -z "$tag" ]; then
        # /releases/latest redirects to /releases/tag/<tag>
        target="$(curl -fsSI -o /dev/null -w '%{redirect_url}' \
            "https://github.com/$REPO/releases/latest" || true)"
        tag="${target##*/releases/tag/}"
        [ "$tag" = "$target" ] && tag=""
    fi
    echo "$tag"
}

# step_fetch_server installs the wanted release's wcp-server beside this
# script, and on a rerun replaces it when that release changed. The tag
# it installed is kept in .wcp-server-tag; a binary without one in a git
# checkout is a local build, which it leaves alone.
step_fetch_server() {
    local bin="$SCRIPT_DIR/wcp-server" stamp="$SCRIPT_DIR/.wcp-server-tag"
    local have="" arch tag base workdir expected
    if [ ! -e "$bin" ] && command -v wcp-server &> /dev/null; then
        print_info "using $(command -v wcp-server), not downloading"
        return
    fi
    if [ -x "$bin" ]; then
        [ -f "$stamp" ] && have="$(cat "$stamp")"
        if [ -z "$have" ] && [ -d "$SCRIPT_DIR/.git" ]; then
            print_info "using the wcp-server built here, not downloading"
            return
        fi
    fi
    case "$(uname -m)" in
        x86_64) arch="amd64" ;;
        aarch64|arm64) arch="arm64" ;;
        *) print_error "no wcp-server release for $(uname -m)"; exit 1 ;;
    esac
    tag="$(release_tag)"
    if [ -z "$tag" ]; then
        if [ -x "$bin" ]; then
            print_warn "could not look up the release -- keeping the wcp-server here"
            return
        fi
        print_error "no published release found for $REPO"
        exit 1
    fi
    if [ "$have" = "$tag" ]; then
        print_info "wcp-server is already $tag"
        return
    fi

    local asset="wcp-server_linux_$arch"
    base="https://github.com/$REPO/releases/download/$tag"
    workdir="$(mktemp -d)"
    print_info "downloading $asset @ $tag"
    curl -fsSL -o "$workdir/$asset" "$base/$asset"
    curl -fsSL -o "$workdir/checksums.txt" "$base/checksums.txt"
    expected="$(grep " $asset\$" "$workdir/checksums.txt" | cut -d' ' -f1 || true)"
    if [ -z "$expected" ] ||
        [ "$(sha256sum "$workdir/$asset" | cut -d' ' -f1)" != "$expected" ]; then
        print_error "checksum mismatch for $asset"
        rm -rf "$workdir"
        exit 1
    fi
    # a new file renamed over the old one, since the running server holds it
    install -m 755 "$workdir/$asset" "$bin.new"
    mv -f "$bin.new" "$bin"
    echo "$tag" > "$stamp"
    rm -rf "$workdir"
    print_info "installed $bin ($tag${have:+, was $have})"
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
    local addr="$ADDR"
    # Behind a tunnel only cloudflared on this box needs to reach wcp
    if [ -z "$addr" ] && [ -z "$NETWORK" ] && [ -n "$PUBLIC_HOST" ]; then
        addr="127.0.0.1:8081"
    fi
    [ -n "$addr" ] && args+=(-addr "$addr")
    [ -n "$CONTAINER" ] && args+=(-container "$CONTAINER")
    [ -n "$DATA_DIR" ] && args+=(-data-dir "$DATA_DIR")
    [ -n "$BUILD" ] && args+=(-build)
    WCP_SETUP_SH=1 "$server_bin" "${args[@]}"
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
    systemctl enable wcp-server
    # restart, not start: a rerun changes the unit a running server ignores
    systemctl restart wcp-server
    print_info "systemd: wcp-server enabled and started"
}

# step_adopt moves the users and files of a server `wcp serve --install`
# runs on this box into the one setup runs, once the person says yes: two
# servers on one box would split users between two addresses.
step_adopt() {
    local unit owner src dir
    unit="$(ls /root/.config/systemd/user/wcp-serve.service \
        /home/*/.config/systemd/user/wcp-serve.service 2> /dev/null | head -1 ||
        true)"
    [ -z "$unit" ] && return 0
    owner="$(stat -c %U "$unit")"
    src="$(sed -n 's/^ExecStart=.*--data-dir \([^ ]*\).*/\1/p' "$unit" | tr -d '"')"
    if [ "$MODE" = "docker" ]; then
        print_warn "adopt: $owner runs a server with wcp serve (data in $src)"
        print_hint "adopt: its users stay there; wcp serve --uninstall stops it"
        return 0
    fi
    dir="$(unit_data_dir)"
    if [ -z "$src" ] || [ ! -d "$src" ] || [ "$src" = "$dir" ]; then
        return 0
    fi
    local users
    users="$(find "$src" -mindepth 1 -maxdepth 1 -type d -printf '%f ' | sed 's/ $//')"
    print_warn "adopt: $owner also runs a wcp server, from wcp serve --install"
    print_info "adopt: its data is in $src (users: ${users:-none})"
    local name
    for name in $users; do
        if [ -e "$dir/$name" ]; then
            print_error "adopt: this server already has a user $name; move by hand"
            return 0
        fi
    done
    local reply
    if ! { true < /dev/tty; } 2> /dev/null ||
        ! read -rp "Move its users and files to this server, and stop it? [Y/n] " \
        reply < /dev/tty; then
        print_hint "adopt: no answer; wcp serve --uninstall as $owner stops it"
        return 0
    fi
    case "$(tr '[:upper:]' '[:lower:]' <<< "$reply")" in
        ""|y|yes) ;;
        *) print_info "adopt: left as it is"; return 0 ;;
    esac
    # The user's systemd runs only while they are logged in or lingering
    systemctl --user --machine="$owner@" disable --now wcp-serve.service \
        2> /dev/null || pkill -u "$owner" -f 'wcp serve' || true
    rm -f "$(dirname "$unit")/default.target.wants/wcp-serve.service"
    systemctl stop wcp-server
    cp -a "$src/." "$dir/"
    rm -f "$dir/server.lock" "$dir/server.info"
    # The service's user owns its data folder; the copies are $owner's
    chown -R --reference="$dir/" "$dir/"
    systemctl start wcp-server
    rm -f "$unit"
    print_info "adopt: moved ${users:-nothing} to $dir; $src is left as a backup"
    ADOPTED="1"
}

step_serve() {
    resolve_tailnet_port
    if [ "$TAILNET_PORT" = "none" ]; then
        print_info "serve: no tailnet port, skipping"
        return
    fi
    tailscale serve --bg --https="$TAILNET_PORT" "http://$(local_addr)"
    print_info "serve: https://$(tailnet_name)$(port_suffix) -> $(local_addr)"
}

step_tunnel() {
    if [ -z "$PUBLIC_HOST" ]; then
        print_info "tunnel: no --public-host, skipping"
        return
    fi
    if [ -n "$CF_TOKEN" ]; then
        tunnel_with_token
    else
        tunnel_with_login
    fi
}

step_routes() {
    local args=()
    [ -n "$PUBLIC_HOST" ] && args+=(-public "https://$PUBLIC_HOST")
    resolve_tailnet_port
    [ "$TAILNET_PORT" != "none" ] &&
        args+=(-tailnet "https://$(tailnet_name)$(port_suffix)")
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
    # The unit's ExecStart names the binary the service uses
    local server_bin dir
    server_bin="$(sed -n 's/^ExecStart=\([^ ]*\).*/\1/p' wcp-server.service | head -1)"
    dir="$(unit_data_dir)"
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
    resolve_tailnet_port
    [ "$TAILNET_PORT" != "none" ] && check_url "https://$(tailnet_name)$(port_suffix)/"
    # A new tunnel hostname can take a moment to resolve, and a local
    # resolver may still hold the "not found" from before it existed
    [ -n "$PUBLIC_HOST" ] && check_url "https://$PUBLIC_HOST/" 12 \
        --doh-url https://1.1.1.1/dns-query
    return 0
}


# Helpers

# print_done says how to add the first user, with the address devices use
# and the wcp client of whoever ran sudo, telling them to install it first
# when they have none.
print_done() {
    local host="http://$(local_addr)" wcp="wcp" home="" client=""
    if [ -n "$PUBLIC_HOST" ]; then
        host="https://$PUBLIC_HOST"
    elif [ "${TAILNET_PORT:-none}" != "none" ]; then
        host="https://$(tailnet_name)$(port_suffix)"
    fi
    [ -n "${SUDO_USER:-}" ] && home="$(getent passwd "$SUDO_USER" | cut -d: -f6)"
    for client in "$home/.local/bin/wcp" "$(command -v wcp || true)"; do
        [ -x "$client" ] && break
        client=""
    done
    if [ "$MODE" = "bare" ]; then
        # The server's data is root's to change, so add needs sudo
        wcp="sudo ${client:-~/.local/bin/wcp}"
    fi
    print_info "done"
    if [ -z "$client" ]; then
        local url="https://raw.githubusercontent.com/dhavids/wcp/dev/install.sh"
        echo "Install the wcp client on this machine:"
        echo "  curl -fsSL $url | bash"
    fi
    echo "Add a user (alice here), then sign their devices in with the line it prints:"
    echo "  $wcp add user alice --host $host"
    if [ "${ADOPTED:-}" = "1" ]; then
        echo "Devices already signed in to the moved server switch with:"
        echo "  wcp set host $host"
    fi
}

# unit_data_dir is the data folder wcp-server.service hands the server.
unit_data_dir() {
    local dir
    dir="$(sed -n 's/^ExecStart=.* -data-dir \([^ ]*\).*/\1/p' wcp-server.service |
        head -1)"
    echo "${dir:-/var/lib/wcp}"
}

# local_addr is where the generated files tell wcp to listen, with an
# empty host meaning this machine.
local_addr() {
    local addr
    addr="$(grep -ho -- '-addr[", ]*[^" ]*' docker-compose.yml wcp-server.service \
        2>/dev/null | head -1 | sed 's/^-addr[", ]*//')"
    [ "${addr:0:1}" = ":" ] && addr="127.0.0.1$addr"
    echo "${addr:-127.0.0.1:8081}"
}

# resolve_tailnet_port settles TAILNET_PORT once: the port given, none,
# or with --public-host and none given, 443 or else 8443 when this box is
# on a tailnet with HTTPS turned on, whichever is free or already ours.
resolve_tailnet_port() {
    [ -n "$TAILNET_PORT" ] && return
    TAILNET_PORT="none"
    [ -n "$PUBLIC_HOST" ] || return 0
    local status
    status="$(tailscale status --json 2> /dev/null | tr -d ' \n\t')" || return 0
    grep -q '"BackendState":"Running"' <<< "$status" || return 0
    if ! grep -q '"CertDomains":\["' <<< "$status"; then
        print_hint "serve: turn on HTTPS at https://login.tailscale.com/admin/dns"
        print_hint "serve: then run the same command again to reach wcp on the tailnet"
        return 0
    fi
    local serving port
    serving="$(tailscale serve status --json 2> /dev/null | tr -d ' \n\t' || true)"
    for port in 443 8443; do
        if grep -qF ":$port\":{\"Handlers\":{\"/\":{\"Proxy\":\"http://$(local_addr)\"" \
            <<< "$serving" || ! grep -qE "[{,]\"$port\":\{" <<< "$serving"; then
            TAILNET_PORT="$port"
            return 0
        fi
    done
    print_warn "serve: tailnet ports 443 and 8443 serve something else; skipping"
    print_hint "serve: pick a free one with --tailnet-port"
}

# port_suffix is :TAILNET_PORT, or nothing for 443.
port_suffix() {
    [ "$TAILNET_PORT" = "443" ] || echo ":$TAILNET_PORT"
}

tailnet_name() {
    tailscale status --json | sed -n 's/.*"DNSName": *"\([^"]*\)\.".*/\1/p' | head -1
}

# tunnel_with_login runs this box's own tunnel, wcp-<box>: it logs in to
# Cloudflare once (a link to open in a browser), creates the tunnel, points
# --public-host at it and runs cloudflared as a service. A cloudflared that
# something else set up is left alone.
tunnel_with_login() {
    local dir="/etc/cloudflared" name id
    local config="$dir/config.yml" cert="/root/.cloudflared/cert.pem"
    name="wcp-$(hostname -s)"
    local creds="$dir/$name.json"
    if [ -f "$config" ] && ! grep -qF "$TUNNEL_MARK" "$config"; then
        if grep -q "hostname: *$PUBLIC_HOST *$" "$config"; then
            print_info "tunnel: this box's cloudflared already serves $PUBLIC_HOST"
            return
        fi
        print_error "tunnel: this box already runs a cloudflared tunnel set up another"
        print_error "way ($config): add $PUBLIC_HOST -> http://$(local_addr) to its"
        print_error "ingress, or rerun with --skip tunnel"
        exit 1
    fi
    if [ ! -f "$config" ] && [ -f /etc/systemd/system/cloudflared.service ]; then
        print_error "tunnel: this box runs cloudflared with a dashboard token: give that"
        print_error "tunnel the hostname $PUBLIC_HOST, or rerun with --skip tunnel"
        exit 1
    fi
    command -v cloudflared &> /dev/null || install_cloudflared

    export TUNNEL_ORIGIN_CERT="$cert"
    if [ ! -f "$cert" ]; then
        print_info "tunnel: open the link below and pick the domain of $PUBLIC_HOST"
        HOME=/root cloudflared tunnel login
    fi
    mkdir -p "$dir"
    id="$(tunnel_id "$name")"
    if [ -z "$id" ]; then
        cloudflared tunnel create --credentials-file "$creds" "$name" |
            sed 's/^/[INFO] tunnel: /'
        id="$(tunnel_id "$name")"
    elif [ ! -f "$creds" ]; then
        # The tunnel outlived this box's copy of its credentials
        cloudflared tunnel token --cred-file "$creds" "$name" > /dev/null
    fi
    if [ -z "$id" ] || [ ! -f "$creds" ]; then
        print_error "tunnel: could not create the tunnel $name"
        exit 1
    fi
    chmod 600 "$creds"

    local old=""
    [ -f "$config" ] && old="$(cat "$config")"
    cat > "$config" << CONFIG
$TUNNEL_MARK; rerunning it rewrites this file.
tunnel: $id
credentials-file: $creds

ingress:
  - hostname: $PUBLIC_HOST
    service: http://$(local_addr)
  - service: http_status:404
CONFIG
    print_info "tunnel: $PUBLIC_HOST -> http://$(local_addr) through $name"

    local route=(cloudflared tunnel route dns)
    [ -n "$OVERWRITE_DNS" ] && route+=(--overwrite-dns)
    if ! "${route[@]}" "$name" "$PUBLIC_HOST" 2>&1 | sed 's/^/[INFO] tunnel: /'; then
        print_warn "tunnel: could not add the DNS record; if $PUBLIC_HOST already"
        print_warn "points elsewhere, rerun with --overwrite-dns"
    fi

    if [ ! -f /etc/systemd/system/cloudflared.service ]; then
        cloudflared service install
        systemctl enable --now cloudflared
    elif [ "$old" != "$(cat "$config")" ] || ! systemctl is-active -q cloudflared; then
        systemctl restart cloudflared
    fi
    print_info "tunnel: cloudflared is running"
}

# tunnel_id prints the id of the tunnel called $1, or nothing.
tunnel_id() {
    cloudflared tunnel list 2> /dev/null | awk -v n="$1" '$2 == n {print $1}'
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
    # apt-get, unlike dpkg -i, can wait for the package lock (apt_waits)
    apt_wait
    apt-get install -y -q "$deb" > /dev/null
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
apt_waits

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
should_run "adopt"        && step_adopt
should_run "serve"        && step_serve
should_run "tunnel"       && step_tunnel
should_run "routes"       && step_routes
should_run "verify"       && step_verify

print_done
