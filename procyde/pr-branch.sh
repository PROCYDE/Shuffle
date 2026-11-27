#!/usr/bin/env bash
# pr-branch.sh REPO TOPIC  create pr/TOPIC: the topic commit on top of upstream,
# ready to be pushed for an upstream pull request.
set -euo pipefail
. "$(dirname "$0")/lib.sh"
repo="$WS/$1"; topic=$2
base=$(grep "^$1|" <(printf '%s\n' "${STACKS[@]}") | cut -d'|' -f2)
git -C "$repo" fetch -q upstream
git -C "$repo" branch -f "pr/$topic" "upstream/$base"
git -C "$repo" checkout -q "pr/$topic"
git -C "$repo" cherry-pick "procyde/$topic" || die "conflict: the topic depends on other topics, resolve by hand"
echo "pr/$topic is ready in $1"
