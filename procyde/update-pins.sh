#!/usr/bin/env bash
# update-pins.sh [COMMIT]  point backend, worker and orborus at a pushed
# shuffle-shared commit (default: the local main). The pin commit
# (procyde/pin-shared) is recreated at its place in each stack, see lib.sh.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
commit=$(git -C "$WS/shuffle-shared" rev-parse "${1:-main}")
git -C "$WS/shuffle-shared" fetch -q origin
git -C "$WS/shuffle-shared" branch -r --contains "$commit" | grep -q 'origin/' || die "push $commit to PROCYDE/shuffle-shared first"

for s in "${STACKS[@]}"; do
  IFS='|' read -r dir base top after <<<"$s"
  [[ $after == - ]] && continue
  repo="$WS/$dir"
  [[ -z $(git -C "$repo" status --porcelain) ]] || die "$dir has uncommitted changes"
  git -C "$repo" checkout -q "$top"
  if [[ -n $after ]]; then anchor=$(git -C "$repo" rev-parse --short "$after"); else anchor=""; fi
  # Already pinned to this commit, right after the anchor: leave the stack
  # alone, rewriting it would only change every hash above the pin.
  if git -C "$repo" rev-parse -q --verify procyde/pin-shared >/dev/null &&
    [[ $(git -C "$repo" rev-parse procyde/pin-shared~1) == $(git -C "$repo" rev-parse "${after:-upstream/$base}") ]] &&
    git -C "$repo" merge-base --is-ancestor procyde/pin-shared "$top"; then
    pins=$(git -C "$repo" grep -h "=> github.com/PROCYDE/shuffle-shared" procyde/pin-shared -- '*go.mod' || true)
    if [[ -n $pins ]] && ! grep -qv -- "-${commit:0:12}$" <<<"$pins"; then
      echo "$dir is already pinned to ${commit:0:12}"
      continue
    fi
  fi
  # Drop the old pin commit and insert a fresh one after the anchor.
  GIT_SEQUENCE_EDITOR="python3 $here/place-pin.py '$anchor' '$here/apply-pin.sh $commit $dir'" \
    git -C "$repo" rebase -q -i --update-refs "upstream/$base" || die "rebase of $dir stopped"
done
echo "pinned shuffle-shared $commit"
