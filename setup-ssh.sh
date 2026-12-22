#!/bin/bash
# Run first, as root: creates --user (checking for openssh-server first)
# and hardens SSH if --harden is passed. Once done, SSH in as that user
# and run setup.sh for the server/deps part — no need to stay in this
# root session. --harden runs utils/sh/harden.sh: updates, a firewall,
# fail2ban and key-only SSH.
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
        exec bash ./setup-ssh.sh "$@" < /dev/tty
    fi
    exec bash ./setup-ssh.sh "$@"
fi

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/utils/sh/print.sh"
source "$SCRIPT_DIR/utils/sh/guard.sh"
source "$SCRIPT_DIR/utils/sh/github_keys.sh"

ADMIN_USER=""
PUBKEY=""
GITHUB_USER=""
KEY_ID=""
EMAIL=""
HARDEN=""
ONLY=""
SKIP=""
START=""


# Usage

usage() {
    cat << 'USAGE'
Usage: sudo bash setup-ssh.sh --user NAME [options]

Required:
  -u, --user NAME         Account to create with full sudo

Optional:
  -k, --pubkey VALUE      A public key's file path, or its literal content,
                          to authorize for -u. Without this, add a key to
                          its authorized_keys manually before relying on
                          key-based login -- --harden disables passwords.
  -g, --github-user NAME  Fetch candidate keys from github.com/NAME.keys
                          instead of -k. GitHub strips comments from this
                          endpoint, so if NAME has more than one key, -i
                          (or -e as a fallback) must match the END of
                          exactly one key's raw data to pick it --
                          ambiguous or no matches refuse rather than guess.
  -i, --key-id ID         At least 3 characters, matched against the
                          trailing characters of each -g key. Falls back
                          to -e if not given.
  -e, --email VALUE       Fallback id for -g if -i isn't given
  --harden                Also harden the box: updates, firewall, fail2ban,
                          key-only SSH (utils/sh/harden.sh)
  --only STEPS            Run only these comma-separated steps
  --skip STEPS            Run all steps except these comma-separated ones
  --start STEP            Resume from this step onward
  --list-steps            Print available steps and exit
  -h, --help              Show this help and exit
USAGE
}

list_steps() {
    cat << 'STEPS'
Steps (run in this order by default):
  create-user  Create --user, full sudo, authorize a key (-k or -g/-i/-e)
  harden       Opt-in (--harden): run another checkout's harden.sh

After this, SSH in as --user and run ./setup.sh --mode ... next.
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


# Pubkey resolution

# Sets PUBKEY from github.com/$GITHUB_USER.keys via select_github_key.
resolve_github_pubkey() {
    local id="$KEY_ID"
    [ -z "$id" ] && id="$EMAIL"
    if [ -z "$id" ]; then
        print_error "--github-user needs --key-id (or --email) to pick among its keys"
        exit 1
    fi

    command -v curl &> /dev/null || { apt_wait; apt-get update; apt-get install -y curl; }

    PUBKEY="$(select_github_key "$GITHUB_USER" "$id")" || exit 1
    print_info "matched one key at github.com/${GITHUB_USER}.keys via '$id'"
}


# Steps

step_create_user() {
    bash "$SCRIPT_DIR/utils/sh/install-req.sh" openssh

    if [ -z "$PUBKEY" ] && [ -n "$GITHUB_USER" ]; then
        resolve_github_pubkey
    fi

    if id "$ADMIN_USER" &> /dev/null; then
        print_info "user $ADMIN_USER already exists"
    else
        print_info "creating user $ADMIN_USER"
        useradd -m -s /bin/bash "$ADMIN_USER"
    fi
    usermod -aG sudo "$ADMIN_USER"

    local sudoers_tmp
    sudoers_tmp="$(mktemp)"
    echo "$ADMIN_USER ALL=(ALL) NOPASSWD:ALL" > "$sudoers_tmp"
    if visudo -cf "$sudoers_tmp" &> /dev/null; then
        install -m 0440 -o root -g root "$sudoers_tmp" "/etc/sudoers.d/$ADMIN_USER"
    else
        print_error "generated sudoers drop-in failed validation, not installed"
        rm -f "$sudoers_tmp"
        exit 1
    fi
    rm -f "$sudoers_tmp"

    local ssh_dir="/home/$ADMIN_USER/.ssh"
    mkdir -p "$ssh_dir"
    touch "$ssh_dir/authorized_keys"

    local key_content=""
    if [ -n "$PUBKEY" ]; then
        if [ -f "$PUBKEY" ]; then
            key_content="$(cat "$PUBKEY")"
        else
            key_content="$PUBKEY"
        fi
        grep -qxF "$key_content" "$ssh_dir/authorized_keys" || \
            echo "$key_content" >> "$ssh_dir/authorized_keys"
    else
        print_warn "no key given -- authorize one manually before relying on it"
    fi

    chmod 700 "$ssh_dir"
    chmod 600 "$ssh_dir/authorized_keys"
    chown -R "$ADMIN_USER:$ADMIN_USER" "$ssh_dir"

    if [ -n "$key_content" ] && grep -qxF "$key_content" "$ssh_dir/authorized_keys"; then
        print_info "key authorized for $ADMIN_USER in $ssh_dir/authorized_keys"
    elif should_run "harden"; then
        print_error "no key authorized for $ADMIN_USER, and harden runs next and"
        print_error "disables password login -- authorize a key first"
        exit 1
    else
        print_warn "no key authorized for $ADMIN_USER (harden is not running this time)"
    fi
}

step_harden() {
    if [ -z "$HARDEN" ]; then
        return
    fi
    bash "$SCRIPT_DIR/utils/sh/harden.sh" --user "$ADMIN_USER"
}


# Flag parsing

while [ $# -gt 0 ]; do
    case "$1" in
        -u|--user) ADMIN_USER="$2"; shift 2 ;;
        -k|--pubkey) PUBKEY="$2"; shift 2 ;;
        -g|--github-user) GITHUB_USER="$2"; shift 2 ;;
        -i|--key-id) KEY_ID="$2"; shift 2 ;;
        -e|--email) EMAIL="$2"; shift 2 ;;
        --harden) HARDEN="1"; shift ;;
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

if [ -z "$ADMIN_USER" ]; then
    print_error "--user is required"
    usage
    exit 1
fi


# Run

should_run "create-user" && step_create_user
should_run "harden"      && step_harden

if should_run "harden" && [ -n "$HARDEN" ]; then
    print_info "done. SSH in as $ADMIN_USER and run ./setup.sh --mode ..."
else
    print_info "done, not hardened. SSH in as $ADMIN_USER, run ./setup.sh --mode ..."
fi
