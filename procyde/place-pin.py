#!/usr/bin/env python3
# Sequence editor for update-pins.sh: remove the old pin commit and run
# apply-pin.sh right after ANCHOR (abbreviated hash, "" = first).
import sys
anchor, cmd, todo = sys.argv[1], sys.argv[2], sys.argv[3]
lines = [l for l in open(todo).read().splitlines() if l and not l.startswith("#")]
out, skip = [], False
for l in lines:
    if l.startswith("pick ") and "build against the PROCYDE shuffle-shared fork" in l:
        skip = True
        continue
    if skip and l.startswith("update-ref refs/heads/procyde/pin-shared"):
        continue
    skip = False
    out.append(l)
insert = ["exec " + cmd, "update-ref refs/heads/procyde/pin-shared"]
if not anchor:
    out = insert + out
else:
    for i, l in enumerate(out):
        if l.startswith("pick " + anchor):
            j = i + 1
            while j < len(out) and out[j].startswith(("fixup ", "exec ", "update-ref ")):
                j += 1
            out[j:j] = insert
            break
    else:
        sys.exit("anchor commit %s not found in the rebase" % anchor)
open(todo, "w").write("\n".join(out) + "\n")
