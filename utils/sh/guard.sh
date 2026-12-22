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

# apt_waits makes apt-get calls wait for the package lock rather than fail:
# a freshly booted machine runs its own updates for several minutes. It
# waits here, saying who holds the lock, and sets a lock timeout through
# APT_CONFIG for apt-get calls inside install scripts this script runs.
apt_waits() {
    APT_CONFIG="$(mktemp)"
    [ -f /etc/apt/apt.conf ] && echo "#include /etc/apt/apt.conf;" > "$APT_CONFIG"
    echo 'DPkg::Lock::Timeout "600";' >> "$APT_CONFIG"
    export APT_CONFIG
    apt_wait
}

# apt_holder prints the name and pid of a process holding the package lock,
# or nothing when it is free.
apt_holder() {
    local pid
    if command -v fuser &> /dev/null; then
        pid="$(fuser /var/lib/dpkg/lock-frontend /var/lib/dpkg/lock \
            /var/lib/apt/lists/lock 2> /dev/null | awk '{print $1}' || true)"
    else
        # /usr/share/.../unattended-upgrade-shutdown idles all day without
        # the lock; only /usr/bin/unattended-upgrade does the updates
        pid="$( { pgrep -x 'apt|apt-get|dpkg'
            pgrep -f '^/usr/bin/python3 /usr/bin/unattended-upgrade'
            } | head -n 1 || true)"
    fi
    [ -z "$pid" ] || echo "$(ps -o comm= -p "$pid" 2> /dev/null) (pid $pid)"
}

# apt_wait returns once no process holds the package lock, printing who
# holds it and for how long every 15 seconds; Ctrl+C stops it.
apt_wait() {
    local holder start
    holder="$(apt_holder)"
    [ -z "$holder" ] && return 0
    start="$SECONDS"
    print_info "apt: waiting for $holder to finish - this machine's own updates"
    print_info "apt: Ctrl+C stops; running the same command later picks up again"
    while sleep 15; do
        holder="$(apt_holder)"
        [ -z "$holder" ] && break
        print_info "apt: still waiting for $holder ($((SECONDS - start))s)"
    done
    print_info "apt: free after $((SECONDS - start))s"
}
