#!/usr/bin/env python3
"""Static checks of OhMyTai.exe (standard library only; run with python3 -I).

Reads the PE headers, the import directory and the resource directory and
prints a JSON report: machine, subsystem, OS version, imported DLLs,
resource types and the manifest's execution level, DPI awareness, Common
Controls 6 and supported OS ids. Exits 1 when an expectation fails.

    python3 -I pecheck.py OhMyTai.exe [--expect]
"""
import json
import re
import struct
import sys

RT = {3: "RT_ICON", 14: "RT_GROUP_ICON", 16: "RT_VERSION", 24: "RT_MANIFEST"}
WIN10 = "{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"


def u16(b, o):
    return struct.unpack_from("<H", b, o)[0]


def u32(b, o):
    return struct.unpack_from("<I", b, o)[0]


def parse(path):
    b = open(path, "rb").read()
    if b[:2] != b"MZ":
        raise ValueError("not MZ")
    pe = u32(b, 0x3C)
    if b[pe:pe + 4] != b"PE\0\0":
        raise ValueError("not PE")
    machine = u16(b, pe + 4)
    nsec = u16(b, pe + 6)
    optsz = u16(b, pe + 20)
    chars = u16(b, pe + 22)
    opt = pe + 24
    magic = u16(b, opt)
    if magic != 0x20B:
        raise ValueError("not PE32+")
    osmaj, osmin = u16(b, opt + 40), u16(b, opt + 42)
    submaj, submin = u16(b, opt + 48), u16(b, opt + 50)
    subsystem = u16(b, opt + 68)
    dllchars = u16(b, opt + 70)
    ndirs = u32(b, opt + 108)
    dirs = [(u32(b, opt + 112 + 8 * i), u32(b, opt + 116 + 8 * i)) for i in range(ndirs)]
    secs = []
    so = opt + optsz
    for i in range(nsec):
        o = so + 40 * i
        name = b[o:o + 8].rstrip(b"\0").decode("ascii", "replace")
        vsize, va, rsize, raw = u32(b, o + 8), u32(b, o + 12), u32(b, o + 16), u32(b, o + 20)
        secs.append((name, va, max(vsize, rsize), raw))

    def off(rva):
        for _, va, size, raw in secs:
            if va <= rva < va + size:
                return raw + rva - va
        raise ValueError("rva %x" % rva)

    def cstr(o):
        e = b.index(b"\0", o)
        return b[o:e].decode("ascii", "replace")

    imports = []
    irva, isz = dirs[1]
    if irva:
        o = off(irva)
        while True:
            name_rva = u32(b, o + 12)
            if name_rva == 0:
                break
            imports.append(cstr(off(name_rva)))
            o += 20

    resources = {}
    manifest = ""
    rrva, rsz = dirs[2] if ndirs > 2 else (0, 0)
    if rrva:
        base = off(rrva)

        def entries(o):
            n = u16(b, o + 12) + u16(b, o + 14)
            for i in range(n):
                e = o + 16 + 8 * i
                yield u32(b, e), u32(b, e + 4)

        for tid, toff in entries(base):
            if not toff & 0x80000000:
                continue
            count = 0
            for _, noff in entries(base + (toff & 0x7FFFFFFF)):
                langdir = base + (noff & 0x7FFFFFFF)
                for _, loff in entries(langdir):
                    count += 1
                    if tid == 24:
                        d = base + loff
                        drva, dsz = u32(b, d), u32(b, d + 4)
                        manifest = b[off(drva):off(drva) + dsz].decode("utf-8", "replace")
            resources[RT.get(tid, str(tid))] = count
    m = {
        "executionLevel": (re.search(r'requestedExecutionLevel\s+level="([^"]+)"', manifest) or [None, None])[1],
        "dpiAwareness": (re.search(r"<dpiAwareness[^>]*>([^<]+)<", manifest) or [None, None])[1],
        "commonControls6": "Microsoft.Windows.Common-Controls" in manifest and 'version="6.0.0.0"' in manifest,
        "supportedOS": re.findall(r'supportedOS\s+Id="([^"]+)"', manifest),
    }
    return {
        "machine": hex(machine),
        "pe32plus": True,
        "characteristics": hex(chars),
        "subsystem": {2: "WINDOWS_GUI", 3: "WINDOWS_CUI"}.get(subsystem, str(subsystem)),
        "osVersion": "%d.%d" % (osmaj, osmin),
        "subsystemVersion": "%d.%d" % (submaj, submin),
        "dllCharacteristics": hex(dllchars),
        "sections": [s[0] for s in secs],
        "imports": imports,
        "resources": resources,
        "manifest": m,
    }


def main():
    r = parse(sys.argv[1])
    problems = []
    if "--expect" in sys.argv:
        if r["machine"] != "0x8664":
            problems.append("machine")
        if r["subsystem"] != "WINDOWS_GUI":
            problems.append("subsystem")
        if [i.lower() for i in r["imports"]] != ["kernel32.dll"]:
            problems.append("imports %s" % r["imports"])
        for t in ("RT_ICON", "RT_GROUP_ICON", "RT_VERSION", "RT_MANIFEST"):
            if not r["resources"].get(t):
                problems.append("missing " + t)
        mf = r["manifest"]
        if mf["executionLevel"] != "asInvoker":
            problems.append("executionLevel")
        if not mf["dpiAwareness"] or "permonitorv2" not in mf["dpiAwareness"].lower():
            problems.append("dpiAwareness")
        if not mf["commonControls6"]:
            problems.append("commonControls6")
        if WIN10 not in [s.lower() for s in mf["supportedOS"]]:
            problems.append("supportedOS win10")
    r["problems"] = problems
    print(json.dumps(r, indent=2))
    sys.exit(1 if problems else 0)


if __name__ == "__main__":
    main()
