#!/bin/bash
# Run on the VPS (as the tunnel user), typically invoked remotely by
# the wcp-host box over its own SSH key — it already knows its own
# Tailscale IP, so it fills --host-ip itself rather than the VPS
# trying to resolve a peer by name:
#   ssh tunnel@<vps-tailscale-ip> \
#     "bash ~/wcp/deploy.sh -d example.com --host-ip $(tailscale ip -4)"
#
# Writes wcp-host's cloudflared ingress fragment on the VPS (wcp-host
# runs on a different box, same as guac, so it can't write this
# fragment itself), routes DNS for the subdomain, then reconfigures
# the shared tunnel. With --local it runs on a box that has its own
# tunnel instead, pointing the fragment at wcp on 127.0.0.1. Only needed for the subdomain deployment style —
# a tailnet-direct or raw-public-IP deployment never calls this.
set -euo pipefail

DOMAIN=""
SUBDOMAIN="cp-test"
WCP_HOST=""
HOST_IP=""
PORT="8081"
LOCAL=""
SERVER_REPO="${SERVER_REPO:-$HOME/server}"


# Argument parsing

while [[ $# -gt 0 ]]; do
    case "$1" in
        -d|--domain) DOMAIN="$2"; shift 2 ;;
        -s|--subdomain) SUBDOMAIN="$2"; shift 2 ;;
        --host) WCP_HOST="$2"; shift 2 ;;
        --host-ip) HOST_IP="$2"; shift 2 ;;
        --port) PORT="$2"; shift 2 ;;
        --local) LOCAL="1"; shift ;;
        --server-repo) SERVER_REPO="$2"; shift 2 ;;
        -h|--help)
            cat << 'USAGE'
Usage: sudo bash deploy.sh --host-ip IP [options]
       sudo bash deploy.sh --local --host HOST [options]

Required:
  --host-ip IP            wcp-host's current Tailscale IP (tailscale ip -4)

Optional:
  -d, --domain DOMAIN     Base domain (derives SUBDOMAIN.DOMAIN). Defaults
                          to whatever derp/.env has cached, if not given.
  -s, --subdomain NAME    Subdomain prefix (default: cp-test)
  --host HOST             Override the derived SUBDOMAIN.DOMAIN entirely
  --port PORT             Port wcp-host listens on (default: 8081)
  --local                 This box runs its own tunnel and wcp: the
                          fragment points at 127.0.0.1 unless --host-ip
                          says otherwise
  --server-repo PATH      Checkout of the server repo providing the
                          shared cloudflared tunnel (default: ~/server)
  -h, --help              Show this help and exit
USAGE
            exit 0
            ;;
        *) echo "[ERROR] unknown flag: $1" >&2; exit 1 ;;
    esac
done

if [[ ! -d "$SERVER_REPO" ]]; then
    echo "[ERROR] --server-repo not found at $SERVER_REPO" >&2
    exit 1
fi
source "$SERVER_REPO/utils/sh/print.sh"
source "$SERVER_REPO/utils/sh/guard.sh"

readonly WCP_DIR="$SERVER_REPO/wcp"
readonly CF_ENV_FILE="$SERVER_REPO/cloudflared/.env"

require_root || { print_error "run with sudo"; exit 1; }
# Only the shared VPS tunnel runs as the hardened tunnel user
if [[ -z "$LOCAL" ]]; then
    require_user tunnel || exit 1
    require_hardened || exit 1
elif [[ -z "$HOST_IP" ]]; then
    HOST_IP="127.0.0.1"
fi

if [[ -z "$HOST_IP" ]]; then
    print_error "--host-ip is required"
    exit 1
fi

if [[ -z "$DOMAIN" && -f "$SERVER_REPO/derp/.env" ]]; then
    DOMAIN="$(grep '^DOMAIN=' "$SERVER_REPO/derp/.env" | cut -d= -f2- | tr -d '"')"
    [[ -n "$DOMAIN" ]] && print_info "using cached DOMAIN=$DOMAIN from derp/.env"
fi

if [[ -z "$WCP_HOST" ]]; then
    if [[ -z "$DOMAIN" ]]; then
        print_error "--domain (or --host) is required (nothing cached at derp/.env)"
        exit 1
    fi
    WCP_HOST="${SUBDOMAIN}.${DOMAIN}"
fi

if [[ ! -f "$CF_ENV_FILE" ]]; then
    print_error "no $CF_ENV_FILE yet -- set up the tunnel first (srv/setup.sh)"
    exit 1
fi
CF_TUNNEL_NAME="$(grep '^CF_TUNNEL_NAME=' "$CF_ENV_FILE" | cut -d= -f2- | tr -d '"')"


# Run

mkdir -p "$WCP_DIR"
# Named per hostname, not a single fixed file -- lets more than one
# wcp-host (e.g. a staging box and the real one) be routed at once.
FRAGMENT_FILE="$WCP_DIR/cloudflared.ingress.${WCP_HOST%%.*}.yml"
cat > "$FRAGMENT_FILE" << FRAGMENT
  - hostname: $WCP_HOST
    service: http://$HOST_IP:$PORT
FRAGMENT
print_info "wrote $FRAGMENT_FILE ($WCP_HOST -> $HOST_IP:$PORT)"

print_info "routing DNS for $WCP_HOST to tunnel '$CF_TUNNEL_NAME'"
cloudflared tunnel route dns --overwrite-dns "$CF_TUNNEL_NAME" "$WCP_HOST"

bash "$SERVER_REPO/cloudflared/reconfigure.sh"

print_info "done. wcp-host should be reachable at https://$WCP_HOST once DNS propagates."
