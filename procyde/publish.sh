#!/usr/bin/env bash
# publish.sh  push the stacks after sync-upstream.sh: shuffle-shared first,
# then pin it in orborus and Shuffle and push those. Every fork branch and
# its procyde/* topic branches are pushed with --force-with-lease.
#
# Every published state gets an annotated tag procyde/YEAR.MONTH.N (e.g.
# procyde/2026.11.0, then procyde/2026.11.1) in all three repositories. The
# version is valid SemVer (no leading zeros), so image builds can use it as
# their version and tools sort it correctly. Tags are never moved: they keep
# every published stack reachable after later force pushes, and builds refer
# to them, so it stays traceable which fork version an image contains. The
# tag message records the date, the upstream base and the commits on top.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
# the next free version of this month, the same in all three repositories
month=$(date +%Y).$(date +%-m)
exists() {
  git -C "$WS/shuffle" rev-parse -q --verify "refs/tags/$1" >/dev/null ||
    git -C "$WS/shuffle" ls-remote --exit-code --tags origin "refs/tags/$1" >/dev/null 2>&1
}
n=0
while exists "procyde/$month.$n"; do n=$((n + 1)); done
tag="procyde/$month.$n"

push() { # dir fork-branch
  local repo="$WS/$1" branches base
  branches=$(git -C "$repo" for-each-ref --format='%(refname:short)' refs/heads/procyde refs/heads/backport)
  base=$(grep "^$1|" <(printf '%s\n' "${STACKS[@]}") | cut -d'|' -f2)
  git -C "$repo" push -q --force-with-lease origin "$2" $branches
  # Topics merged upstream were removed locally by sync-upstream.sh.
  git -C "$repo" fetch -q --prune origin
  for b in $(git -C "$repo" for-each-ref --format='%(refname:lstrip=3)' refs/remotes/origin/procyde refs/remotes/origin/backport); do
    if ! git -C "$repo" rev-parse -q --verify "refs/heads/$b" >/dev/null; then
      git -C "$repo" push -q origin --delete "$b" && echo "removed $1 $b on GitHub (no longer a topic)"
    fi
  done
  git -C "$repo" tag -a "$tag" "$2" -F - <<MSG
$tag ($(date +%F))

Upstream $base: $(git -C "$repo" rev-parse --short "upstream/$base") $(git -C "$repo" log -1 --format=%s "upstream/$base")

$(git -C "$repo" log --reverse --format='%h %s' "upstream/$base..$2")
MSG
  git -C "$repo" push -q origin "refs/tags/$tag"
  echo "pushed $1 $2 ($(git -C "$repo" rev-parse --short "$2"))"
}

# Upstream's workflows must not run in the forks: disable them before the
# push, and again afterwards for workflows that arrived with this update.
"$here/disable-upstream-workflows.sh"

# Topics may have changed since sync-upstream.sh.
"$here/update-overview.sh"

push shuffle-shared main
"$here/update-pins.sh" main
"$here/check-stack.sh" "$WS/shuffle-orborus" upstream/main >/dev/null || die "orborus does not build with the new pin"
push shuffle-orborus main
push shuffle nightly
"$here/disable-upstream-workflows.sh"
