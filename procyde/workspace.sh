#!/usr/bin/env bash
# workspace.sh DIR  clone the three forks into DIR and write a go.work.
set -euo pipefail
ws=${1:?usage: workspace.sh DIR}
mkdir -p "$ws" && cd "$ws"
clone() { # dir fork upstream
  [[ -d $1 ]] || git clone -q "https://github.com/$2.git" "$1"
  git -C "$1" remote get-url upstream >/dev/null 2>&1 || git -C "$1" remote add upstream "https://github.com/$3.git"
  git -C "$1" fetch -q --all
  git -C "$1" config rerere.enabled true
  git -C "$1" config rebase.updateRefs true
  # local branches for the topics, so rebases keep them up to date
  for b in $(git -C "$1" for-each-ref --format='%(refname:lstrip=3)' refs/remotes/origin/procyde refs/remotes/origin/backport); do
    git -C "$1" branch -f "$b" "origin/$b" >/dev/null 2>&1 || true
  done
}
clone shuffle PROCYDE/Shuffle Shuffle/Shuffle
clone shuffle-shared PROCYDE/shuffle-shared Shuffle/shuffle-shared
clone shuffle-orborus PROCYDE/shuffle-orborus Shuffle/orborus
cat > go.work <<'GOWORK'
go 1.26.0

use (
	./shuffle/backend/go-app
	./shuffle/functions/onprem/worker
	./shuffle-orborus
	./shuffle-shared
)
GOWORK
echo "workspace ready in $ws"
