#!/bin/bash
# Isolated wcp boxes on one machine, for send/receive tests without VMs.
# Box h runs wcp-host; boxes a and b are clients. Each box sees only its
# own folder under files/sandbox/<box> as writable (bubblewrap), has its
# own HOME, and resolves cp-test.wcp to h through a private /etc/hosts.
#
#   bash tests/sandbox/sandbox.sh build
#   bash tests/sandbox/sandbox.sh host start|stop
#   bash tests/sandbox/sandbox.sh tunnel start|stop   (trycloudflare.com front for h)
#   bash tests/sandbox/sandbox.sh run a|b|h <command...>
#   bash tests/sandbox/sandbox.sh reset
set -euo pipefail

readonly REPO="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
readonly ROOT="$REPO/files/sandbox"
readonly BIN="$ROOT/bin"
readonly HOST_IP="127.0.0.2"
readonly HOST_NAME="cp-test.wcp"
readonly PORT="8081"
source "$REPO/utils/sh/print.sh"


# Helpers

# box_args prints the bubblewrap arguments for box $1.
box_args() {
    local box="$ROOT/$1"
    mkdir -p "$box/home" "$box/tmp"
    printf '%s\n' "127.0.0.1 localhost" "$HOST_IP $HOST_NAME" > "$ROOT/hosts"
    printf '%s\n' \
        --ro-bind / / --dev /dev --proc /proc \
        --bind "$box" "$box" --bind "$box/tmp" /tmp \
        --ro-bind "$ROOT/hosts" /etc/hosts \
        --setenv HOME "$box/home" \
        --setenv XDG_CONFIG_HOME "$box/home/.config" \
        --setenv XDG_CACHE_HOME "$box/home/.cache" \
        --setenv PATH "$BIN:/usr/bin:/bin" \
        --chdir "$box/home"
}

# in_box runs a command inside box $1.
in_box() {
    local box="$1"
    shift
    local args
    mapfile -t args < <(box_args "$box")
    bwrap "${args[@]}" -- "$@"
}


# Commands

cmd_build() {
    mkdir -p "$BIN"
    (cd "$REPO" && go build -o "$BIN/wcp" ./client && go build -o "$BIN/server" ./server)
    for alias in wcpc wcpp wcpv; do
        ln -sf wcp "$BIN/$alias"
    done
    print_info "built into $BIN"
}

cmd_host() {
    local pidfile="$ROOT/h/server.pid"
    case "${1:-}" in
        start)
            if [[ -f "$pidfile" ]] && kill -0 "$(cat "$pidfile")" 2> /dev/null; then
                print_info "host already running (pid $(cat "$pidfile"))"
                return 0
            fi
            mkdir -p "$ROOT/h/data"
            local args
            mapfile -t args < <(box_args h)
            # Own process group, so stop can end bwrap and the server together
            setsid bwrap "${args[@]}" -- \
                server -data-dir "$ROOT/h/data" -addr "$HOST_IP:$PORT" \
                > "$ROOT/h/server.log" 2>&1 &
            echo "$!" > "$pidfile"
            sleep 1
            kill -0 "$(cat "$pidfile")" || {
                print_error "host failed to start, see $ROOT/h/server.log"
                exit 1
            }
            print_info "host up at http://$HOST_NAME:$PORT (pid $(cat "$pidfile"))"
            ;;
        stop)
            if [[ -f "$pidfile" ]]; then
                kill -- -"$(cat "$pidfile")" 2> /dev/null || true
                rm -f "$pidfile"
            fi
            print_info "host stopped"
            ;;
        *)
            print_error "usage: sandbox.sh host start|stop"
            exit 2
            ;;
    esac
}

# cmd_tunnel fronts h with a temporary trycloudflare.com URL, using a
# cloudflared binary placed in $BIN by hand.
cmd_tunnel() {
    local pidfile="$ROOT/cf.pid" url=""
    case "${1:-}" in
        start)
            setsid "$BIN/cloudflared" tunnel --no-autoupdate \
                --url "http://$HOST_IP:$PORT" > "$ROOT/cf.log" 2>&1 &
            echo "$!" > "$pidfile"
            for _ in $(seq 1 30); do
                url="$(grep -oE 'https://[a-z0-9-]+\.trycloudflare\.com' \
                    "$ROOT/cf.log" | head -1)" || true
                [[ -n "$url" ]] && break
                sleep 1
            done
            [[ -n "$url" ]] || { print_error "no tunnel URL, see $ROOT/cf.log"; exit 1; }
            echo "$url" > "$ROOT/cf.url"
            print_info "tunnel $url (DNS can take a minute to resolve)"
            ;;
        stop)
            [[ -f "$pidfile" ]] && kill -- -"$(cat "$pidfile")" 2> /dev/null || true
            rm -f "$pidfile" "$ROOT/cf.url"
            print_info "tunnel stopped"
            ;;
        *)
            print_error "usage: sandbox.sh tunnel start|stop"
            exit 2
            ;;
    esac
}

cmd_run() {
    local box="${1:-}"
    if [[ ! "$box" =~ ^[abh]$ ]] || [[ $# -lt 2 ]]; then
        print_error "usage: sandbox.sh run a|b|h <command...>"
        exit 2
    fi
    shift
    in_box "$box" "$@"
}

cmd_reset() {
    cmd_host stop
    rm -rf "$ROOT/a" "$ROOT/b" "$ROOT/h" "$ROOT/hosts"
    print_info "boxes cleared (binaries kept)"
}


# Main

case "${1:-}" in
    build) cmd_build ;;
    host) shift; cmd_host "$@" ;;
    tunnel) shift; cmd_tunnel "$@" ;;
    run) shift; cmd_run "$@" ;;
    reset) cmd_reset ;;
    *)
        usage="build | host|tunnel start|stop | run a|b|h <cmd...> | reset"
        print_error "usage: sandbox.sh $usage"
        exit 2
        ;;
esac
