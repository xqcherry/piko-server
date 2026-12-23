#!/usr/bin/env python3
"""Verify archive layout, executable bits, and binary target architecture."""

import os
import struct
import sys
import tarfile
import zipfile


def elf_arch(data):
    if data[:4] != b"\x7fELF":
        raise ValueError("not an ELF file")
    return {0x3E: "amd64", 0xB7: "arm64"}.get(struct.unpack_from("<H", data, 18)[0], "unknown")


def pe_arch(data):
    if data[:2] != b"MZ":
        raise ValueError("not a PE file")
    offset = struct.unpack_from("<I", data, 0x3C)[0]
    if data[offset:offset + 4] != b"PE\0\0":
        raise ValueError("invalid PE signature")
    return {0x8664: "amd64", 0xAA64: "arm64"}.get(struct.unpack_from("<H", data, offset + 4)[0], "unknown")


def macho_arch(data):
    if struct.unpack_from("<I", data, 0)[0] != 0xFEEDFACF:
        raise ValueError("not a 64-bit Mach-O file")
    return {0x01000007: "amd64", 0x0100000C: "arm64"}.get(struct.unpack_from("<I", data, 4)[0], "unknown")


def check_binary(name, target, data, mode=None):
    os_name, arch = target.rsplit("-", 1)
    if os_name == "linux":
        got = elf_arch(data)
    elif os_name == "windows":
        got = pe_arch(data)
    else:
        got = macho_arch(data)
    if got != arch:
        raise AssertionError(f"{name}: expected {arch}, got {got}")
    if os_name != "windows" and mode is not None and not (mode & 0o111):
        raise AssertionError(f"{name}: missing executable permission: {oct(mode)}")


def verify_archive(path, target, version):
    base = f"Piko-LAN-Server-{version}-{target}"
    ext = ".exe" if target.startswith("windows-") else ""
    required = [
        f"piko-server{ext}",
        f"bin/ffmpeg{ext}",
        f"bin/ffprobe{ext}",
        "LICENSE",
        "README.txt",
        "licenses/FFmpeg-LGPL-2.1.txt",
        "licenses/ffmpeg-build.sh",
        "licenses/THIRD-PARTY-NOTICES.txt",
    ]
    if path.endswith(".tar.gz"):
        with tarfile.open(path, "r:gz") as archive:
            names = {m.name: m for m in archive.getmembers()}
            for rel in required:
                member = names.get(f"{base}/{rel}")
                if member is None or not member.isfile():
                    raise AssertionError(f"missing {rel} in {os.path.basename(path)}")
            for rel in [f"piko-server{ext}", f"bin/ffmpeg{ext}", f"bin/ffprobe{ext}"]:
                member = names[f"{base}/{rel}"]
                data = archive.extractfile(member).read(4096)
                check_binary(rel, target, data, member.mode)
    elif path.endswith(".zip"):
        with zipfile.ZipFile(path) as archive:
            names = set(archive.namelist())
            for rel in required:
                if f"{base}/{rel}" not in names:
                    raise AssertionError(f"missing {rel} in {os.path.basename(path)}")
            for rel in [f"piko-server{ext}", f"bin/ffmpeg{ext}", f"bin/ffprobe{ext}"]:
                data = archive.read(f"{base}/{rel}")[:4096]
                check_binary(rel, target, data)
    elif path.endswith(".dmg"):
        if os.path.getsize(path) < 1024 * 1024:
            raise AssertionError("DMG is unexpectedly small")
    else:
        raise AssertionError("unknown package type: " + path)
    print(f"verified {os.path.basename(path)}")


def main():
    if len(sys.argv) != 4:
        print("usage: verify_package.py <target> <version> <dist-dir>", file=sys.stderr)
        return 2
    target, version, dist = sys.argv[1:4]
    base = os.path.join(dist, f"Piko-LAN-Server-{version}-{target}")
    candidates = [base + suffix for suffix in (".tar.gz", ".zip", ".dmg") if os.path.isfile(base + suffix)]
    if len(candidates) != 1:
        print(f"expected exactly one archive for {target}, found {candidates}", file=sys.stderr)
        return 1
    verify_archive(candidates[0], target, version)
    return 0


if __name__ == "__main__":
    sys.exit(main())
