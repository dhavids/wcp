#!/bin/bash
# Shared pre-flight checks for wcp/*.sh. Source, don't execute.
# Depends on print.sh already being sourced (uses print_error).

require_root() {
    if [ "$EUID" -ne 0 ]; then
        print_error "not running as root. Use: sudo bash $(basename "$0")"
        return 1
    fi
}

# Checks the account that invoked sudo (not root itself) matches $1.
require_user() {
    local expected="$1"
    if [ "${SUDO_USER:-}" != "$expected" ]; then
        print_error "expected sudo user $expected, got '${SUDO_USER:-none}'"
        return 1
    fi
}

# apt_waits makes every apt-get this script runs, including those inside
# install scripts it calls, wait up to 10 minutes for the package lock: a
# freshly booted machine runs its own updates for a few minutes.
apt_waits() {
    APT_CONFIG="$(mktemp)"
    [ -f /etc/apt/apt.conf ] && echo "#include /etc/apt/apt.conf;" > "$APT_CONFIG"
    echo 'DPkg::Lock::Timeout "600";' >> "$APT_CONFIG"
    export APT_CONFIG
}
