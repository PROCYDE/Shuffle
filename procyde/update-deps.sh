#!/usr/bin/env bash
# update-deps.sh [--severity LIST]  raise Go dependencies with fixable
# vulnerabilities in the procyde/deps commit of every stack.
#
# Trivy scans every Go module (default: HIGH,CRITICAL; unfixed ones are
# ignored). For each finding the module is raised to the lowest version that
# fixes it, inside the existing procyde/deps commit: no new commit, no new
# branch. Above the commit the pin is recreated (same shuffle-shared commit
# as before), so commits above the pin still never touch go.mod. Repositories
# without findings are not touched. Nothing is pushed; publish.sh does that.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
severity=HIGH,CRITICAL
[[ ${1:-} == --severity ]] && { severity=${2:?}; shift 2; }
command -v trivy >/dev/null || die "trivy not found (run inside devenv shell)"

modules() { # repo dir -> module directories
  case $1 in
    shuffle) echo "backend/go-app functions/onprem/worker" ;;
    *) echo "." ;;
  esac
}

changed=()
for s in "${STACKS[@]}"; do
  IFS='|' read -r dir base top pin_after <<<"$s"
  repo="$WS/$dir"
  [[ -z $(git -C "$repo" status --porcelain --untracked-files=no) ]] || die "$dir has uncommitted changes"
  git -C "$repo" rev-parse -q --verify procyde/deps >/dev/null || { echo "== $dir: no procyde/deps, skipped"; continue; }
  git -C "$repo" checkout -q "$top"
  mods=$(modules "$dir")
  # Scan the top of the stack first and leave the repository alone if there
  # is nothing to raise: rewriting it would only change every hash.
  if ! (cd "$repo" && python3 "$here/deps-bump.py" --check --severity "$severity" $mods); then
    echo "== $dir: nothing to raise"
    continue
  fi
  echo "== $dir: raising dependencies in procyde/deps"
  deps=$(git -C "$repo" rev-parse --short procyde/deps)
  pin_cmd=""
  if [[ $pin_after != - ]]; then
    # Recreate the pin for the shuffle-shared commit it points at now.
    first=${mods%% *}
    pinned=$(grep -h -m1 "=> github.com/PROCYDE/shuffle-shared" "$repo/$first/go.mod" | grep -o '[0-9a-f]\{12\}$')
    pinned=$(git -C "$WS/shuffle-shared" rev-parse "$pinned")
    pin_cmd="$here/apply-pin.sh $pinned $dir"
  fi
  GIT_SEQUENCE_EDITOR="python3 $here/deps-todo.py $deps '$here/deps-bump.py --amend --severity $severity $mods' '$pin_cmd'" \
    git -C "$repo" rebase -q -i --update-refs "upstream/$base" \
    || die "rebase of $dir stopped: resolve, 'git rebase --continue', run again"
  "$here/check-stack.sh" "$repo" "upstream/$base" || die "a commit of $dir does not build after raising dependencies"
  changed+=("$dir")
done
if [[ ${#changed[@]} -gt 0 ]]; then
  echo "raised dependencies in: ${changed[*]}. Publish with procyde/publish.sh"
else
  echo "no fixable $severity vulnerabilities"
fi
