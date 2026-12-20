#!/bin/bash
# Send/receive checks between boxes a (alice) and b (bob) against the
# wcp-host in box h, all from tests/sandbox/sandbox.sh. Starts from
# cleared boxes. Pass a URL to test against another front for h (for
# example a trycloudflare.com tunnel); the default is h directly. With
# SWCP set (e.g. "ssh <user>@<server> swcp"), tokens come from that remote
# wcp-host instead and box h is not started.
#
#   bash tests/sandbox/sendrecv.sh [host-url]
#   SWCP="ssh <user>@<server> swcp" bash tests/sandbox/sendrecv.sh http://<server-ip>:8081
set -uo pipefail

readonly HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly SB="$HERE/sandbox.sh"
readonly URL="${1:-http://cp-test.wcp:8081}"
readonly SWCP="${SWCP:-}"
readonly H_DATA="$(cd "$HERE/../.." && pwd)/files/sandbox/h/data"
source "$HERE/../../utils/sh/print.sh"

PASSED=0
FAILED=0


# Helpers

box() {
    bash "$SB" run "$@"
}

# check records a pass when its command's exit status matches $2
# (ok or fail); output goes to the log only.
check() {
    local name="$1" want="$2"
    shift 2
    local out rc=0
    out="$("$@" 2>&1)" || rc=$?
    echo "== $name (rc=$rc)" >> "$LOG"
    echo "$out" >> "$LOG"
    if { [[ "$want" == ok ]] && [[ "$rc" -eq 0 ]]; } ||
        { [[ "$want" == fail ]] && [[ "$rc" -ne 0 ]]; }; then
        print_info "PASS  $name"
        PASSED=$((PASSED + 1))
    else
        print_error "FAIL  $name (rc=$rc): $(echo "$out" | tail -1)"
        FAILED=$((FAILED + 1))
    fi
}

# expect_eq records a pass when $2 equals $3.
expect_eq() {
    if [[ "$2" == "$3" ]]; then
        print_info "PASS  $1"
        PASSED=$((PASSED + 1))
    else
        print_error "FAIL  $1: got '$2', want '$3'"
        FAILED=$((FAILED + 1))
    fi
}

# login sets up box $1 as user $2 with token $3.
login() {
    box "$1" wcp set host "$URL" > /dev/null 2>&1
    box "$1" wcp set user "$2" > /dev/null 2>&1
    box "$1" wcp set token "$3"
}

# issue_token prints a fresh token for user $1, creating the user if
# needed.
issue_token() {
    local out
    if [[ -n "$SWCP" ]]; then
        out="$($SWCP --add-user "$1" 2>/dev/null || $SWCP --new-token "$1")"
    else
        out="$(box h server --add-user -data-dir "$H_DATA" "$1")"
    fi
    sed -n 's/^token: //p' <<< "$out"
}

# code_of pulls the first user/code[-key] token out of an upload's output.
code_of() {
    grep -v 'browser link' <<< "$1" |
        grep -oE '[a-z0-9_-]+/([ps][A-Za-z0-9]+|[0-9]+[a-z]+)(-[A-Za-z0-9]+)?' |
        head -1
}


# Setup

bash "$SB" reset > /dev/null
if [[ -z "$SWCP" ]]; then
    bash "$SB" host start > /dev/null || exit 1
fi
readonly LOG="$(cd "$HERE/../.." && pwd)/files/sandbox/sendrecv.log"
: > "$LOG"
ALICE="$(issue_token alice)"
BOB="$(issue_token bob)"
print_info "host $URL, tokens issued"


# Checks

check "a: wrong token rejected" fail login a alice wrongtoken
check "a: login as alice" ok login a alice "$ALICE"
check "b: login as bob" ok login b bob "$BOB"
check "a: generate a stored key" ok box a wcp set key

out="$(box a sh -c 'echo "perm from alice" | wcp -p -n' 2>&1)"
PERM="$(code_of "$out")"
expect_eq "a: -p upload gives an alice/p code" \
    "$([[ "$PERM" =~ ^alice/p[0-9]+$ ]] && echo yes)" yes
expect_eq "a: fetches own p code" "$(box a wcp . "$PERM" -n 2>/dev/null)" \
    "perm from alice"
check "b: refused alice's private p code" fail box b wcp . "$PERM" -n

out="$(box a sh -c 'echo "temp from alice" | wcp -n' 2>&1)"
TEMP="$(code_of "$out")"
expect_eq "a: fetches own temp code" "$(box a wcp . "$TEMP" -n 2>/dev/null)" \
    "temp from alice"
check "b: refused alice's temp code" fail box b wcp . "$TEMP" -n

out="$(box a sh -c 'echo "shared by alice" | wcp -w -n' 2>&1)"
SHARE="$(code_of "$out")"
echo "share code: $SHARE" >> "$LOG"
expect_eq "a: -w gives an s code with a key" \
    "$([[ "$SHARE" =~ ^alice/s[a-z0-9]{6}-[A-Za-z0-9]+$ ]] && echo yes)" yes
expect_eq "b: fetches alice's share" "$(box b wcp . "$SHARE" -n 2>/dev/null)" \
    "shared by alice"
check "b: share without its key does not decrypt" fail \
    box b wcp . "${SHARE%-*}" -n

out="$(box b sh -c 'echo "reply from bob" | wcp -w -n' 2>&1)"
REPLY="$(code_of "$out")"
expect_eq "a: fetches bob's share" "$(box a wcp . "$REPLY" -n 2>/dev/null)" \
    "reply from bob"

check "a: check perm lists the p code" ok sh -c \
    "bash '$SB' run a wcp check perm | grep -qE '^ *${PERM#alice/} '"
check "b: check perm sees none of alice's" fail sh -c \
    "bash '$SB' run b wcp check perm | grep -q 'stdin'"

head -c 3000000 /dev/urandom > "$HERE/../../files/sandbox/a/home/big.bin"
out="$(box a wcp -w -f -n big.bin 2>&1)"
BIG="$(code_of "$out")"
box b wcp . "$BIG" -n -o big.bin > /dev/null 2>&1
expect_eq "b: 3 MB file share arrives intact" \
    "$(cmp -s "$HERE/../../files/sandbox/a/home/big.bin" \
        "$HERE/../../files/sandbox/b/home/Downloads/big.bin" 2>/dev/null ||
       cmp -s "$HERE/../../files/sandbox/a/home/big.bin" \
        "$HERE/../../files/sandbox/b/home/wcp/big.bin" && echo same)" same


# Summary

[[ -z "$SWCP" ]] && bash "$SB" host stop > /dev/null
print_info "$PASSED passed, $FAILED failed — details in $LOG"
[[ "$FAILED" -eq 0 ]]
