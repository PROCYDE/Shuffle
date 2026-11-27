#!/usr/bin/env bash
# apply-pin.sh COMMIT REPO  (run by update-pins.sh inside a rebase) replace
# shuffle-shared by the PROCYDE fork at COMMIT and commit.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
commit=$1 dir=$2
case $dir in
  shuffle) mods="backend/go-app functions/onprem/worker" ;;
  *) mods="." ;;
esac
for m in $mods; do
  "$here/go.sh" "$PWD" sh -c "cd $m && GOWORK=off GOFLAGS=-mod=mod go mod edit -replace github.com/shuffle/shuffle-shared=github.com/PROCYDE/shuffle-shared@$commit && GOWORK=off GOFLAGS=-mod=mod go mod tidy"
done
git commit -q -a -s -m "procyde: build against the PROCYDE shuffle-shared fork" \
  -m "Points the shuffle-shared module at the PROCYDE fork ($(echo "$commit" | cut -c1-12)) via a replace directive. Recreated by procyde/update-pins.sh." \
  -m "Fork-Listing: hidden"
