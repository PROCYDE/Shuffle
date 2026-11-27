#!/usr/bin/env bash
# disable-upstream-workflows.sh [REPO...]  disable every GitHub Actions
# workflow of the forks except the fork's own (.github/workflows/procyde-*).
#
# Upstream's workflows build and publish to upstream's registries, sync to
# upstream services or run upstream automation; in the forks they only fail
# or make noise. A workflow that arrives with an upstream update is active
# as soon as it is pushed, so publish.sh runs this before and after pushing.
# Needs gh with a token that may write Actions settings (GH_TOKEN, or
# `gh auth login`).
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
. "$here/lib.sh"
repos=("$@")
[[ ${#repos[@]} -gt 0 ]] || repos=(PROCYDE/Shuffle PROCYDE/shuffle-shared PROCYDE/shuffle-orborus)
command -v gh >/dev/null || die "gh not found (run inside devenv shell)"
gh auth status >/dev/null 2>&1 || die "gh is not logged in (gh auth login, or set GH_TOKEN)"
for repo in "${repos[@]}"; do
  # dynamic/ workflows (e.g. the dependency graph) are managed by GitHub.
  gh workflow list -R "$repo" --all --json name,path,state \
    -q '.[] | select(.state == "active") | select(.path | test("^\\.github/workflows/procyde-") | not) | select(.path | startswith("dynamic/") | not) | .path' |
    while read -r path; do
      gh workflow disable "${path##*/}" -R "$repo"
      echo "disabled $repo $path"
    done
done
