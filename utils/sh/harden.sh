#!/bin/bash
# Box-level hardening for a wcp server, run once by setup-ssh.sh --harden
# (or on its own): security updates, a firewall that lets in only SSH and
# Tailscale, fail2ban, and key-only SSH. A Cloudflare tunnel needs no open
# port, so nothing is opened for wcp itself. See --help and --list-steps.
set -euo pipefail

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/print.sh"
source "$SCRIPT_DIR/guard.sh"

# HARDENED_MARKER records that SSH was restarted with the hardened config
readonly HARDENED_MARKER="/etc/wcp-hardened"
readonly SSHD_CONFIG="/etc/ssh/sshd_config"

ADMIN_USER="${SUDO_USER:-}"
ASSUME_YES="0"
ONLY=""
SKIP=""
START=""


# Usage

usage() {
    cat << 'USAGE'
Usage: sudo bash utils/sh/harden.sh [options]

Optional:
  -u, --user NAME  Admin account to check key login for before locking SSH
                   down (default: whoever ran sudo)
  -y, --yes        Don't prompt before restarting SSH
  --only STEPS     Run only these comma-separated steps
  --skip STEPS     Run all steps except these comma-separated ones
  --start STEP     Resume from this step onward (skip everything before it)
  --list-steps     Print available steps and exit
  -h, --help       Show this help and exit
USAGE
}

list_steps() {
    cat << 'STEPS'
Steps (run in this order by default):
  baseline     apt upgrade, install + enable ufw/fail2ban/unattended-upgrades
  firewall     ufw: allow SSH, Tailscale and outgoing, deny other incoming
  ssh-harden   Disable root/password login, key-only, set ClientAlive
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

confirm() {
    local prompt="$1"
    [ "$ASSUME_YES" = "1" ] && return 0
    local reply
    read -rp "$prompt [y/N] " reply
    [[ "$reply" =~ ^[Yy]$ ]]
}


# Steps

step_baseline() {
    print_info "baseline packages"
    apt_wait
    apt-get update
    apt-get upgrade -y
    apt-get install -y ufw fail2ban unattended-upgrades

    systemctl enable --now fail2ban
    dpkg-reconfigure -f noninteractive unattended-upgrades
}

step_firewall() {
    print_info "configuring ufw"
    ufw default deny incoming
    ufw default allow outgoing
    ufw allow OpenSSH
    # wcp on the tailnet (wcp serve, or setup's --tailnet-port) arrives here
    ufw allow in on tailscale0
    ufw --force enable
}

step_ssh_harden() {
    if [ -z "$ADMIN_USER" ]; then
        print_error "--user is required for ssh-harden (\$SUDO_USER is empty)"
        exit 1
    fi

    print_info "setting PermitRootLogin/PasswordAuthentication no, key-only, ClientAlive*"
    cp "$SSHD_CONFIG" "$SSHD_CONFIG.bak.$(date +%s)"

    local settings=(
        "PermitRootLogin no" "PasswordAuthentication no" "PubkeyAuthentication yes"
        "ClientAliveInterval 30" "ClientAliveCountMax 3"
    )
    local line key
    for line in "${settings[@]}"; do
        key="${line%% *}"
        if grep -qE "^[[:space:]]*#?[[:space:]]*${key}[[:space:]]+" "$SSHD_CONFIG"; then
            sed -i -E "s|^[[:space:]]*#?[[:space:]]*${key}[[:space:]]+.*|${line}|" \
                "$SSHD_CONFIG"
        else
            echo "$line" >> "$SSHD_CONFIG"
        fi
    done

    # Cloud images ship sshd_config.d/50-cloud-init.conf with
    # PasswordAuthentication yes, read through an Include near the top of
    # the main config, so it wins over the edits above (the first match
    # wins). A drop-in that sorts before it overrides it.
    mkdir -p /etc/ssh/sshd_config.d
    local include='^[[:space:]]*Include[[:space:]]+/etc/ssh/sshd_config\.d/\*\.conf'
    if ! grep -qE "$include" "$SSHD_CONFIG"; then
        sed -i '1i Include /etc/ssh/sshd_config.d/*.conf' "$SSHD_CONFIG"
    fi
    printf '%s\n' "${settings[@]}" > /etc/ssh/sshd_config.d/00-harden.conf

    if ssh -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=accept-new \
        "$ADMIN_USER@localhost" "echo ok" &> /dev/null; then
        print_info "key login for $ADMIN_USER confirmed"
    else
        print_warn "key login for $ADMIN_USER not confirmed"
    fi

    command -v curl &> /dev/null || { apt_wait; apt-get update; apt-get install -y curl; }
    # A box behind NAT or reached over a VPN isn't reached on its public
    # address, so list every address and let the admin pick theirs
    local public_ip local_ips
    public_ip="$(curl -4 -s ifconfig.me || echo '<could-not-detect>')"
    local_ips="$(hostname -I 2> /dev/null || echo '<could-not-detect>')"
    if ! confirm "Restart SSH now to turn off root and password login? First check in
a second terminal that $ADMIN_USER still logs in with a key, through whichever
address you use: $local_ips (local), $public_ip (public)."; then
        print_warn "sshd_config edited; SSH not restarted"
        return
    fi

    systemctl restart ssh
    print_info "SSH restarted with the hardened config"
    echo "$(date -Iseconds) admin=$ADMIN_USER" > "$HARDENED_MARKER"
}


# Flag parsing

while [ $# -gt 0 ]; do
    case "$1" in
        -u|--user) ADMIN_USER="$2"; shift 2 ;;
        -y|--yes) ASSUME_YES="1"; shift ;;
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


# Run

should_run "baseline"   && step_baseline
should_run "firewall"   && step_firewall
should_run "ssh-harden" && step_ssh_harden

if should_run "ssh-harden" && [ ! -f "$HARDENED_MARKER" ]; then
    print_warn "not hardened: sshd was not restarted, password login is still on"
else
    print_info "done"
fi
