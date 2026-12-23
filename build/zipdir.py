#!/usr/bin/env python3
"""Create a zip archive with a fixed root directory and stable metadata."""

import os
import stat
import sys
import zipfile


def main():
    if len(sys.argv) != 4:
        print("usage: zipdir.py <parent-dir> <out.zip> <root-entry>", file=sys.stderr)
        return 2
    parent, out_path, root_entry = sys.argv[1], sys.argv[2], sys.argv[3]
    root = os.path.join(parent, root_entry)
    if not os.path.isdir(root):
        print("root entry not found: " + root, file=sys.stderr)
        return 1
    with zipfile.ZipFile(out_path, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as archive:
        for current, dirs, files in os.walk(root):
            dirs.sort()
            files.sort()
            rel_dir = os.path.relpath(current, parent).replace(os.sep, "/")
            if current != root:
                info = zipfile.ZipInfo(rel_dir + "/", date_time=(2020, 1, 1, 0, 0, 0))
                info.external_attr = (stat.S_IFDIR | 0o755) << 16
                archive.writestr(info, b"")
            for name in files:
                full = os.path.join(current, name)
                rel = os.path.relpath(full, parent).replace(os.sep, "/")
                st = os.stat(full)
                info = zipfile.ZipInfo(rel, date_time=(2020, 1, 1, 0, 0, 0))
                info.compress_type = zipfile.ZIP_DEFLATED
                info.external_attr = (st.st_mode & 0xFFFF) << 16
                with open(full, "rb") as handle:
                    archive.writestr(info, handle.read())
    print("wrote " + out_path)
    return 0


if __name__ == "__main__":
    sys.exit(main())
