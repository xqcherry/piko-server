# Piko LAN 服务端

简体中文 | [English](README.en.md)

> 本仓库是 [Piko LAN 客户端](https://github.com/xqcherry/piko-client) 的配套局域网服务端。Piko LAN 客户端基于 [NihilDigit/piko](https://github.com/NihilDigit/piko) 二次开发，原项目的既有功能完整保留在客户端分支中。本仓库只实现局域网服务端，不重复介绍原项目功能；原项目功能请查看 [上游项目](https://github.com/NihilDigit/piko) 和 [Piko LAN 客户端说明](https://github.com/xqcherry/piko-client)。
>
> 感谢原作者 NihilDigit 和所有 Piko 贡献者。本项目是非官方配套组件，与上游项目官方无关。

[![Windows、macOS、Linux](https://img.shields.io/badge/server-Windows%20%2F%20macOS%20%2F%20Linux-126B58)](https://github.com/xqcherry/piko-server/releases/latest)
[![Android 客户端](https://img.shields.io/badge/Piko_LAN-Android-2563EB?logo=android&logoColor=white)](https://github.com/xqcherry/piko-client)
[![Release](https://img.shields.io/badge/release-GitHub-2563EB?logo=github)](https://github.com/xqcherry/piko-server/releases/latest)
[![AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0-or--later-5755A5)](LICENSE)

**在电脑上选择共享目录，手机就可以通过局域网播放原画视频、浏览原图。**

<p align="center">
  <img src="docs/screenshots/overview.png" width="900" alt="Piko LAN 管理页：媒体统计、共享目录、图片开关与手机连接">
</p>

## 功能

- **浏览器管理**：管理员登录、共享目录管理、设置、扫描任务和设备授权管理。
- **本机媒体索引**：递归扫描共享目录中的视频和图片，提取视频信息和时长，生成封面，跳过损坏文件并支持重新扫描。
- **局域网配对**：一次性二维码或 8 位配对码，HTTPS 自签证书，客户端固定校验证书指纹，已配对设备可以撤销。
- **原画播放**：视频按 Range 分段直放，支持客户端拖动定位、续播和全片播放。
- **图片共享**：按目录控制是否共享图片，支持 JPG、JPEG、PNG、WebP、GIF，提供缩略图和原图接口。
- **多种部署方式**：提供 Windows、macOS、Linux 的 amd64 与 arm64 分发包，以及 Docker 镜像。
- **本地运行**：不需要登录网盘账号，也不依赖 Jellyfin、WebDAV 等外部媒体服务。

## 下载

- 从 [GitHub Releases](https://github.com/xqcherry/piko-server/releases/latest) 下载 Windows、macOS、Linux 安装包和 `SHA256SUMS.txt`。
- Docker 镜像：`ghcr.io/xqcherry/piko-server`（可以使用 `latest`，也可以固定到具体版本号）。
- macOS 分发包未做 Apple Developer ID 签名与公证，首次打开可能需要在系统设置的「隐私与安全性」中放行。
- Windows 分发包未做代码签名，首次运行时可能出现 SmartScreen 提示。

## 快速开始

1. 启动服务端，在电脑上打开管理页 `http://127.0.0.1:9527`，首次使用时设置至少 10 位的管理员密码。
2. 在「共享目录」中添加要共享的视频或图片目录。默认只共享视频；需要共享图片时，为对应目录开启「共享图片」。支持 JPG、JPEG、PNG、WebP、GIF；单张图片上限为 128 MiB、6400 万像素、最长边 32768 像素。
3. 在「设置」中选择手机可以访问到的局域网地址，确认手机接口端口（默认 `9528`）后保存。
4. 回到「概览」点击「连接手机」，或在「设备管理」中生成一次性配对二维码。
5. 在手机客户端打开 [Piko LAN 客户端](https://github.com/xqcherry/piko-client)，选择「本地服务器」→「添加服务器」，扫码或手动输入地址、端口和配对码。

配对成功后，手机即可浏览共享目录中的视频和图片。配对码是一次性的，设备授权可以在服务端「设备管理」中查看和撤销。

## 运行参数

| 参数 | 说明 |
| --- | --- |
| `-data <目录>` | 数据目录；保存设置、管理员密码、设备令牌、证书身份和封面缓存 |
| `-port <端口>` | 管理页监听端口，默认 `9527` |
| `-admin-host <地址>` | 管理页监听地址，默认 `127.0.0.1` |
| `-container-ip <IPv4>` | Docker 部署时在管理页展示的局域网 IPv4 地址 |
| `-no-browser` | 不自动打开管理页浏览器 |
| `-version` | 打印版本后退出 |

原生运行时，管理页默认只监听本机回环地址。局域网手机连接使用服务端设置的局域网地址和手机接口端口（默认 `9528`）。

## Docker 部署

可以使用以下 Compose 配置部署服务端。容器内的 `/media` 是共享媒体目录，管理页中看到的目录路径应以 `/media/...` 开头。

```yaml
services:
  piko-server:
    image: ghcr.io/xqcherry/piko-server:latest
    container_name: piko-server
    restart: unless-stopped
    ports:
      - "127.0.0.1:9527:9527"
      - "192.168.1.10:9528:9528"
    environment:
      PIKO_CONTAINER_IP: "192.168.1.10"
    volumes:
      - ./data:/data
      - /path/to/videos:/media/videos:ro
      - /path/to/photos:/media/photos:ro
    command: ["-data=/data", "-no-browser", "-admin-host=0.0.0.0"]
```

部署步骤：

```bash
mkdir -p piko-lan/data
cd piko-lan
# 创建 compose.yaml 后启动
docker compose up -d
docker compose logs -f --tail=50
```

注意事项：

- `PIKO_CONTAINER_IP` 必须是手机能访问到的私网 IPv4，例如 `192.168.1.10`；不能填写公网 IP 或 `127.0.0.1`。
- 管理页只绑定宿主机 `127.0.0.1:9527`，不要把它直接暴露到公网。
- 手机接口端口 `9528` 需要绑定到局域网地址；如果电脑防火墙开启，需要允许局域网访问该端口。
- 每个宿主机媒体目录分别挂载到 `/media/<名称>`，然后在管理页中添加对应的容器内路径。
- `./data` 保存服务端全部配置和设备状态，升级前先停止服务并备份该目录。
- 更新镜像时先执行 `docker compose pull`，再执行 `docker compose up -d`。

## 系统要求

- 服务端支持 Windows 10+、macOS 11+、Linux，提供 amd64 和 arm64 版本。
- 需要一台和手机处于同一局域网的电脑或服务器。
- 手机端需要 Android 8.0 或更高版本。
- 使用 Docker 部署时，需要 Docker 和 Docker Compose。

## 网络与安全

- 管理页只监听本机回环地址，建议通过本机浏览器或 SSH 端口转发访问。
- 手机接口使用 HTTPS 和自签证书，客户端首次配对时固定证书指纹。
- 配对码一次性使用；设备丢失或不再使用时，可在「设备管理」中撤销授权。
- 服务端只应部署在局域网或受信任的内网中，不要将管理端口或手机接口端口直接映射到公网。
- 需要远程访问时，建议使用 WireGuard、Tailscale 或 SSH 隧道。
- 数据目录包含管理员密码摘要、设备凭据、证书身份和封面缓存；升级或迁移前请先备份。

## 常见问题

**macOS 打开应用提示无法验证？**

当前分发包未做 Apple Developer ID 签名与公证。请在「隐私与安全性」中允许该应用，或使用右键“打开”。如需长期分发，可使用自己的 Apple 开发者证书签名。

**Windows 首次运行出现 SmartScreen 提示？**

当前分发包未做代码签名，可以点击“更多信息”→“仍要运行”。如果不接受该提示，请自行使用代码签名证书签名后再分发。

**手机找不到服务端？**

确认手机和电脑连接同一局域网，服务端已启动，`9528` 端口未被防火墙拦截，并且路由器没有开启 AP 隔离或访客网络隔离。Docker 部署时还要确认 `PIKO_CONTAINER_IP` 填写的是宿主机的局域网 IP。

**图片列表为空？**

服务端默认只共享视频。请在管理页为对应目录开启「共享图片」，保存后等待扫描完成；支持 JPG、JPEG、PNG、WebP 和 GIF。

**Docker 里添加目录提示路径不存在？**

管理页运行在容器内，只能看到 compose 中挂载的目录。请把宿主机目录挂载到 `/media/<名称>`，然后在管理页中添加 `/media/<名称>`，不要填写宿主机的绝对路径。

**如何升级或迁移服务端？**

先停止服务端，备份数据目录，再替换程序或更新 Docker 镜像。保留原数据目录即可保留设置、设备授权和封面缓存；跨机器迁移后如果目录路径或局域网地址变化，需要重新添加目录或重新配对。

**从源码运行需要什么？**

准备 Go 1.26+、Node.js 和 npm，并确保 `ffmpeg`、`ffprobe` 在 PATH 中：

```sh
(cd web && npm ci && npm run build)
go run ./cmd/piko-server
```

## 许可与致谢

本项目以 [AGPL-3.0-or-later](LICENSE) 许可证发布。原项目 Piko 的版权归原作者及贡献者所有；Piko LAN 客户端完整保留原项目功能，具体说明请查看 [NihilDigit/piko](https://github.com/NihilDigit/piko) 和 [Piko LAN 客户端](https://github.com/xqcherry/piko-client)。

随包分发的 FFmpeg 为 LGPL-2.1-or-later 构建，详细说明见 [FFmpeg 和第三方许可](build/THIRD-PARTY-NOTICES.txt)。
