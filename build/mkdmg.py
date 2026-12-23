#!/usr/bin/env python3
"""Create a compressed-free UDIF .dmg from a directory without macOS.

Used on Linux build hosts, where hdiutil is unavailable. Requires mkfs.hfsplus
(hfsprogs) and optionally fsck.hfsplus. The generated image contains a valid
HFS+ volume populated directly from the staging directory, wrapped in an
uncompressed UDIF container with a single raw blkx run.

On macOS, package.sh uses hdiutil instead.
"""

import base64
import os
import shutil
import struct
import subprocess
import sys
import time
import xml.sax.saxutils as saxutils

BLOCK = 4096
MAC_EPOCH_DELTA = 2082844800


def be16(v):
    return struct.pack(">H", v)


def be32(v):
    return struct.pack(">I", v & 0xFFFFFFFF)


def be64(v):
    return struct.pack(">Q", v)


def u32(buf, off):
    return struct.unpack_from(">I", buf, off)[0]


def mac_now():
    return int(time.time()) + MAC_EPOCH_DELTA


def fork_raw(total_size=0, total_blocks=0, start=0):
    out = be64(total_size) + be32(0) + be32(total_blocks)
    extents = [(start, total_blocks)] if total_blocks else []
    for i in range(8):
        s, c = extents[i] if i < len(extents) else (0, 0)
        out += be32(s) + be32(c)
    assert len(out) == 80
    return out


def catalog_key(parent, name):
    encoded = name.encode("utf-16-be")
    body = be32(parent) + be16(len(name)) + encoded
    return be16(len(body)) + body


def thread_record(record_type, parent, name):
    encoded = name.encode("utf-16-be")
    return be16(record_type) + be16(0) + be32(parent) + be16(len(name)) + encoded


def folder_record(cnid, valence, mode=0o040755):
    now = mac_now()
    out = be16(1) + be16(0) + be32(valence) + be32(cnid)
    out += be32(now) * 5
    out += be32(0) + be32(0) + bytes([0, 0]) + be16(mode) + be32(0)
    out += bytes(16) + bytes(16)
    out += be32(0) + be32(0)
    assert len(out) == 88
    return out


def file_record(cnid, file_size, blocks, start, mode):
    now = mac_now()
    out = be16(2) + be16(0) + be32(0) + be32(cnid)
    out += be32(now) * 5
    out += be32(0) + be32(0) + bytes([0, 0]) + be16(mode) + be32(0)
    out += bytes(16) + bytes(16)
    out += be32(0) + be32(0)
    out += fork_raw(file_size, blocks, start)
    out += fork_raw()
    assert len(out) == 248
    return out


class Volume:
    def __init__(self, image, root_name):
        self.image = bytearray(image)
        self.bs = u32(self.image, 1024 + 40)
        self.total = u32(self.image, 1024 + 44)
        self.root_name = root_name
        alloc_off = 1024 + 112
        size, _, _ = struct.unpack_from(">QII", self.image, alloc_off)
        alloc_start = u32(self.image, alloc_off + 16)
        self.bitmap = bytearray(self.image[alloc_start * self.bs:alloc_start * self.bs + size])
        # Release mkfs' empty catalog tree so its blocks can be reused.
        cat_off = 1024 + 272
        for i in range(8):
            start, count = struct.unpack_from(">II", self.image, cat_off + 16 + 8 * i)
            for block in range(start, start + count):
                self.mark(block, False)
        self.next_cnid = 16
        self.items = []

    def mark(self, block, used):
        byte = block // 8
        mask = 1 << (7 - block % 8)
        if used:
            self.bitmap[byte] |= mask
        else:
            self.bitmap[byte] &= ~mask & 0xFF

    def used(self, block):
        return bool(self.bitmap[block // 8] & (1 << (7 - block % 8)))

    def allocate(self, count):
        if count == 0:
            return 0
        run = 0
        start = 0
        for block in range(1, self.total):
            if not self.used(block):
                if run == 0:
                    start = block
                run += 1
                if run == count:
                    for b in range(start, start + count):
                        self.mark(b, True)
                    return start
            else:
                run = 0
        raise RuntimeError("not enough free blocks in the HFS+ image")

    def add_file(self, parent, name, path, mode=None):
        cnid = self.next_cnid
        self.next_cnid += 1
        size = os.path.getsize(path)
        blocks = (size + self.bs - 1) // self.bs
        start = self.allocate(blocks)
        with open(path, "rb") as handle:
            for i in range(blocks):
                chunk = handle.read(self.bs)
                if len(chunk) < self.bs:
                    chunk += bytes(self.bs - len(chunk))
                off = (start + i) * self.bs
                self.image[off:off + self.bs] = chunk
        if mode is None:
            mode = 0o100755 if os.access(path, os.X_OK) else 0o100644
        self.items.append((parent, name, "file", cnid, (size, blocks, start, mode)))
        return cnid

    def add_dir(self, parent, name):
        cnid = self.next_cnid
        self.next_cnid += 1
        self.items.append((parent, name, "folder", cnid, None))
        return cnid

    def populate(self, source):
        def walk(path, parent):
            for name in sorted(os.listdir(path)):
                full = os.path.join(path, name)
                if os.path.islink(full):
                    raise RuntimeError("symbolic links are not supported by this Linux DMG builder: " + full)
                if os.path.isdir(full):
                    cnid = self.add_dir(parent, name)
                    walk(full, cnid)
                elif os.path.isfile(full):
                    self.add_file(parent, name, full)
                else:
                    raise RuntimeError("unsupported file type: " + full)

        walk(source, 2)

    def finish(self):
        children = {}
        for parent, _, _, _, _ in self.items:
            children[parent] = children.get(parent, 0) + 1
        records = [
            ((1, self.root_name.lower()), catalog_key(1, self.root_name), folder_record(2, children.get(2, 0))),
            ((2, ""), catalog_key(2, ""), thread_record(3, 1, self.root_name)),
        ]
        for parent, name, kind, cnid, extra in self.items:
            if kind == "folder":
                records.append(((parent, name.lower()), catalog_key(parent, name), folder_record(cnid, children.get(cnid, 0))))
                records.append(((cnid, ""), catalog_key(cnid, ""), thread_record(3, parent, name)))
            else:
                size, blocks, start, mode = extra
                records.append(((parent, name.lower()), catalog_key(parent, name), file_record(cnid, size, blocks, start, mode)))
                records.append(((cnid, ""), catalog_key(cnid, ""), thread_record(4, parent, name)))
        records.sort(key=lambda item: item[0])

        node_size = 32768
        total_nodes = 4
        tree_blocks = total_nodes * node_size // self.bs
        cat_start = self.allocate(tree_blocks)

        # Leaf node (also the root node because all records fit in one node).
        leaf = bytearray(node_size)
        struct.pack_into(">IIBBHH", leaf, 0, 0, 0, 0xFF, 1, len(records), 0)
        off = 14
        offsets = [off]
        for _, key, data in records:
            rec = key + data
            if len(rec) % 2:
                rec += b"\x00"
            if off + len(rec) > node_size - 2 * (len(records) + 1):
                raise RuntimeError("catalog records do not fit in one leaf node")
            leaf[off:off + len(rec)] = rec
            off += len(rec)
            offsets.append(off)
        off = (off + 1) & ~1
        offsets[-1] = off
        for i, value in enumerate(offsets):
            struct.pack_into(">H", leaf, node_size - 2 * (i + 1), value)

        # Header node: header record, unused user data, node map record.
        header = bytearray(node_size)
        struct.pack_into(">IIBBHH", header, 0, 0, 0, 1, 0, 3, 0)
        header_rec = struct.pack(
            ">HIIIIHHIIHIBBI",
            1, 1, len(records), 1, 1,
            node_size, 516, total_nodes, total_nodes - 2,
            0, 0, 0, 0xCF, 6,
        ) + bytes(64)
        assert len(header_rec) == 106
        header[14:120] = header_rec
        header[120:248] = bytes(128)
        header[248] = 0b11000000  # nodes 0 and 1 are allocated
        for i, value in enumerate([14, 120, 248, node_size - 8]):
            struct.pack_into(">H", header, node_size - 2 * (i + 1), value)
        base = cat_start * self.bs
        self.image[base:base + node_size] = header
        self.image[base + node_size:base + 2 * node_size] = leaf

        # Write the updated allocation bitmap back into its file fork.
        alloc_off = 1024 + 112
        alloc_start = u32(self.image, alloc_off + 16)
        self.image[alloc_start * self.bs:alloc_start * self.bs + len(self.bitmap)] = self.bitmap

        vh = self.image[1024:1536]

        def put32(offset, value):
            struct.pack_into(">I", vh, offset, value)

        put32(32, sum(1 for item in self.items if item[2] == "file"))
        put32(36, sum(1 for item in self.items if item[2] == "folder"))
        free = sum(1 for block in range(self.total) if not self.used(block))
        put32(48, free)
        put32(64, self.next_cnid)
        put32(68, u32(vh, 68) + 1)
        vh[272:272 + 80] = fork_raw(total_nodes * node_size, tree_blocks, cat_start)
        self.image[1024:1536] = vh
        end = len(self.image)
        self.image[end - 1024:end - 512] = vh
        return bytes(self.image)


def udif(raw, out_path, volume_name):
    raw_len = len(raw)
    if raw_len % 512:
        raise RuntimeError("raw image size is not a multiple of 512")
    sectors = raw_len // 512
    mish = bytearray()
    mish += b"mish"
    mish += be32(1)
    mish += be64(0)
    mish += be64(sectors)
    mish += be64(0)
    mish += be32(0)
    mish += be32(0x00000001)
    mish += bytes(24)
    mish += be32(0) + be32(0) + be32(0) + be32(0)
    mish += bytes(120)
    mish += be32(2)  # one raw run plus terminator
    run = be32(1) + be32(0) + be64(0) + be64(sectors) + be64(0) + be64(raw_len)
    terminator = be32(0xFFFFFFFF) + bytes(36)
    blob = bytes(mish) + run + terminator
    b64 = base64.b64encode(blob).decode("ascii")
    escaped = saxutils.escape(volume_name)
    plist = f'''<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
\t<key>resource-fork</key>
\t<dict>
\t\t<key>blkx</key>
\t\t<array>
\t\t\t<dict>
\t\t\t\t<key>Attributes</key>
\t\t\t\t<string>0x0050</string>
\t\t\t\t<key>CFName</key>
\t\t\t\t<string>{escaped}</string>
\t\t\t\t<key>Data</key>
\t\t\t\t<data>
{b64}
</data>
\t\t\t\t<key>ID</key>
\t\t\t\t<string>-1</string>
\t\t\t\t<key>Name</key>
\t\t\t\t<string>{escaped}</string>
\t\t\t</dict>
\t\t</array>
\t</dict>
</dict>
</plist>
'''.encode("utf-8")
    trailer = bytearray(512)
    struct.pack_into(">4sIII", trailer, 0, b"koly", 4, 512, 1)
    struct.pack_into(">QQQQQ", trailer, 16, 0, 0, raw_len, 0, 0)
    struct.pack_into(">II", trailer, 56, 1, 1)
    struct.pack_into(">II", trailer, 80, 0, 0)
    struct.pack_into(">QQ", trailer, 216, raw_len, len(plist))
    struct.pack_into(">II", trailer, 352, 0, 0)
    struct.pack_into(">I", trailer, 488, 1)
    struct.pack_into(">Q", trailer, 492, sectors)
    with open(out_path, "wb") as handle:
        handle.write(raw)
        handle.write(plist)
        handle.write(trailer)


def main():
    if len(sys.argv) < 3:
        print("usage: mkdmg.py <source-dir> <out.dmg> [volume-name]", file=sys.stderr)
        return 2
    source = os.path.abspath(sys.argv[1])
    out_path = os.path.abspath(sys.argv[2])
    volume_name = sys.argv[3] if len(sys.argv) > 3 else "Piko Server"
    if not os.path.isdir(source):
        print("source directory not found: " + source, file=sys.stderr)
        return 2
    mkfs = shutil.which("mkfs.hfsplus") or "/usr/sbin/mkfs.hfsplus"
    if not os.path.exists(mkfs):
        print("mkfs.hfsplus is required (install hfsprogs)", file=sys.stderr)
        return 2

    total = 0
    for root, _, files in os.walk(source):
        for name in files:
            full = os.path.join(root, name)
            if os.path.islink(full):
                print("symbolic links are not supported on the Linux DMG path: " + full, file=sys.stderr)
                return 2
            total += os.path.getsize(full)
    mib = 1024 * 1024
    size = max(32 * mib, int((total * 1.25 + 12 * mib + 4 * mib - 1) // (4 * mib) * (4 * mib)))
    tmp_path = out_path + ".hfs"
    with open(tmp_path, "wb") as handle:
        handle.truncate(size)
    try:
        subprocess.run([mkfs, "-v", volume_name, tmp_path], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        with open(tmp_path, "rb") as handle:
            image = handle.read()
        volume = Volume(image, volume_name)
        volume.populate(source)
        result = volume.finish()
        with open(tmp_path, "wb") as handle:
            handle.write(result)
        fsck = shutil.which("fsck.hfsplus")
        if fsck:
            check = subprocess.run([fsck, "-n", tmp_path], capture_output=True, text=True)
            if check.returncode != 0 or "appears to be OK" not in check.stdout:
                print(check.stdout[-2000:], file=sys.stderr)
                print(check.stderr[-1000:], file=sys.stderr)
                raise RuntimeError("fsck.hfsplus rejected the generated volume")
        udif(result, out_path, volume_name)
    finally:
        if os.path.exists(tmp_path):
            os.unlink(tmp_path)
    print(f"wrote {out_path} ({os.path.getsize(out_path)} bytes)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
