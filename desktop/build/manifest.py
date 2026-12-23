#!/usr/bin/env python3
"""Fixed-input build helpers (standard library only; run with python3 -I).

  sources  <src> <out.json> key=value...   record inputs; check git tree ids
  verify   <src>                           recompute tree ids from the files
  zip      <src> <out.zip>                 deterministic source archive
  manifest <out.json> key=value... [file=<json>...]
  sums     <out> <file>...                 SHA256SUMS (two spaces, as sha256sum)

Tree ids are git's: every input file is a regular 100644 blob (checked), so
they are recomputed from contents alone, without git, even after the
source ZIP lost file modes.
"""
import hashlib
import json
import os
import sys
import time
import zipfile

DIRS = ("backend", "frontend", "desktop")
DOCS = ("LICENSE", "THIRD_PARTY_NOTICES.md", "docs/USER_GUIDE.md", "docs/time-rules.md", "docs/windows-collector.md")
# Generated during a build; never part of an input tree.
SKIP = {"frontend/node_modules", "frontend/dist", "frontend/out"}
GENERATED = {"desktop/cmd/ohmytai/rsrc_windows_amd64.syso"}
# The UI assets are copied in by the build; only the placeholder is committed.
DIST = "desktop/internal/ui/dist"


def ignored(r):
    """True for a generated path (relative to the source root) that is never input."""
    if r in SKIP or r in GENERATED:
        return True
    return r.startswith(DIST + "/") and r != DIST + "/.keep"


def sha256(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(1 << 20), b""):
            h.update(chunk)
    return h.hexdigest()


def blob_id(path):
    data = open(path, "rb").read()
    return hashlib.sha1(b"blob %d\0" % len(data) + data).digest()


def tree_id(root, rel=""):
    """git tree id of root (regular files and directories only)."""
    entries = []
    for name in os.listdir(os.path.join(root, rel) if rel else root):
        r = f"{rel}/{name}" if rel else name
        p = os.path.join(root, r)
        if os.path.islink(p):
            raise SystemExit(f"symlink in input: {r}")
        if os.path.isdir(p):
            sub = tree_id(root, r)
            if sub is None:
                continue  # git does not store empty directories
            entries.append((name.encode() + b"/", b"40000 " + name.encode() + b"\0" + sub))
        else:
            entries.append((name.encode(), b"100644 " + name.encode() + b"\0" + blob_id(p)))
    if not entries:
        return None
    entries.sort(key=lambda e: e[0])
    body = b"".join(e[1] for e in entries)
    return hashlib.sha1(b"tree %d\0" % len(body) + body).digest()


def kv(args):
    out = {}
    for a in args:
        k, _, v = a.partition("=")
        out[k] = v
    return out


def files_of(src, d):
    out = {}
    base = os.path.join(src, d)
    for dp, dn, fn in os.walk(base):
        reld = os.path.relpath(dp, src).replace(os.sep, "/")
        dn[:] = sorted(x for x in dn if not ignored(f"{reld}/{x}"))
        for f in sorted(fn):
            r = f"{reld}/{f}"
            if ignored(r):
                continue
            out[r] = sha256(os.path.join(src, r))
    return out


def cmd_sources(src, out, args):
    a = kv(args)
    commit = a["commit"]
    rec = {"schema": 2, "commit": commit, "inputs": {}, "docs": {}}
    for d in DIRS:
        got = tree_id(os.path.join(src, d)).hex()
        want = a[f"{d}_tree"]
        if got != want:
            raise SystemExit(f"{d}: tree {got} != {want}")
        rec["inputs"][d] = {"commit": commit, "tree": want, "files": len(files_of(src, d))}
    for p in DOCS:
        rec["docs"][p] = {"commit": commit, "sha256": sha256(os.path.join(src, p))}
    if "commit_time" in a:
        rec["commitTime"] = int(a["commit_time"])
    json.dump(rec, open(out, "w"), indent=2, sort_keys=True)
    open(out, "a").write("\n")
    print(json.dumps({d: rec["inputs"][d]["tree"] for d in DIRS}))


def cmd_verify(src):
    rec = json.load(open(os.path.join(src, "SOURCES.json")))
    bad = []
    for d in DIRS:
        got = tree_id_filtered(src, d)
        if got != rec["inputs"][d]["tree"]:
            bad.append(f"{d}: {got} != {rec['inputs'][d]['tree']}")
    for p in DOCS:
        if p not in rec.get("docs", {}):
            bad.append(f"missing doc record: {p}")
    for p, v in rec.get("docs", {}).items():
        fp = os.path.join(src, p)
        if not os.path.isfile(fp) or sha256(fp) != v["sha256"]:
            bad.append(p)
    if bad:
        raise SystemExit("source verification failed: " + "; ".join(bad))
    print("sources verified: " + ", ".join(f"{d}={rec['inputs'][d]['tree'][:12]}" for d in DIRS))


def tree_id_filtered(src, d):
    """Tree id of src/d ignoring generated paths (a tree that was built in)."""
    def walk(rel):
        entries = []
        for name in os.listdir(os.path.join(src, rel)):
            r = f"{rel}/{name}"
            if ignored(r):
                continue
            p = os.path.join(src, r)
            if os.path.isdir(p):
                sub = walk(r)
                if sub is not None:
                    entries.append((name.encode() + b"/", b"40000 " + name.encode() + b"\0" + sub))
            else:
                entries.append((name.encode(), b"100644 " + name.encode() + b"\0" + blob_id(p)))
        if not entries:
            return None
        entries.sort(key=lambda e: e[0])
        body = b"".join(e[1] for e in entries)
        return hashlib.sha1(b"tree %d\0" % len(body) + body).digest()
    return walk(d).hex()


def cmd_zip(src, out, prefix="OhMyTai-src"):
    names = []
    for dp, dn, fn in os.walk(src):
        reld = os.path.relpath(dp, src).replace(os.sep, "/")
        reld = "" if reld == "." else reld
        dn[:] = sorted(x for x in dn if not ignored(f"{reld}/{x}" if reld else x))
        for f in sorted(fn):
            r = f"{reld}/{f}" if reld else f
            if not ignored(r):
                names.append(r)
    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
        for r in sorted(names):
            info = zipfile.ZipInfo(f"{prefix}/{r}", date_time=(2026, 1, 1, 0, 0, 0))
            info.external_attr = 0o100644 << 16
            info.compress_type = zipfile.ZIP_DEFLATED
            z.writestr(info, open(os.path.join(src, r), "rb").read())
    print(f"{out}: {len(names)} files")


def cmd_manifest(out, args):
    m = {}
    for a in args:
        k, _, v = a.partition("=")
        if k == "file":
            name, _, path = v.partition(":")
            m[name] = json.load(open(path))
        elif k == "lines":
            name, _, path = v.partition(":")
            m[name] = [l for l in open(path).read().splitlines() if l.strip()]
        elif k == "sha256":
            name, _, path = v.partition(":")
            m[name] = {"path": os.path.basename(path), "sha256": sha256(path), "bytes": os.path.getsize(path)}
        else:
            m[k] = v
    if not m["modules"] or not m["modules"][0].startswith(m["exe"]["path"] + ": "):
        raise SystemExit("go version -m must use the executable basename")
    m["generated"] = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    json.dump(m, open(out, "w"), indent=2, sort_keys=True, ensure_ascii=False)
    open(out, "a").write("\n")


def cmd_sums(out, files):
    with open(out, "w") as f:
        for p in files:
            f.write(f"{sha256(p)}  {os.path.basename(p)}\n")


def main():
    c = sys.argv[1]
    if c == "sources":
        cmd_sources(sys.argv[2], sys.argv[3], sys.argv[4:])
    elif c == "verify":
        cmd_verify(sys.argv[2])
    elif c == "zip":
        cmd_zip(sys.argv[2], sys.argv[3])
    elif c == "manifest":
        cmd_manifest(sys.argv[2], sys.argv[3:])
    elif c == "sums":
        cmd_sums(sys.argv[2], sys.argv[3:])
    else:
        raise SystemExit(__doc__)


if __name__ == "__main__":
    main()
