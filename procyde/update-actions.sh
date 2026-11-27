#!/usr/bin/env bash
# update-actions.sh  raise the actions of the fork's own workflows to their
# newest release inside the procyde/tooling commit.
#
# pinact resolves every `uses:` in .github/workflows/procyde-*.yml to the
# commit of the newest release (pinned by SHA, the version as a comment).
# The change is folded into procyde/tooling, the commit that owns these
# workflows: no new commit, no new branch. Nothing is pushed; review the
# diff and the release notes of the actions, then publish.sh. GITHUB_TOKEN
# or GH_TOKEN raises the GitHub API rate limit.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
command -v pinact >/dev/null || die "pinact not found (run inside devenv shell)"
[[ -n ${GITHUB_TOKEN:-} ]] || export GITHUB_TOKEN=${GH_TOKEN:-}

repo="$WS/shuffle"
[[ -z $(git -C "$repo" status --porcelain --untracked-files=no) ]] || die "shuffle has uncommitted changes"
git -C "$repo" checkout -q nightly
cd "$repo"
# Releases younger than a week are skipped: a compromised release is
# usually found and pulled within days.
pinact run --update --min-age "${PINACT_MIN_AGE:-7}" .github/workflows/procyde-*.yml
if git diff --quiet; then
  echo "actions are up to date"
  exit 0
fi
git --no-pager diff --stat
git commit -q -a --fixup=procyde/tooling
GIT_SEQUENCE_EDITOR=true git rebase -q -i --autosquash --update-refs upstream/nightly \
  || die "rebase stopped: resolve, 'git rebase --continue'"
echo "raised actions in procyde/tooling; review with 'git show procyde/tooling -- .github/workflows', publish with procyde/publish.sh"
