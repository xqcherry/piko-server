#!/usr/bin/env bash
# Build the scratch-based Piko Server container image from packaged Linux files.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT"

VERSION="${VERSION:-0.1.0-dev}"
DIST="${DIST:-$ROOT/dist}"
IMAGE="${IMAGE:-piko-server}"
ARCHES="${ARCHES:-amd64 arm64}"
PLATFORM="${PLATFORM:-}"
CONTEXT="$DIST/.docker-context"

rm -rf "$CONTEXT"
mkdir -p "$CONTEXT"
HAVE_BUILDX=0
if docker buildx version >/dev/null 2>&1; then
  HAVE_BUILDX=1
fi
for arch in $ARCHES; do
  tarball="$DIST/piko-server-$VERSION-linux-$arch.tar.gz"
  if [ ! -f "$tarball" ]; then
    echo "missing $tarball; run build/package.sh first (TARGETS=linux-$arch)" >&2
    exit 1
  fi
  tar -xzf "$tarball" -C "$CONTEXT"
  mv "$CONTEXT/piko-server-$VERSION-linux-$arch" "$CONTEXT/linux-$arch"
  platform="${PLATFORM:-linux/$arch}"
  echo "building $IMAGE:$VERSION-$arch ($platform)"
  if [ "$HAVE_BUILDX" = "1" ]; then
    docker buildx build --platform "$platform" --load \
      --build-arg "PIKO_ARCH=$arch" \
      --build-arg "PIKO_VERSION=$VERSION" \
      -f build/Dockerfile \
      -t "$IMAGE:$VERSION-$arch" \
      "$CONTEXT"
  else
    # Classic builder cannot create foreign-platform images; import a rootfs
    # tar with the same layout and metadata as build/Dockerfile.
    rootfs="$CONTEXT/rootfs-$arch"
    mkdir -p "$rootfs/app" "$rootfs/data"
    cp -a "$CONTEXT/linux-$arch/." "$rootfs/app/"
    tar -C "$rootfs" -cf "$CONTEXT/rootfs-$arch.tar" .
    docker import --platform "$platform" \
      --change 'ENV PIKO_ADMIN_HOST=0.0.0.0' \
      --change 'WORKDIR /data' \
      --change 'EXPOSE 9527 9528' \
      --change 'VOLUME ["/data"]' \
      --change 'ENTRYPOINT ["/app/piko-server"]' \
      --change 'CMD ["-data=/data", "-no-browser", "-admin-host=0.0.0.0"]' \
      --change "LABEL org.opencontainers.image.title=\"Piko Server\" org.opencontainers.image.version=\"$VERSION\" org.opencontainers.image.licenses=\"AGPL-3.0-only\" local.piko.arch=\"$arch\"" \
      "$CONTEXT/rootfs-$arch.tar" "$IMAGE:$VERSION-$arch"
  fi
done
rm -rf "$CONTEXT"
