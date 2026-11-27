#!/usr/bin/env bash
# update-overview.sh  regenerate the overview of the fork changes in
# ../README.md and put it into the procyde/tooling commit. Pushes nothing.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
if ! "$here/fork_status.py" --write; then
  echo "warning: README overview not updated (GitHub API not reachable); run procyde/update-overview.sh later" >&2
  git -C "$WS/shuffle" checkout -q -- README.md
  exit 0
fi
if [[ -n $(git -C "$WS/shuffle" status --porcelain README.md) ]]; then
  git -C "$WS/shuffle" commit -q --fixup=procyde/tooling README.md
  GIT_SEQUENCE_EDITOR=true git -C "$WS/shuffle" rebase -q -i --autosquash --update-refs upstream/nightly
fi
