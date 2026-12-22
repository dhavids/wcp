#!/bin/bash
# Promote the dev tip into main without checking main out: builds the
# export-filtered tree of dev (.gitattributes export-ignore drops tests
# and dev-only docs), and records it on main as a merge of main's tip and
# the dev commit, reusing the dev commit's subject. Previews by default.
#
#   bash promote.sh                      preview what main would change
#   bash promote.sh --apply              promote (no-op when nothing changed)
#   bash promote.sh --reapply            redo the unpushed promotions as one
#   bash promote.sh --apply --push       also push dev and main
#   bash promote.sh --apply --push --release v0.1.0|patch|minor|major
#                                        also tag main and push the tag,
#                                        which starts the release workflow
#   bash promote.sh --beta [--push]      tag dev's tip as the next beta
#                                        (v0.1.2-beta.1, …) and push only
#                                        the tag: a pre-release for test
#                                        machines; main is untouched
set -euo pipefail

readonly DEV_BRANCH="dev"
readonly MAIN_BRANCH="main"
readonly REMOTE="origin"
# Dev's README and scripts link to dev's own files; main's link to main's
readonly DEV_LINK="raw.githubusercontent.com/dhavids/wcp/dev/"
readonly MAIN_LINK="raw.githubusercontent.com/dhavids/wcp/main/"
readonly DEV_TARBALL="dhavids/wcp/archive/refs/heads/dev.tar.gz"
readonly MAIN_TARBALL="dhavids/wcp/archive/refs/heads/main.tar.gz"

apply=0
reapply=0
push=0
release=""
beta=0
message=""
only=""
skip=""
tree=""
dev_commit=""


# Logging

print_info() {
    echo "[info] $1"
}

print_error() {
    echo "[error] $1" >&2
}


# Helpers

should_run() {
    local name="$1"
    if [[ -n "$only" ]]; then
        [[ ",$only," == *",$name,"* ]]
        return
    fi
    [[ -z "$skip" || ",$skip," != *",$name,"* ]]
}

# main_tip prints main's commit, or nothing before the first promotion.
main_tip() {
    git rev-parse -q --verify "refs/heads/$MAIN_BRANCH" || true
}

# unpushed prints main's first-parent commits missing from the remote's
# main, newest first; nothing when main was never pushed.
unpushed() {
    local tip
    tip="$(main_tip)"
    [[ -z "$tip" ]] && return
    if git rev-parse -q --verify "refs/remotes/$REMOTE/$MAIN_BRANCH" > /dev/null; then
        git rev-list --first-parent "$REMOTE/$MAIN_BRANCH..$MAIN_BRANCH"
    else
        git rev-list --first-parent "$MAIN_BRANCH"
    fi
}

# reapply_base prints the commit under main's unpushed promotions,
# refusing when any of them is not a promotion merge.
reapply_base() {
    local pending commit oldest=""
    pending="$(unpushed)"
    if [[ -z "$pending" ]]; then
        print_error "nothing to reapply: main has no unpushed promotions"
        exit 1
    fi
    for commit in $pending; do
        if [[ "$(git show -s --format=%P "$commit" | wc -w)" -ne 2 ]]; then
            print_error "${commit:0:12} on main is not a promotion merge"
            exit 1
        fi
        oldest="$commit"
    done
    git rev-parse -q --verify "$oldest^1" || true
}

# filtered_tree prints the tree id of dev's export-filtered contents, with
# links to dev's raw files and tarball pointed at main's.
filtered_tree() {
    local work git_dir
    work="$(mktemp -d)"
    git_dir="$(git rev-parse --absolute-git-dir)"
    git archive --format=tar "$dev_commit" | tar -x -C "$work"
    grep -rlIZ -e "$DEV_LINK" -e "$DEV_TARBALL" "$work" |
        xargs -0 -r sed -i -e "s#$DEV_LINK#$MAIN_LINK#g" \
            -e "s#$DEV_TARBALL#$MAIN_TARBALL#g"
    (cd "$work" && GIT_DIR="$git_dir" GIT_WORK_TREE="$work" \
        GIT_INDEX_FILE="$work.index" git add -A -f . &&
        GIT_DIR="$git_dir" GIT_INDEX_FILE="$work.index" git write-tree)
    rm -rf "$work" "$work.index"
}

# all_tags prints every v* tag, local or remote, once each.
all_tags() {
    { git tag -l 'v*'; git ls-remote --tags --refs "$REMOTE" 'v*' |
        sed 's#.*refs/tags/##'; } | sort -uV
}

# next_tag turns patch|minor|major into the next version after the
# newest released v* tag (betas don't count), or echoes an explicit tag.
next_tag() {
    local latest major minor patch
    case "$1" in
        patch|minor|major) ;;
        *) echo "$1"; return ;;
    esac
    latest="$(all_tags | grep -v -- - | tail -1)"
    latest="${latest:-v0.0.0}"
    IFS=. read -r major minor patch <<< "${latest#v}"
    case "$1" in
        major) echo "v$((major + 1)).0.0" ;;
        minor) echo "v$major.$((minor + 1)).0" ;;
        patch) echo "v$major.$minor.$((patch + 1))" ;;
    esac
}

# beta_tag prints the next beta of the next patch release: v0.1.2-beta.3
# after v0.1.2-beta.2.
beta_tag() {
    local base count
    base="$(next_tag patch)"
    count="$(all_tags | grep -c -- "^$base-beta\." || true)"
    echo "$base-beta.$((count + 1))"
}


# Steps

step_check() {
    if [[ "$(git rev-parse --abbrev-ref HEAD)" != "$DEV_BRANCH" ]]; then
        print_error "run from '$DEV_BRANCH'"
        exit 1
    fi
    if [[ -n "$(git status --porcelain)" ]]; then
        print_error "'$DEV_BRANCH' has uncommitted changes"
        exit 1
    fi
    git fetch -q "$REMOTE" || print_error "could not fetch $REMOTE, using cached refs"
}

# require_go puts Go on PATH from ~/sdk/go when it isn't already there.
require_go() {
    command -v go &> /dev/null && return
    if [[ -x "$HOME/sdk/go/bin/go" ]]; then
        export PATH="$PATH:$HOME/sdk/go/bin"
        return
    fi
    print_error "go not found on PATH or in ~/sdk/go/bin"
    exit 1
}

step_test() {
    require_go
    print_info "running go vet + go test"
    go vet ./...
    go test ./...
}

step_docs() {
    require_go
    print_info "checking README.md/DEV.md against the real CLI"
    go run build.go --check
}

step_promote() {
    local base new subject
    dev_commit="$(git rev-parse "$DEV_BRANCH")"
    tree="$(filtered_tree)"
    base="$(main_tip)"
    [[ "$reapply" -eq 1 ]] && base="$(reapply_base)"

    print_info "dev ${dev_commit:0:12} -> $MAIN_BRANCH ${base:0:12}"
    if [[ -n "$base" ]] && [[ "$tree" == "$(git rev-parse "$base^{tree}")" ]] &&
        [[ "$reapply" -eq 0 ]]; then
        print_info "no release file changes, main already matches dev"
        return
    fi
    if [[ -n "$base" ]]; then
        git diff --stat "$base" "$tree" | tail -20
    else
        print_info "first promotion: main starts from dev's filtered tree"
    fi
    if [[ "$apply" -eq 0 ]]; then
        print_info "preview only -- run with --apply to promote"
        return
    fi
    # Stacking on unpushed promotions hides which one changed what
    if [[ "$reapply" -eq 0 ]] && [[ -n "$(unpushed)" ]] &&
        git rev-parse -q --verify "refs/remotes/$REMOTE/$MAIN_BRANCH" > /dev/null; then
        print_error "main has unpushed promotions: push them first, or redo them"
        print_error "as one with --reapply"
        exit 1
    fi

    subject="${message:-$(git log -1 --format=%s "$dev_commit")}"
    if [[ -n "$base" ]]; then
        new="$(git commit-tree "$tree" -p "$base" -p "$dev_commit" -m "$subject")"
    else
        new="$(git commit-tree "$tree" -p "$dev_commit" -m "$subject")"
    fi
    git update-ref "refs/heads/$MAIN_BRANCH" "$new"
    print_info "promoted: $MAIN_BRANCH is now ${new:0:12} ($subject)"
}

step_push() {
    print_info "pushing $DEV_BRANCH and $MAIN_BRANCH to $REMOTE"
    git push "$REMOTE" "$DEV_BRANCH" "$MAIN_BRANCH"
}

step_beta() {
    local tag
    tag="$(beta_tag)"
    print_info "$DEV_BRANCH $(git rev-parse --short "$DEV_BRANCH") -> beta $tag"
    if [[ "$push" -eq 0 ]]; then
        print_info "preview only -- run with --beta --push to tag and push it"
        return
    fi
    git tag "$tag" "$DEV_BRANCH"
    git push "$REMOTE" "$tag"
    print_info "pushed beta $tag -- the workflow builds a pre-release:"
    print_info "  https://github.com/dhavids/wcp/actions"
    print_info "test machines take it with: wcp --update --beta"
}

step_release() {
    local tag="$release"
    git tag "$tag" "$MAIN_BRANCH"
    git push "$REMOTE" "$tag"
    print_info "released $tag -- the workflow is building it:"
    print_info "  https://github.com/dhavids/wcp/actions"
}


# Argument parsing

while [[ $# -gt 0 ]]; do
    case "$1" in
        --apply) apply=1; shift ;;
        --reapply) apply=1; reapply=1; shift ;;
        --push) push=1; shift ;;
        --release) release="$2"; shift 2 ;;
        --beta) beta=1; shift ;;
        --message) message="$2"; shift 2 ;;
        --only) only="$2"; shift 2 ;;
        --skip) skip="$2"; shift 2 ;;
        *) print_error "unknown argument: $1"; exit 1 ;;
    esac
done

if [[ "$beta" -eq 1 ]] && { [[ "$apply" -eq 1 ]] || [[ -n "$release" ]]; }; then
    print_error "--beta tags dev on its own: no --apply or --release with it"
    exit 1
fi
if [[ "$push" -eq 1 ]] && [[ "$apply" -eq 0 ]] && [[ "$beta" -eq 0 ]]; then
    print_error "--push needs --apply (or --reapply)"
    exit 1
fi
if [[ -n "$release" ]] && [[ "$push" -eq 0 ]]; then
    print_error "--release needs --push (a release publishes a pushed tag)"
    exit 1
fi
if [[ -n "$release" ]]; then
    release="$(next_tag "$release")"
    if [[ ! "$release" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
        print_error "--release needs vX.Y.Z or patch|minor|major, got '$release'"
        exit 1
    fi
    if git rev-parse -q --verify "refs/tags/$release" > /dev/null ||
        [[ -n "$(git ls-remote --tags "$REMOTE" "refs/tags/$release")" ]]; then
        print_error "tag $release already exists"
        exit 1
    fi
fi


# Run

should_run check && step_check
if [[ "$beta" -eq 1 ]]; then
    if [[ "$push" -eq 1 ]]; then
        should_run test && step_test
        should_run docs && step_docs
    fi
    step_beta
    exit 0
fi
if [[ "$apply" -eq 1 ]]; then
    should_run test && step_test
    should_run docs && step_docs
fi
should_run promote && step_promote
if [[ "$push" -eq 1 ]]; then
    should_run push && step_push
fi
if [[ -n "$release" ]]; then
    should_run release && step_release
fi
