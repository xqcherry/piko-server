#!/usr/bin/env bash
# Build distributable Piko LAN Server packages for the six primary targets.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

VERSION="${VERSION:-0.1.0-dev}"
TOOLS_DIR="${TOOLS_DIR:-$ROOT/.git/qa/tools}"
DIST="${DIST:-$ROOT/dist}"
TARGETS="${TARGETS:-linux-amd64 linux-arm64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64}"
STAGE="$DIST/.stage"
KEEP_STAGE="${KEEP_STAGE:-0}"

GO_BIN="${GO:-go}"
NPM_BIN="${NPM:-npm}"

if ! command -v "$GO_BIN" >/dev/null 2>&1; then
  echo "go not found in PATH (set GO=/path/to/go)" >&2
  exit 1
fi
PYTHON_BIN="${PYTHON:-}"
if [ -z "$PYTHON_BIN" ]; then
  if command -v python3 >/dev/null 2>&1; then
    PYTHON_BIN=python3
  else
    PYTHON_BIN=python
  fi
fi
if ! command -v "$PYTHON_BIN" >/dev/null 2>&1; then
  echo "python3 is required" >&2
  exit 1
fi

if command -v "$NPM_BIN" >/dev/null 2>&1; then
  if [ ! -d web/node_modules ]; then
    (cd web && "$NPM_BIN" ci)
  fi
  (cd web && "$NPM_BIN" run build)
elif [ ! -f web/public/dist/index.html ]; then
  echo "npm not found and web/public/dist is missing; build the web UI first" >&2
  exit 1
else
  echo "npm not found; using existing web/public/dist" >&2
fi

rm -rf "$STAGE"
mkdir -p "$STAGE" "$DIST"

GO_MODULE_LICENSES="$STAGE/.go-licenses"
mkdir -p "$GO_MODULE_LICENSES"
while IFS='|' read -r mod_path mod_version mod_dir; do
  [ -n "$mod_dir" ] || continue
  [ "$mod_path" != "piko.local/server" ] || continue
  if command -v cygpath >/dev/null 2>&1; then
    mod_dir="$(cygpath -u "$mod_dir")"
  fi
  dest="$GO_MODULE_LICENSES/${mod_path//\//_}@${mod_version}"
  mkdir -p "$dest"
  find "$mod_dir" -maxdepth 1 -type f -iname 'LICENSE*' -exec cp {} "$dest/" \;
done < <("$GO_BIN" list -deps -f '{{if .Module}}{{.Module.Path}}|{{.Module.Version}}|{{.Module.Dir}}{{end}}' ./cmd/piko-server | sort -u)

install_licenses() {
  local dest="$1"
  mkdir -p "$dest/licenses"
  cp LICENSE "$dest/LICENSE"
  cp build/licenses/FFmpeg-LGPL-2.1.txt "$dest/licenses/"
  cp build/ffmpeg.sh "$dest/licenses/ffmpeg-build.sh"
  cp build/THIRD-PARTY-NOTICES.txt "$dest/licenses/"
  cp -R "$GO_MODULE_LICENSES" "$dest/licenses/go-modules"
  cp build/README.package.txt "$dest/README.txt"
}

for target in $TARGETS; do
  os="${target%-*}"
  arch="${target#*-}"
  case "$os/$arch" in
    linux/amd64|linux/arm64|darwin/amd64|darwin/arm64|windows/amd64|windows/arm64) ;;
    *) echo "unsupported target: $target" >&2; exit 1 ;;
  esac
  case "$os" in
    linux) goos=linux ;;
    darwin) goos=darwin ;;
    windows) goos=windows ;;
  esac
  case "$arch" in
    amd64) goarch=amd64 ;;
    arm64) goarch=arm64 ;;
  esac
  ext=""
  [ "$os" = "windows" ] && ext=".exe"

  tool_dir="$TOOLS_DIR/$os-$arch"
  for tool in ffmpeg ffprobe; do
    if [ ! -f "$tool_dir/$tool$ext" ]; then
      echo "missing media tool: $tool_dir/$tool$ext" >&2
      echo "prepare the FFmpeg 8.1.4 tools with build/ffmpeg.sh or set TOOLS_DIR" >&2
      exit 1
    fi
  done

  name="Piko-LAN-Server-$VERSION-$os-$arch"
  work="$STAGE/$name"
  mkdir -p "$work"
  echo "building $target"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" "$GO_BIN" build -trimpath -buildvcs=false \
    -ldflags "-s -w -X piko.local/server/internal/server.Version=$VERSION" \
    -o "$work/piko-server$ext" ./cmd/piko-server

  if [ "$os" = "linux" ]; then
    if ! command -v tar >/dev/null 2>&1; then
      echo "tar is required for Linux packages" >&2
      exit 1
    fi
    pkg="$work/$name"
    mkdir -p "$pkg/bin"
    mv "$work/piko-server" "$pkg/piko-server"
    cp "$tool_dir/ffmpeg" "$pkg/bin/ffmpeg"
    cp "$tool_dir/ffprobe" "$pkg/bin/ffprobe"
    chmod 0755 "$pkg/piko-server" "$pkg/bin/ffmpeg" "$pkg/bin/ffprobe"
    install_licenses "$pkg"
    tar --sort=name --mtime='UTC 2020-01-01' --owner=0 --group=0 --numeric-owner \
      -czf "$DIST/$name.tar.gz" -C "$work" "$name"
    echo "  -> $DIST/$name.tar.gz"
  elif [ "$os" = "windows" ]; then
    pkg="$work/$name"
    mkdir -p "$pkg/bin"
    mv "$work/piko-server.exe" "$pkg/piko-server.exe"
    cp "$tool_dir/ffmpeg.exe" "$pkg/bin/ffmpeg.exe"
    cp "$tool_dir/ffprobe.exe" "$pkg/bin/ffprobe.exe"
    install_licenses "$pkg"
    "$PYTHON_BIN" build/zipdir.py "$work" "$DIST/$name.zip" "$name"
    echo "  -> $DIST/$name.zip"
  else
    app="$work/dmgroot/Piko LAN.app"
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources/bin"
    mv "$work/piko-server" "$app/Contents/MacOS/piko-server"
    cp "$tool_dir/ffmpeg" "$app/Contents/Resources/bin/ffmpeg"
    cp "$tool_dir/ffprobe" "$app/Contents/Resources/bin/ffprobe"
    chmod 0755 "$app/Contents/MacOS/piko-server" \
      "$app/Contents/Resources/bin/ffmpeg" "$app/Contents/Resources/bin/ffprobe"
    sed "s/__VERSION__/$VERSION/g" build/macos/Info.plist.in > "$app/Contents/Info.plist"
    install_licenses "$app/Contents/Resources"
    cp build/README.package.txt "$work/dmgroot/README.txt"
    cp LICENSE "$work/dmgroot/LICENSE"
    cp -R "$app/Contents/Resources/licenses" "$work/dmgroot/licenses"

    if [ -n "${MACOS_SIGN_IDENTITY:-}" ]; then
      if [ "$(uname -s)" != "Darwin" ] || ! command -v codesign >/dev/null 2>&1; then
        echo "MACOS_SIGN_IDENTITY requires macOS codesign" >&2
        exit 1
      fi
      codesign --force --deep --timestamp --options runtime \
        --sign "$MACOS_SIGN_IDENTITY" "$app"
    elif [ "$(uname -s)" = "Darwin" ] && command -v codesign >/dev/null 2>&1; then
      codesign --force --deep --sign - "$app"
    fi
    out="$DIST/$name.dmg"
    if [ "$(uname -s)" = "Darwin" ] && command -v hdiutil >/dev/null 2>&1; then
      hdiutil create -volname "Piko LAN" -srcfolder "$work/dmgroot" -ov -format UDZO "$out"
    else
      "$PYTHON_BIN" build/mkdmg.py "$work/dmgroot" "$out" "Piko LAN"
    fi
    if [ -n "${MACOS_NOTARY_PROFILE:-}" ]; then
      if [ "$(uname -s)" != "Darwin" ] || ! command -v xcrun >/dev/null 2>&1; then
        echo "MACOS_NOTARY_PROFILE requires macOS notarytool" >&2
        exit 1
      fi
      xcrun notarytool submit "$out" --keychain-profile "$MACOS_NOTARY_PROFILE" --wait
      xcrun stapler staple "$out"
    fi
    echo "  -> $out"
  fi
done

if [ "$KEEP_STAGE" != "1" ]; then
  rm -rf "$STAGE"
fi
(cd "$DIST" && find . -maxdepth 1 -type f \( -name 'Piko-LAN-Server-*.tar.gz' -o -name 'Piko-LAN-Server-*.zip' -o -name 'Piko-LAN-Server-*.dmg' \) -print0 \
  | sort -z | xargs -0 -r sha256sum > SHA256SUMS)
echo "checksums: $DIST/SHA256SUMS"
