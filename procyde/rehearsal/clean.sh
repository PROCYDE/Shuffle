#!/usr/bin/env bash
# clean.sh PREFIX  remove all indices, templates and rollover policies a
# rehearsal created under PREFIX. Needs OS_URL and OS_AUTH (user:password).
set -euo pipefail
p=${1:?usage: clean.sh PREFIX}
[[ -n ${LIVE_PREFIX:-} && $p == "$LIVE_PREFIX" ]] && { echo "refusing to clean the live prefix"; exit 1; }
C=(curl -sk -u "$OS_AUTH" -H Content-Type:application/json)
"${C[@]}" -XDELETE "$OS_URL/${p}_*?expand_wildcards=all" >/dev/null
"${C[@]}" -XDELETE "$OS_URL/_index_template/${p}_*" >/dev/null || true
for id in $("${C[@]}" "$OS_URL/_plugins/_ism/policies?size=1000" | python3 -c 'import json,sys; print(" ".join(x["_id"] for x in json.load(sys.stdin).get("policies",[])))'); do
  case $id in "${p}"_*|shuffle-rollover-"${p}"_*) "${C[@]}" -XDELETE "$OS_URL/_plugins/_ism/policies/$id" >/dev/null;; esac
done
echo "cleaned $p"
