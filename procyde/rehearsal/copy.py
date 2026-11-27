#!/usr/bin/env python3
"""Copy every <src>_* index (settings, mappings, aliases, data) to <dst>_*.

Reproduces an existing Shuffle index layout under another prefix so the
migration can be rehearsed on real data without touching the original.
Usage: OS_URL=https://opensearch:9200 OS_AUTH=user:pass copy.py SRC DST

Run the migration against DST afterwards, e.g.
  SHUFFLE_OPENSEARCH_INDEX_PREFIX=DST shuffle-osindex plan|migrate
and remove the copy with clean.sh DST.
"""
import base64, json, os, ssl, sys, time, urllib.request

URL = os.environ["OS_URL"].rstrip("/")
AUTH = "Basic " + base64.b64encode(os.environ["OS_AUTH"].encode()).decode()
CTX = ssl._create_unverified_context()

def call(method, path, body=None, ok=(200, 201)):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(URL + path, data=data, method=method,
                                 headers={"Authorization": AUTH, "Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, context=CTX) as r:
            return r.status, json.loads(r.read() or b"{}")
    except urllib.error.HTTPError as e:
        payload = e.read()
        if e.code in ok:
            return e.code, json.loads(payload or b"{}")
        raise SystemExit(f"{method} {path}: {e.code} {payload[:400]!r}")

src, dst = sys.argv[1], sys.argv[2]
_, indices = call("GET", f"/{src}_*?expand_wildcards=open")
keep = ("number_of_shards", "number_of_replicas", "refresh_interval")
for name in sorted(indices):
    info = indices[name]
    new = dst + name[len(src):]
    settings = {k: v for k, v in info["settings"]["index"].items() if k in keep}
    ism = info["settings"]["index"].get("plugins", {}).get("index_state_management", {})
    if ism.get("rollover_alias"):
        settings["plugins.index_state_management.rollover_alias"] = dst + ism["rollover_alias"][len(src):]
    settings["number_of_replicas"] = 0
    aliases = {dst + a[len(src):]: v for a, v in info.get("aliases", {}).items()}
    call("DELETE", f"/{new}", ok=(200, 404))
    call("PUT", f"/{new}", {"settings": settings, "mappings": info["mappings"], "aliases": aliases})
    _, res = call("POST", "/_reindex?refresh=true&wait_for_completion=true",
                  {"source": {"index": name}, "dest": {"index": new, "op_type": "create"}})
    print(f"{name} -> {new}: {res.get('created', 0)} docs, aliases {sorted(aliases)}")

# The rollover policies of the source layout, rewritten for the copy.
_, pol = call("GET", "/_plugins/_ism/policies?size=1000")
for p in pol.get("policies", []):
    pid, body = p["_id"], p["policy"]
    patterns = [pt for t in body.get("ism_template") or [] for pt in t["index_patterns"]]
    if not patterns or not all(pt.startswith(src + "_") for pt in patterns):
        continue
    newid = pid.replace(src + "_", dst + "_")
    if newid == pid:
        newid = dst + "-" + pid
    for t in body["ism_template"]:
        t["index_patterns"] = [dst + pt[len(src):] for pt in t["index_patterns"]]
        t.pop("last_updated_time", None)
    for k in ("policy_id", "last_updated_time", "schema_version", "error_notification"):
        body.pop(k, None)
    call("DELETE", f"/_plugins/_ism/policies/{newid}", ok=(200, 404))
    call("PUT", f"/_plugins/_ism/policies/{newid}", {"policy": body})
    _, explain = call("GET", f"/_plugins/_ism/explain/{src}_*")
    for idx, e in explain.items():
        if isinstance(e, dict) and e.get("index.plugins.index_state_management.policy_id") == pid:
            call("POST", f"/_plugins/_ism/add/{dst + idx[len(src):]}", {"policy_id": newid})
    print(f"policy {pid} -> {newid}")
