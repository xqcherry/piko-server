#!/usr/bin/env bash
# Build our two optional, file-only tools. Caller supplies unpacked, verified FFmpeg source and Zig.
set -euo pipefail
: "${FFMPEG_SRC:?set FFMPEG_SRC to FFmpeg 8.1.4}"
: "${ZIG:?set ZIG to zig 0.14.1}"
out="$(pwd)/$1"
case "$1" in
 linux-*) os=linux; abi=linux-musl ;;
 windows-*) os=mingw32; abi=windows-gnu ;;
 darwin-*) os=darwin; abi=macos-none ;;
 *) exit 2 ;;
esac
case "$1" in
 *-amd64) arch=x86_64 ;;
 *-arm64) arch=aarch64 ;;
 *) exit 2 ;;
esac
target=$arch-$abi
mkdir -p "$out";cd "$out"
cat >cc <<EOF
#!/usr/bin/env bash
args=()
for arg in "\$@"; do
  case "\$arg" in
    -Wl,--pic-executable,*|-Wl,-dynamic,-search_paths_first) continue;;
  esac
  args+=("\$arg")
done
exec "$ZIG" cc -target "$target" -fno-sanitize=undefined -fno-sanitize=address "\${args[@]}"
EOF
chmod +x cc
extra=()
if [ "$os" = linux ]; then extra+=(--extra-ldflags=-static);fi
if [ "$os" = darwin ]; then extra+=(--disable-securetransport --disable-videotoolbox --disable-audiotoolbox --disable-appkit --disable-coreimage);fi
if [ ! -s ffbuild/config.mak ];then
 "$FFMPEG_SRC/configure" --arch="$arch" --target-os="$os" --enable-cross-compile \
 --cc="$out/cc" --ld="$out/cc" --ar="$ZIG ar" --ranlib="$ZIG ranlib" --nm="${NM:-nm}" \
 --disable-stripping --disable-debug --disable-asm --disable-x86asm --disable-autodetect \
 --disable-network --disable-everything --disable-doc --disable-avdevice \
 --enable-small --enable-static --disable-shared --enable-ffmpeg --enable-ffprobe \
 --enable-protocol=file,pipe \
 --enable-demuxer=mov,matroska,avi,flv,asf,mpegps,mpegts,ogg \
 --enable-parser=aac,aac_latm,ac3,av1,h264,hevc,mpeg4video,mpegaudio,mpegvideo,opus,vc1,vorbis,vp8,vp9,vvc \
 --enable-decoder=h264,hevc,mpeg1video,mpeg2video,mpeg4,mjpeg,flv,h263,vp8,vp9,theora,wmv1,wmv2,wmv3,vc1,prores,msmpeg4v3,aac,mp3,ac3,vorbis,opus \
 --enable-muxer=image2,image2pipe --enable-encoder=mjpeg \
 --enable-filter=scale,format,transpose,hflip,vflip,null --disable-gpl --disable-nonfree "${extra[@]}"
fi
make -j"${JOBS:-2}" V=0
file ffmpeg* ffprobe*
