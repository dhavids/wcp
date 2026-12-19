#!/bin/bash
# Promote dev into main: validates dev is clean and passing, then
# commits dev's tree onto main with *_test.go/DEV.md/build.go/tests
# stripped -- main ships code and the user-facing README only. Never
# pushes or releases on its own -- pass --push to also push main (and
# a release tag) to origin, and --release <version> to additionally
# cross-compile and publish a GitHub release the install scripts can
# fetch from. --only/--skip take comma-separated step names (check,
# test, docs, promote, push, release) to resume a failed run.
set -euo pipefail

readonly DEV_BRANCH="dev"
readonly MAIN_BRANCH="main"
readonly DIST_DIR="dist"
readonly PLATFORMS=(
    "linux amd64"
    "linux arm64"
    "darwin amd64"
    "darwin arm64"
    "windows amd64"
)

push=0
release_version=""
only=""
skip=""


# Logging

print_info() {
    echo "[info] $1"
}

print_error() {
    echo "[error] $1" >&2
}


# Argument parsing

while [[ $# -gt 0 ]]; do
    case "$1" in
        --push) push=1; shift ;;
        --release) release_version="$2"; shift 2 ;;
        --only) only="$2"; shift 2 ;;
        --skip) skip="$2"; shift 2 ;;
        *) print_error "unknown argument: $1"; exit 1 ;;
    esac
done

if [[ -n "$release_version" && "$push" -ne 1 ]]; then
    print_error "--release needs --push (a release publishes a pushed tag)"
    exit 1
fi

should_run() {
    local name="$1"
    if [[ -n "$only" ]]; then
        [[ ",$only," == *",$name,"* ]]
        return
    fi
    [[ -z "$skip" || ",$skip," != *",$name,"* ]]
}


# Steps

step_check() {
    local current_branch
    current_branch="$(git rev-parse --abbrev-ref HEAD)"
    if [[ "$current_branch" != "$DEV_BRANCH" ]]; then
        print_error "must be run from '$DEV_BRANCH' (currently on '$current_branch')"
        exit 1
    fi
    if [[ -n "$(git status --porcelain)" ]]; then
        print_error "'$DEV_BRANCH' has uncommitted changes"
        exit 1
    fi
}

step_test() {
    print_info "running go vet + go test..."
    go vet ./...
    go test ./...
}

step_docs() {
    print_info "checking README.md/DEV.md against the real CLI..."
    go run build.go --check
}

step_promote() {
    target_commit="$(git rev-parse --short HEAD)"
    print_info "promoting '$DEV_BRANCH' ($target_commit) into '$MAIN_BRANCH'"
    if git show-ref --verify --quiet "refs/heads/$MAIN_BRANCH"; then
        git checkout "$MAIN_BRANCH"
    else
        git checkout -b "$MAIN_BRANCH"
    fi
    git read-tree --reset -u "$DEV_BRANCH"
    git ls-files -- '*_test.go' 'DEV.md' 'build.go' 'tests/' | xargs -r git rm -q --
    git commit -q -m "Promote dev @ $target_commit"
}

step_push() {
    print_info "pushing '$MAIN_BRANCH' to origin"
    git push origin "$MAIN_BRANCH"
}

step_release() {
    if ! command -v gh &> /dev/null; then
        print_error "gh CLI not found -- install it to publish releases"
        exit 1
    fi

    print_info "tagging $release_version on '$MAIN_BRANCH'"
    git tag "$release_version"
    git push origin "$release_version"

    rm -rf "$DIST_DIR"
    mkdir -p "$DIST_DIR"
    local platform goos goarch out
    for platform in "${PLATFORMS[@]}"; do
        read -r goos goarch <<< "$platform"
        out="$DIST_DIR/wcp_${goos}_${goarch}"
        [[ "$goos" == "windows" ]] && out="$out.exe"
        print_info "building $out"
        CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -o "$out" ./client
    done
    (cd "$DIST_DIR" && sha256sum wcp_* > checksums.txt)

    print_info "publishing release $release_version"
    gh release create "$release_version" "$DIST_DIR"/* \
        --title "$release_version" --notes "wcp $release_version"
}


# Run

should_run check && step_check
should_run test && step_test
should_run docs && step_docs
should_run promote && step_promote
if [[ "$push" -eq 1 ]]; then
    should_run push && step_push
else
    print_info "done locally -- pass --push to also push '$MAIN_BRANCH' to origin"
fi
if [[ -n "$release_version" ]]; then
    should_run release && step_release
fi

git checkout "$DEV_BRANCH" > /dev/null
