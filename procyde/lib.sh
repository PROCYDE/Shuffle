# shellcheck shell=bash disable=SC2034
# Shared settings for the procyde/ scripts. Source it.
# repo directory | upstream base branch | fork branch (local branch at the
# top of the stack) | topic after which the shuffle-shared pin commit goes
# ("-" = no pin). Commits below the pin build against upstream
# shuffle-shared; commits above it must not touch go.mod.
STACKS=(
  "shuffle-shared|main|main|-"
  "shuffle-orborus|main|main|procyde/deps"
  "shuffle|nightly|nightly|procyde/deps"
)
WS=${SHUFFLE_WS:-$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)}

die() { echo "error: $*" >&2; exit 1; }

