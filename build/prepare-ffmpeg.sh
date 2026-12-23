#!/usr/bin/env bash
# Reproducibly prepare the six FFmpeg/FFprobe pairs used in release packages.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

FFMPEG_VERSION="${FFMPEG_VERSION:-8.1.4}"
FFMPEG_SHA256="8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac"
FFMPEG_URL="https://ffmpeg.org/releases/ffmpeg-${FFMPEG_VERSION}.tar.xz"
WORK_DIR="${FFMPEG_WORK_DIR:-$ROOT/build/.cache}"
OUT_ROOT="${TOOLS_DIR:-$ROOT/build/tools}"
BUILD_ROOT="${FFMPEG_BUILD_DIR:-$WORK_DIR/build}"
ZIG_VERSION="${ZIG_VERSION:-0.14.1}"

if [ "$#" -gt 0 ]; then
  TARGETS=("$@")
else
  TARGETS=(linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64)
fi

if [ -z "${PYTHON:-}" ]; then
  if command -v python3 >/dev/null 2>&1; then
    PYTHON=python3
  else
    PYTHON=python
  fi
fi

mkdir -p "$WORK_DIR" "$OUT_ROOT" "$BUILD_ROOT"
FFMPEG_SRC="$WORK_DIR/ffmpeg-${FFMPEG_VERSION}"
ensure_toolchain() {
  if [ ! -d "$FFMPEG_SRC" ]; then
    tarball="$WORK_DIR/ffmpeg-${FFMPEG_VERSION}.tar.xz"
    if [ ! -f "$tarball" ]; then
      echo "downloading FFmpeg ${FFMPEG_VERSION}"
      curl -fL --retry 3 --retry-delay 2 "$FFMPEG_URL" -o "$tarball"
    fi
    printf '%s  %s\n' "$FFMPEG_SHA256" "$tarball" | sha256sum -c -
    tar -C "$WORK_DIR" -xJf "$tarball"
    rm -f "$tarball"
  fi
  if [ -z "${ZIG:-}" ]; then
    zig_venv="$WORK_DIR/zig-${ZIG_VERSION}"
    if [ ! -x "$zig_venv/bin/python" ]; then
      "$PYTHON" -m venv "$zig_venv"
    fi
    "$zig_venv/bin/python" -m pip install --quiet --disable-pip-version-check "ziglang==${ZIG_VERSION}"
    ZIG="$("$zig_venv/bin/python" -c 'import os, ziglang; print(os.path.join(os.path.dirname(ziglang.__file__), "zig"))')"
  fi
  if [ ! -x "$ZIG" ]; then
    echo "zig compiler not found: $ZIG" >&2
    exit 1
  fi
  export FFMPEG_SRC ZIG
}
for target in "${TARGETS[@]}"; do
  ext=""
  case "$target" in
    windows-*) ext=".exe" ;;
  esac
  dir="$OUT_ROOT/$target"
  if [ "${FORCE_REBUILD:-0}" != "1" ] &&
     [ -f "$dir/ffmpeg$ext" ] && [ -f "$dir/ffprobe$ext" ] && [ -f "$dir/config.h" ]; then
    echo "== using cached media tools for ${target}"
  else
    echo "== preparing media tools for ${target}"
    ensure_toolchain
    mkdir -p "$dir"
    (cd "$BUILD_ROOT" && bash "$ROOT/build/ffmpeg.sh" "$target")
    build_dir="$BUILD_ROOT/$target"
    for tool in ffmpeg ffprobe; do
      if [ ! -f "$build_dir/$tool$ext" ]; then
        echo "missing built tool: $build_dir/$tool$ext" >&2
        exit 1
      fi
      cp "$build_dir/$tool$ext" "$dir/$tool$ext"
    done
    if [ ! -f "$build_dir/config.h" ]; then
      echo "missing FFmpeg config.h for $target" >&2
      exit 1
    fi
    cp "$build_dir/config.h" "$dir/config.h"
  fi
  if [ ! -f "$dir/config.h" ]; then
    echo "missing FFmpeg config.h for $target" >&2
    exit 1
  fi
  grep -q '#define FFMPEG_LICENSE "LGPL version 2.1 or later"' "$dir/config.h" || {
    echo "unexpected FFmpeg license configuration for $target" >&2
    exit 1
  }
  grep -q '#define CONFIG_GPL 0' "$dir/config.h" || {
    echo "GPL components enabled for $target" >&2
    exit 1
  }
  grep -q '#define CONFIG_NONFREE 0' "$dir/config.h" || {
    echo "non-free components enabled for $target" >&2
    exit 1
  }
  echo "   $target OK"
done
