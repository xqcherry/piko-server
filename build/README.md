# Piko Server 打包与容器

正式分发脚本覆盖 Linux、Windows、macOS 的 amd64 与 arm64，以及 Docker。
所有产物输出到 `dist/`（不纳入 Git）。

## 前置

- Go 1.26+，`go` 在 PATH（或 `GO=/path/to/go`）
- Node.js/npm（构建 Vue 管理页；已有 `web/public/dist` 时可离线）
- `tar`、`zip`、`python3`
- 六个目标的 FFmpeg/FFprobe（LGPL 2.1+ 构建）放在
  `.git/qa/tools/<os>-<arch>/`，或用 `TOOLS_DIR` 指定。工具由
  `build/ffmpeg.sh` 基于 FFmpeg 8.1.4 构建，随包附带
  `licenses/FFmpeg-LGPL-2.1.txt`、`licenses/ffmpeg-build.sh` 与
  `licenses/THIRD-PARTY-NOTICES.txt`
- Linux 上生成 macOS DMG 需要 `mkfs.hfsplus`（`hfsprogs`）；
  macOS 上自动改用 `hdiutil`。可选 `fsck.hfsplus` 校验镜像。

## 构建分发包

```bash
VERSION=0.1.0-dev bash build/package.sh
# 只构建部分目标：
TARGETS="linux-amd64" VERSION=0.1.0-dev bash build/package.sh
```

产物：

- `piko-server-<版本>-linux-amd64.tar.gz` / `linux-arm64.tar.gz`
- `piko-server-<版本>-windows-amd64.zip` / `windows-arm64.zip`
- `piko-server-<版本>-darwin-amd64.dmg` / `darwin-arm64.dmg`
  （内含 `Piko Server.app`，`Contents/Resources/bin` 放置媒体工具）
- `SHA256SUMS`

每个包内含服务端本体、`bin/ffmpeg`、`bin/ffprobe`、`licenses/`、
`LICENSE` 与说明文件。

### macOS 签名与公证

默认产物未签名。在 macOS 上可设置：

```bash
MACOS_SIGN_IDENTITY="Developer ID Application: ..." \
MACOS_NOTARY_PROFILE="piko-notary" \
VERSION=0.1.0 bash build/package.sh
```

这会调用 `codesign --options runtime --timestamp`、`notarytool submit --wait`
与 `stapler staple`。缺少证书或 Apple 开发者账号时脚本不会伪造签名，
相应平台必须按“未验证”记录。

## Docker

```bash
TARGETS="linux-amd64 linux-arm64" bash build/package.sh
VERSION=0.1.0-dev bash build/docker.sh
```

镜像基于 `scratch`，只含静态服务端、随包媒体工具与许可文件。
`-data=/data`，管理端口 9527 只应在宿主机回环发布；手机端口 9528 按需
发布到局域网。容器内管理监听 `0.0.0.0`，由 Docker 端口映射限制外部访问。
配对地址由显式私网 IPv4 配置提供：

```bash
cd build
PIKO_VERSION=0.1.0-dev \
PIKO_ARCH=amd64 \
PIKO_CONTAINER_IP=192.168.1.10 \
PIKO_DATA_DIR=/srv/piko/data \
PIKO_MEDIA_DIR=/srv/media \
docker compose up -d
```

`PIKO_CONTAINER_IP` 必须是 RFC1918 私网 IPv4（`10/8`、`172.16/12`、
`192.168/16`），否则服务端拒绝启动。桥接网络下填手机可访问的宿主机
局域网 IP；使用 macvlan 等直连容器网络时填容器自身 IP。管理页仅在
`http://127.0.0.1:9527` 可达（由 `compose.yaml` 的
`127.0.0.1:9527:9527` 保证）。

镜像也可手工运行：

```bash
docker run -d --name piko-server \
  -p 127.0.0.1:9527:9527 -p 9528:9528 \
  -e PIKO_CONTAINER_IP=192.168.1.10 \
  -v piko-data:/data -v /path/to/videos:/media:ro \
  piko-server:0.1.0-dev-amd64
```
