#!/usr/bin/env bash
# check-stack.sh REPO BASE  build every commit of BASE..HEAD on its own.
#
# Commits below the shuffle-shared pin commit build standalone (against the
# shuffle-shared version their go.mod names). The pin commit and everything
# above it build in the workspace (go.work) against the local shuffle-shared,
# because after a rebase the pin still names the previously pushed commit.
# -mod=mod because upstream's go.sum files are not always complete (its
# Dockerfiles run go mod tidy).
#
# A commit whose content (tree) already built with the same Go version, and
# in the workspace against the same shuffle-shared, is not built again
# (".git/procyde-built"); a rebase that changes nothing upstream therefore
# costs no builds. CHECK_STACK_NO_CACHE=1 builds everything.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
repo=$(cd "$1" && pwd); base=$2
name=$(basename "$repo")
fail=0

modules() { git -C "$1" ls-files "go.mod" "*/go.mod" | grep -v '/integration/' | xargs -rn1 dirname | sort -u | tr '\n' ' '; }

build_standalone() { # worktree
  local mods; mods=$(modules "$1")
  "$here/go.sh" "$1" sh -c "for m in $mods; do (cd \$m && GOWORK=off GOFLAGS='-mod=mod -buildvcs=false' go build ./... 2>&1) || exit 1; done"
}

build_workspace() { # commit; checks it out in the workspace itself
  git -C "$repo" checkout -q --detach "$1"
  local mods; mods=$(modules "$repo")
  "$here/go.sh" "$WS" sh -c "for m in $mods; do (cd $name/\$m && GOFLAGS=-buildvcs=false go build ./... 2>&1) || exit 1; done"
}

orig=$(git -C "$repo" symbolic-ref -q --short HEAD || git -C "$repo" rev-parse HEAD)
cache="$(git -C "$repo" rev-parse --path-format=absolute --git-common-dir)/procyde-built"
touch "$cache"
gover=$("$here/go.sh" "$repo" go env GOVERSION)
shared_state() { # shuffle-shared content the workspace builds against, "" if uncommitted changes
  [[ -z $(git -C "$WS/shuffle-shared" status --porcelain --untracked-files=no) ]] && git -C "$WS/shuffle-shared" rev-parse 'HEAD^{tree}'
}
wt=$(mktemp -d)
git -C "$repo" worktree add -q --detach "$wt" HEAD
pinned=false
for c in $(git -C "$repo" rev-list --reverse "$base"..HEAD); do
  subject=$(git -C "$repo" log -1 --format=%s "$c")
  [[ $subject == "procyde: build against the PROCYDE shuffle-shared fork" && -f $WS/go.work ]] && pinned=true
  key="$gover $(git -C "$repo" rev-parse "$c^{tree}")"
  if $pinned; then key="$key ws $(shared_state)"; [[ $key == *" ws " ]] && key=; fi
  if [[ -n $key && ${CHECK_STACK_NO_CACHE:-} != 1 ]] && grep -qxF "$key" "$cache"; then
    r=ok; mode=$($pinned && echo ws || true); out=
    printf '%-4s %-2s %s (built before)\n' "$r" "$mode" "$(echo "${c:0:8} $subject" | cut -c1-80)"
    continue
  fi
  if $pinned; then
    out=$(build_workspace "$c" 2>&1) && r=ok || r=FAIL; mode=ws
  else
    git -C "$wt" checkout -q -f "$c"
    out=$(build_standalone "$wt" 2>&1) && r=ok || r=FAIL; mode=
  fi
  [[ $r == FAIL ]] && fail=1
  [[ $r == ok && -n $key ]] && echo "$key" >>"$cache"
  printf '%-4s %-2s %s\n' "$r" "$mode" "$(echo "${c:0:8} $subject" | cut -c1-90)"
  [[ $r == FAIL ]] && echo "$out" | grep -v '^go: ' | head -5 | sed 's/^/       /'
done
git -C "$repo" worktree remove --force "$wt"
git -C "$repo" checkout -q "$orig"
exit $fail
