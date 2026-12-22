#!/bin/bash
# Ensures each named requirement is installed, via
# wcp/utils/conf/<name>.conf. Each conf defines an ensure() function;
# this sources it in a subshell and calls it, so successive
# requirements' ensure() definitions never collide.
#
# Usage: sudo bash install-req.sh <name> [<name> ...]
#   e.g. sudo bash install-req.sh docker tailscale
set -euo pipefail

readonly SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly CONF_DIR="$(dirname "$SCRIPT_DIR")/conf"
source "$SCRIPT_DIR/print.sh"
source "$SCRIPT_DIR/guard.sh"


# Usage

usage() {
    cat << 'USAGE'
Usage: sudo bash install-req.sh <name> [<name> ...]

Each <name> must have wcp/utils/conf/<name>.conf defining an ensure()
function. Example: sudo bash install-req.sh docker tailscale
USAGE
}


# Helpers

ensure_requirement() {
    local name="$1"
    local conf="$CONF_DIR/$name.conf"
    if [ ! -f "$conf" ]; then
        print_error "no $conf found"
        exit 1
    fi
    print_info "checking requirement: $name"
    apt_wait
    ( source "$conf"; ensure )
}


# Flag parsing

if [ $# -eq 0 ] || [ "$1" = "-h" ] || [ "$1" = "--help" ]; then
    usage
    exit 0
fi

require_root || { usage; exit 1; }
apt_waits


# Run

for name in "$@"; do
    ensure_requirement "$name"
done

print_info "done — all requirements satisfied: $*"
