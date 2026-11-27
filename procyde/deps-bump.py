#!/usr/bin/env python3
"""Raise Go modules with fixable vulnerabilities (Trivy) in the given module
directories of the current repository.

    deps-bump.py --check  [--severity S] DIR...   exit 0 if something can be raised
    deps-bump.py --amend  [--severity S] DIR...   raise, tidy and amend HEAD

--amend rewrites the body of HEAD (the procyde/deps commit): the list of
module versions it changes against its parent is regenerated on every run.
"""
import argparse, json, os, re, subprocess, sys

GOENV = dict(os.environ, GOWORK="off", GOFLAGS="-mod=mod")

def run(cmd, cwd=None, check=True, env=None):
    return subprocess.run(cmd, cwd=cwd, check=check, capture_output=True, text=True, env=env)

def version_key(v):
    v = v.strip().lstrip("v").split("+")[0]
    main, _, pre = v.partition("-")
    nums = [int(x) if x.isdigit() else 0 for x in main.split(".")] + [0, 0, 0]
    return (nums[:3], pre == "", pre)

def findings(d, severity):
    """{module: (installed, target, [ids])} for fixable findings in DIR."""
    r = run(["trivy", "fs", "--scanners", "vuln", "--severity", severity,
             "--ignore-unfixed", "--format", "json", "--quiet", "go.mod"], cwd=d)
    out = {}
    for res in json.loads(r.stdout).get("Results", []) or []:
        for v in res.get("Vulnerabilities") or []:
            mod, inst = v["PkgName"], v["InstalledVersion"]
            if mod == "stdlib":  # the Go toolchain of the image build, not go.mod
                continue
            fixes = [f.strip() for f in (v.get("FixedVersion") or "").split(",") if f.strip()]
            fixes = [f for f in fixes if version_key(f) > version_key(inst)]
            if not fixes:
                continue
            same_major = [f for f in fixes if version_key(f)[0][0] == version_key(inst)[0][0]]
            target = min(same_major or fixes, key=version_key)
            cur = out.get(mod)
            ids = (cur[2] if cur else []) + [v["VulnerabilityID"] + " (" + v["Severity"] + ")"]
            if cur and version_key(cur[1]) >= version_key(target):
                target = cur[1]
            out[mod] = (inst, target, ids)
    return out

PSEUDO = re.compile(r"-(0\.)?\d{14}-[0-9a-f]{12}$")

def released(mod, target, d):
    """Trivy sometimes names a pseudo-version (a commit before the release)
    as the fix. Prefer the first release at or after it in the same major
    version, so go.mod does not keep pointing at an untagged commit."""
    t = go_version(target)
    if not PSEUDO.search(t):
        return target
    r = run(["go", "list", "-m", "-versions", mod], cwd=d, check=False, env=GOENV)
    versions = r.stdout.split()[1:] if r.returncode == 0 else []
    later = [v for v in versions if not PSEUDO.search(v) and "-" not in v
             and version_key(v) >= version_key(t) and version_key(v)[0][0] == version_key(t)[0][0]]
    return min(later, key=version_key) if later else target

def go_version(v):
    v = v if v.startswith("v") else "v" + v
    return v

def requires(path):
    reqs, inblock = {}, False
    for l in open(path):
        l = l.split("//")[0].strip()
        if l.startswith("require ("):
            inblock = True; continue
        if inblock and l == ")":
            inblock = False; continue
        m = re.match(r"^(?:require\s+)?(\S+)\s+(v\S+)$", l) if (inblock or l.startswith("require ")) else None
        if m:
            reqs[m.group(1)] = m.group(2)
        g = re.match(r"^go\s+(\S+)$", l)
        if g:
            reqs["go"] = g.group(1)
    return reqs

def parent_requires(d):
    path = os.path.normpath(os.path.join(d, "go.mod"))
    r = run(["git", "show", "HEAD~1:" + path], check=False)
    if r.returncode:
        return {}
    tmp = "/tmp/.deps-parent-go.mod"
    open(tmp, "w").write(r.stdout)
    return requires(tmp)

def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--check", action="store_true")
    ap.add_argument("--amend", action="store_true")
    ap.add_argument("--severity", default="HIGH,CRITICAL")
    ap.add_argument("dirs", nargs="+")
    a = ap.parse_args()

    found = {d: findings(d, a.severity) for d in a.dirs}
    # A fixed version that does not exist as a Go module version (e.g. a
    # project that moved to another module path) cannot be raised by go get;
    # leave it out, so it does not rewrite the stack on every run.
    cannot = []
    for d, f in found.items():
        for mod, (inst, target, ids) in list(f.items()):
            target = released(mod, target, d)
            f[mod] = (inst, target, ids)
            if run(["go", "list", "-m", f"{mod}@{go_version(target)}"], cwd=d, check=False, env=GOENV).returncode:
                cannot.append(f"{d}: {mod} {inst}, fixed in {target} (no such module version): {', '.join(ids)}")
                del f[mod]
    for c in cannot:
        print("   CANNOT RAISE " + c)
    if a.check:
        for d, f in found.items():
            for mod, (inst, target, ids) in sorted(f.items()):
                print(f"   {d}: {mod} {inst} -> {target}: {', '.join(ids)}")
        sys.exit(0 if any(found.values()) else 1)

    failed = []
    for d, f in found.items():
        for mod, (inst, target, ids) in sorted(f.items()):
            r = run(["go", "get", f"{mod}@{go_version(target)}"], cwd=d, check=False, env=GOENV)
            if r.returncode:
                failed.append(f"{d}: {mod}@{target}: {r.stderr.strip().splitlines()[-1] if r.stderr.strip() else 'go get failed'}")
                continue
            print(f"   {d}: {mod} {inst} -> {target} ({', '.join(ids)})")
        subprocess.run(["go", "mod", "tidy"], cwd=d, check=True, env=GOENV)
    for d in a.dirs:
        left = findings(d, a.severity)
        for mod, (inst, target, ids) in sorted(left.items()):
            if any(c.startswith(f"{d}: {mod} ") for c in cannot):
                continue
            failed.append(f"{d}: still {mod} {inst}, fixed in {target}: {', '.join(ids)}")

    run(["git", "add", "-A"] + [os.path.join(d, x) for d in a.dirs for x in ("go.mod", "go.sum")])
    # Regenerate the body: what this commit changes against its parent.
    subject = run(["git", "log", "-1", "--format=%s"]).stdout.strip()
    body = ["Raises Go dependencies to versions that fix vulnerabilities found by",
            f"Trivy ({a.severity}, unfixed ones ignored). Maintained by",
            "procyde/update-deps.sh, which regenerates this list.", ""]
    for d in a.dirs:
        new, old = requires(os.path.join(d, "go.mod")), parent_requires(d)
        rows = [f"- {m} {old.get(m, 'new')} -> {v}" for m, v in sorted(new.items())
                if old.get(m) != v and not m.startswith("github.com/shuffle/shuffle-shared")]
        if rows:
            body += [f"{os.path.normpath(d) if d != '.' else 'go.mod'}:"] + rows + [""]
    msg = subject + "\n\n" + "\n".join(body).rstrip() + "\n"
    run(["git", "commit", "-q", "--amend", "--no-verify", "-s", "-m", msg])
    for f in failed:
        print("   NOT RAISED " + f)

main()
