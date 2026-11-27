#!/usr/bin/env bash
# sync-upstream.sh [--integration]
# Rebase every PROCYDE stack onto the latest upstream, refresh the memcache
# backport, build every commit, build backend/worker/orborus against the
# local shuffle-shared and run the tests. Nothing is pushed.
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
integration=false; [[ ${1:-} == --integration ]] && integration=true

for s in "${STACKS[@]}"; do
  IFS='|' read -r dir base top _ <<<"$s"
  repo="$WS/$dir"
  [[ -z $(git -C "$repo" status --porcelain) ]] || die "$dir has uncommitted changes"
  git -C "$repo" fetch -q upstream
  git -C "$repo" checkout -q "$top"
  echo "== $dir: rebasing $top onto upstream/$base"
  if [[ $dir == shuffle-shared ]]; then
    git -C "$repo" fetch -q upstream memcache
    # Skip when neither upstream branch moved: regenerating the backport
    # would only give every commit a new hash.
    if git -C "$repo" merge-base --is-ancestor "upstream/$base" "$top" &&
      git -C "$repo" log -1 --format=%B backport/memcache | grep -q "upstream/memcache ($(git -C "$repo" rev-parse --short upstream/memcache))"; then
      echo "   up to date"
    else
      GIT_SEQUENCE_EDITOR="sed -i -E 's#^pick [0-9a-f]+ backport: memcache.*#exec $here/refresh-memcache-backport.sh#'" \
        git -C "$repo" rebase -i --update-refs "upstream/$base" \
        || die "rebase of $dir stopped: resolve, 'git rebase --continue', run again"
    fi
  else
    git -C "$repo" rebase --update-refs "upstream/$base" \
      || die "rebase of $dir stopped: resolve, 'git rebase --continue', run again"
  fi
  # A topic upstream merged unchanged is dropped by the rebase; its branch
  # then points outside the stack. Remove it (publish.sh removes it on GitHub).
  for b in $(git -C "$repo" for-each-ref --format='%(refname:short)' refs/heads/procyde refs/heads/backport); do
    if ! git -C "$repo" merge-base --is-ancestor "$b" "$top"; then
      echo "   $b is no longer in the stack (merged upstream?): branch removed"
      git -C "$repo" branch -q -D "$b"
    fi
  done
  "$here/check-stack.sh" "$repo" "upstream/$base" || die "a commit of $dir does not build"
done

echo "== workspace build"
"$here/go.sh" "$WS" sh -c 'for m in shuffle/backend/go-app shuffle/functions/onprem/worker shuffle-orborus; do (cd $m && go build -o /dev/null .) || exit 1; done'

echo "== frontend lockfile"
# The image build installs strictly from package-lock.json (offline). Upstream
# sometimes raises a version in package.json without the lockfile.
lockdir=$(mktemp -d)
cp "$WS/shuffle/frontend/package.json" "$WS/shuffle/frontend/package-lock.json" "$lockdir/"
(cd "$lockdir" && npm install --package-lock-only --legacy-peer-deps --ignore-scripts --no-audit --no-fund >/dev/null)
if ! cmp -s "$WS/shuffle/frontend/package-lock.json" "$lockdir/package-lock.json"; then
  rm -rf "$lockdir"
  die "frontend/package-lock.json does not match frontend/package.json; see 'Frontend lockfile' in procyde/README.md"
fi
rm -rf "$lockdir"

echo "== frontend patches"
# Fails if upstream changed a place the fork patches at build time.
"$here/go.sh" "$WS/shuffle" node frontend/src/procyde/check.mjs || die "adapt frontend/src/procyde/changes.mjs"

echo "== unit tests"
# The image builds run the tests of backend, worker and orborus; a red test
# there fails the image, so it has to fail here, before a release.
"$here/go.sh" "$WS" sh -c 'for m in shuffle/backend/go-app shuffle/functions/onprem/worker shuffle-orborus; do (cd $m && go test -vet=off -count=1 ./...) || exit 1; done'
"$here/go.sh" "$WS/shuffle-shared" go test -count=1 ./osindex/ ./oidcauth/
"$here/go.sh" "$WS/shuffle-shared" go test -vet=off -count=1 -run 'OpenId|OpenID|Oidc|OIDC|IdToken|BindOpenID|RequestIp|RequestOverload|ExpiredSession|MaxLifetime|SetSession' ./

if $integration; then
  echo "== frontend build"
  # As the image build: install strictly from the lockfile, then build.
  febuild=$(mktemp -d)
  git -C "$WS/shuffle" archive HEAD frontend | tar -x -C "$febuild"
  if ! (cd "$febuild/frontend" && npm ci --legacy-peer-deps --no-audit --no-fund >/dev/null && npm run build >/dev/null); then
    rm -rf "$febuild"
    die "the frontend does not build"
  fi
  rm -rf "$febuild"

  echo "== integration tests"
  # separate test modules (they replace shuffle-shared by ../..), not part of go.work
  for m in osindex/integration oidcauth/integration; do
    "$here/go.sh" "$WS/shuffle-shared/$m" env GOWORK=off go test -count=1 -timeout 30m ./...
  done
fi

echo "== README overview"
if ! "$here/fork_status.py" --write; then
  echo "warning: README overview not updated (GitHub API not reachable); run procyde/fork_status.py --write later" >&2
fi
if [[ -n $(git -C "$WS/shuffle" status --porcelain README.md) ]]; then
  git -C "$WS/shuffle" commit -q --fixup=procyde/tooling README.md
  GIT_SEQUENCE_EDITOR=true git -C "$WS/shuffle" rebase -q -i --autosquash --update-refs upstream/nightly
fi

echo "done. Review the stacks, then publish them with procyde/publish.sh"
