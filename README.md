# Piko LAN 服务端

> [Piko LAN 客户端](https://github.com/xqcherry/piko-client) 基于 [NihilDigit/piko](https://github.com/NihilDigit/piko) 二次开发。本仓库是为该非官方客户端独立开发的配套服务端。感谢原作者 NihilDigit 和所有 Piko 贡献者。

[![Windows、macOS、Linux](https://img.shields.io/badge/server-Windows%20%2F%20macOS%20%2F%20Linux-126B58)](build/README.md)
[![Android 客户端](https://img.shields.io/badge/Piko_LAN-Android-2563EB?logo=android&logoColor=white)](https://github.com/xqcherry/piko-client)
[![AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-5755A5)](LICENSE)

**在电脑上选好共享目录，手机就能通过局域网播放原画视频、浏览原图。**

![Piko Server 管理页：媒体统计、共享目录、图片开关与手机连接](docs/screenshots/overview.png)

## 快速开始

1. 启动服务端，在电脑上打开 [管理页](http://127.0.0.1:9527)，首次使用时设置管理密码。
2. 添加共享目录。默认只共享视频，想看照片时为对应目录开启「共享图片」。
3. 在「设置」中选择电脑的局域网地址并保存。回到「概览」点击「连接手机」，用 [Android 客户端](https://github.com/xqcherry/piko-client) 扫码连接。

## 从源码运行

准备 Go 1.26+、Node.js、npm，并确保 `ffmpeg` 和 `ffprobe` 在 PATH 中。

```sh
(cd web && npm ci && npm run build)
go run ./cmd/piko-server
```

[打包与 Docker 部署](build/README.md) · [AGPL-3.0-or-later](LICENSE) · [FFmpeg 和第三方许可](build/THIRD-PARTY-NOTICES.txt)
