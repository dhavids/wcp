#!/bin/bash
# Installs wcp (and the wcpc/wcpp/wcpv aliases) from a GitHub release —
# Linux and macOS. Usage: curl -fsSL <raw-url>/install.sh | bash
# Env overrides: WCP_VERSION (default: latest; beta for the newest beta),
# WCP_INSTALL_DIR
set -euo pipefail

readonly REPO="dhavids/wcp"
readonly ALIASES=(wcpc wcpp wcpv)

version="${WCP_VERSION:-latest}"
install_dir="${WCP_INSTALL_DIR:-$HOME/.local/bin}"


# Logging

print_info() {
    echo "[INFO] $1"
}

print_error() {
    echo "[ERROR] $1" >&2
}


# Argument parsing

while [[ $# -gt 0 ]]; do
    case "$1" in
        --version) version="$2"; shift 2 ;;
        --beta) version="beta"; shift ;;
        --dir) install_dir="$2"; shift 2 ;;
        -h|--help)
            echo "Usage: install.sh [--version <tag> | --beta] [--dir <path>]"
            exit 0
            ;;
        *) print_error "unknown argument: $1"; exit 1 ;;
    esac
done


# Steps

step_detect_platform() {
    local os_raw arch_raw
    os_raw="$(uname -s)"
    arch_raw="$(uname -m)"

    case "$os_raw" in
        Linux) os="linux" ;;
        Darwin) os="darwin" ;;
        *) print_error "unsupported OS: $os_raw"; exit 1 ;;
    esac

    case "$arch_raw" in
        x86_64|amd64) arch="amd64" ;;
        arm64|aarch64) arch="arm64" ;;
        *) print_error "unsupported architecture: $arch_raw"; exit 1 ;;
    esac

    asset="wcp_${os}_${arch}"
}

step_resolve_tag() {
    if [[ "$version" == "beta" ]]; then
        # The highest version, betas included: GitHub's list is not in
        # version order. A ~ sorts a beta before its release.
        tag="$(curl -fsSL "https://api.github.com/repos/$REPO/releases?per_page=100" |
            sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' |
            sed 's/-/~/' | sort -V | tail -1 | sed 's/~/-/')"
        if [[ -z "$tag" ]]; then
            print_error "no published release found for $REPO"
            exit 1
        fi
        return
    fi
    if [[ "$version" != "latest" ]]; then
        tag="$version"
        return
    fi
    # /releases/latest redirects to /releases/tag/<tag>, no API call needed
    local target
    target="$(curl -fsSI -o /dev/null -w '%{redirect_url}' \
        "https://github.com/$REPO/releases/latest")"
    tag="${target##*/releases/tag/}"
    if [[ "$tag" == "$target" ]] || [[ -z "$tag" ]]; then
        print_error "no published release found for $REPO"
        exit 1
    fi
}

step_download() {
    local base="https://github.com/$REPO/releases/download/$tag"
    workdir="$(mktemp -d)"
    print_info "downloading $asset @ $tag"
    curl -fsSL -o "$workdir/$asset" "$base/$asset"
    curl -fsSL -o "$workdir/checksums.txt" "$base/checksums.txt"
}

step_verify() {
    local expected actual
    expected="$(grep " $asset\$" "$workdir/checksums.txt" | cut -d' ' -f1)"
    if [[ -z "$expected" ]]; then
        print_error "no checksum entry for $asset in checksums.txt"
        exit 1
    fi
    actual="$(sha256sum "$workdir/$asset" | cut -d' ' -f1)"
    if [[ "$expected" != "$actual" ]]; then
        print_error "checksum mismatch for $asset (got $actual, want $expected)"
        exit 1
    fi
}

step_install() {
    mkdir -p "$install_dir"
    install -m 0755 "$workdir/$asset" "$install_dir/wcp"
    local name
    for name in "${ALIASES[@]}"; do
        ln -sf "$install_dir/wcp" "$install_dir/$name"
    done
    rm -rf "$workdir"
    print_info "installed wcp + ${ALIASES[*]} to $install_dir"
}

step_check_path() {
    case ":$PATH:" in
        *":$install_dir:"*) return ;;
    esac
    local profile line answer
    profile="$(shell_profile)"
    line="export PATH=\"$install_dir:\$PATH\"  # added by the wcp installer"
    if [[ -f "$profile" ]] && grep -qF "$line" "$profile"; then
        print_info "$install_dir is in $profile already - open a new terminal"
        return
    fi
    # curl | bash feeds the script on stdin, so ask on the terminal itself
    if ! { exec 3<>/dev/tty; } 2>/dev/null; then
        print_info "$install_dir is not on PATH - add this to your shell profile:"
        echo "  export PATH=\"$install_dir:\$PATH\""
        return
    fi
    printf "[INFO] Add %s to your PATH in %s? [Y/n] " "$install_dir" "$profile" >&3
    read -r answer <&3 || answer="n"
    exec 3>&-
    # tr, not ${answer,,}: macOS still ships bash 3.2
    case "$(printf %s "$answer" | tr '[:upper:]' '[:lower:]')" in
        ""|y|yes)
            printf "\n%s\n" "$line" >> "$profile"
            print_info "added to $profile - open a new terminal, or run:"
            echo "  source $profile"
            ;;
        *)
            print_info "left PATH alone - to add it yourself, put this in $profile:"
            echo "  export PATH=\"$install_dir:\$PATH\""
            ;;
    esac
}

# shell_profile prints the startup file of the user's login shell.
shell_profile() {
    case "$(basename "${SHELL:-}")" in
        zsh) echo "$HOME/.zshrc" ;;
        bash) echo "$HOME/.bashrc" ;;
        *) echo "$HOME/.profile" ;;
    esac
}

# Run

step_detect_platform
step_resolve_tag
step_download
step_verify
step_install
step_check_path
