#!/usr/bin/env bash
# Runs as "exec" step inside the shuffle-shared rebase: replaces the
# backport/memcache commit by the current difference between upstream/main
# and a merge of upstream/memcache into it.
set -euo pipefail
tmp=$(mktemp -d)
git worktree add -q --detach "$tmp" upstream/main
git -C "$tmp" -c user.name=sync -c user.email=sync@localhost merge -q --no-ff -m merge upstream/memcache \
  || { git worktree remove --force "$tmp"; echo "upstream memcache does not merge into main cleanly; resolve by hand" >&2; exit 1; }
merged=$(git -C "$tmp" rev-parse HEAD)
git worktree remove --force "$tmp"
git diff upstream/main "$merged" | git apply --index --3way
git commit -q -F - <<MSG
backport: memcache branch from upstream shuffle-shared

Upstream Shuffle nightly builds against the shuffle-shared memcache branch
(tagged *-memcache), not against main. Bring its changes onto main so the
backend, worker and orborus of upstream nightly build against this fork.

Generated from a merge of upstream/main ($(git rev-parse --short upstream/main)) and
upstream/memcache ($(git rev-parse --short upstream/memcache)). Recreated on every
upstream update; drop once memcache is merged into main.

Signed-off-by: $(git config user.name) <$(git config user.email)>
MSG
