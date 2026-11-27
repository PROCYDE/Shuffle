#!/usr/bin/env python3
# Sequence editor for update-deps.sh: run BUMP right after the procyde/deps
# commit (before its branch is moved) and, if PIN is given, recreate the pin
# commit after it instead of replaying the old one.
import sys
deps, bump, pin, todo = sys.argv[1], sys.argv[2], sys.argv[3], sys.argv[4]
lines = [l for l in open(todo).read().splitlines() if l and not l.startswith("#")]
out, skip = [], False
for l in lines:
    if pin and l.startswith("pick ") and "build against the PROCYDE shuffle-shared fork" in l:
        skip = True
        continue
    if skip and l.startswith("update-ref refs/heads/procyde/pin-shared"):
        continue
    skip = False
    out.append(l)
for i, l in enumerate(out):
    if l.startswith("pick " + deps):
        out.insert(i + 1, "exec " + bump)
        if pin:
            j = i + 2
            while j < len(out) and out[j].startswith("update-ref "):
                j += 1
            out[j:j] = ["exec " + pin, "update-ref refs/heads/procyde/pin-shared"]
        break
else:
    sys.exit("procyde/deps commit %s not found in the rebase" % deps)
open(todo, "w").write("\n".join(out) + "\n")
