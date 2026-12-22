#!/bin/bash
# Run second (after setup-ssh.sh), as the admin user it created: fetches
# wcp from the release into bin/ (again on a rerun if the release is
# newer), then hands over to it: bin/wcp setup server -d with the same
# options installs what the deployment style needs, starts the server,
# and with --public-host publishes it through a Cloudflare Tunnel.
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
source "$SCRIPT_DIR/utils/sh/print.sh"
source "$SCRIPT_DIR/utils/sh/guard.sh"

ARGS=()


# Usage

usage() {
    cat << 'USAGE'
Usage: sudo bash setup.sh --mode bare|docker [options]

Fetches wcp into bin/ and runs bin/wcp setup server -d with the same
options, which are listed below. Its own option:
  --beta               Use the newest beta release (a test build)

USAGE
    if [ -x "$SCRIPT_DIR/bin/wcp" ]; then
        "$SCRIPT_DIR/bin/wcp" setup server -h
    else
        echo "(the rest are listed once wcp is fetched: wcp setup server -h)"
    fi
}


# Steps

# release_tag prints the release tag to install: WCP_VERSION, the newest
# beta for --beta, else the latest release; nothing when GitHub can't say.
release_tag() {
    local tag="${WCP_VERSION:-}" target
    if [ "$tag" = "beta" ]; then
        # The highest version, betas included: GitHub's list is not in
        # version order. A ~ sorts a beta before its release.
        tag="$(curl -fsSL "https://api.github.com/repos/$REPO/releases?per_page=100" |
            sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' |
            sed 's/-/~/' | sort -V | tail -1 | sed 's/~/-/' || true)"
    elif [ -z "$tag" ]; then
        # /releases/latest redirects to /releases/tag/<tag>
        target="$(curl -fsSI -o /dev/null -w '%{redirect_url}' \
            "https://github.com/$REPO/releases/latest" || true)"
        tag="${target##*/releases/tag/}"
        [ "$tag" = "$target" ] && tag=""
    fi
    echo "$tag"
}

# step_fetch_server installs the wanted release's wcp in bin/, which the
# server runs as its own copy, and on a rerun replaces it when that
# release is newer. A dev build there is a local one, left alone.
step_fetch_server() {
    local bin="$SCRIPT_DIR/bin/wcp" have="" arch tag base workdir expected
    [ -x "$bin" ] && have="$("$bin" --server --version 2> /dev/null || true)"
    if [ "$have" = "dev" ]; then
        print_info "using the wcp built here, not downloading"
        return
    fi
    case "$(uname -m)" in
        x86_64) arch="amd64" ;;
        aarch64|arm64) arch="arm64" ;;
        *) print_error "no wcp release for $(uname -m)"; exit 1 ;;
    esac
    tag="$(release_tag)"
    if [ -z "$tag" ]; then
        if [ -n "$have" ]; then
            print_warn "could not look up the release -- keeping wcp $have"
            return
        fi
        print_error "no published release found for $REPO"
        exit 1
    fi
    if [ "$have" = "$tag" ]; then
        print_info "the server's wcp is already $tag"
        return
    fi
    if [ -n "$have" ] && version_gt "$have" "$tag"; then
        print_info "the server's wcp is $have, newer than $tag -- keeping it"
        return
    fi

    local asset="wcp_linux_$arch"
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
    mkdir -p "$SCRIPT_DIR/bin"
    install -m 755 "$workdir/$asset" "$bin.new"
    mv -f "$bin.new" "$bin"
    rm -rf "$workdir"
    print_info "installed $bin ($tag${have:+, was $have})"
}

# version_gt reports whether release tag $1 is newer than $2; a release
# is newer than its own betas.
version_gt() {
    local a="${1#v}" b="${2#v}"
    local a_base="${a%%-*}" b_base="${b%%-*}"
    [ "$a" = "$b" ] && return 1
    if [ "$a_base" != "$b_base" ]; then
        [ "$(printf '%s\n%s\n' "$a_base" "$b_base" | sort -V | tail -1)" = "$a_base" ]
        return
    fi
    [ "$a" = "$a_base" ] && return 0
    [ "$b" = "$b_base" ] && return 1
    [ "$(printf '%s\n%s\n' "$a" "$b" | sort -V | tail -1)" = "$a" ]
}


# Helpers

# wants_fetch reports whether the options leave the fetch-server step in:
# not with --start, nor with --only or --skip saying otherwise.
wants_fetch() {
    local only="" skip="" prev=""
    for arg in "$@"; do
        case "$prev" in
            --only) only="$arg" ;;
            --skip) skip="$arg" ;;
            --start) return 1 ;;
        esac
        prev="$arg"
    done
    if [ -n "$only" ]; then
        case ",$only," in *,fetch-server,*|*,copy,*) return 0 ;; *) return 1 ;; esac
    fi
    case ",$skip," in *,fetch-server,*|*,copy,*) return 1 ;; esac
    return 0
}


# Flag parsing

while [ $# -gt 0 ]; do
    case "$1" in
        --beta) export WCP_VERSION="beta"; shift ;;
        -h|--help) usage; exit 0 ;;
        *) ARGS+=("$1"); shift ;;
    esac
done

require_root || { usage; exit 1; }


# Run

if [ ! -x "$SCRIPT_DIR/bin/wcp" ] || wants_fetch "${ARGS[@]}"; then
    step_fetch_server
fi
if ! "$SCRIPT_DIR/bin/wcp" setup server --list-steps &> /dev/null; then
    have="$("$SCRIPT_DIR/bin/wcp" --server --version 2> /dev/null || true)"
    print_error "wcp ${have:-in bin/} predates wcp setup server -- pin a newer one"
    exit 1
fi
cd "$SCRIPT_DIR"
exec "$SCRIPT_DIR/bin/wcp" setup server -d "${ARGS[@]}"
