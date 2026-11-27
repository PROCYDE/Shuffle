#!/usr/bin/env bash
# go.sh DIR CMD...  run a command (usually go) in DIR with the Go toolchain
# of the devenv shell. Integration tests need Docker for testcontainers-go.
set -euo pipefail
. "$(dirname "$0")/lib.sh"
command -v go >/dev/null || die "no Go found: run inside 'devenv shell' (or direnv with the .envrc of the Shuffle fork)"
dir=$(cd "$1" && pwd); shift
cd "$dir"
exec env GOFLAGS="${GOFLAGS:--buildvcs=false}" "$@"
