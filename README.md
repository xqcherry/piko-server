# Piko LAN Server

配合 [Piko LAN 客户端](https://github.com/xqcherry/piko-client) 使用的局域网媒体服务端。本项目是 Piko 二开方案的配套组件，与 [NihilDigit/piko](https://github.com/NihilDigit/piko) 官方无关，遵循 **AGPL-3.0-or-later** 许可证。

## 功能

- 浏览器管理：管理员登录、共享目录管理、设置与设备授权管理。
- 本机媒体索引：递归扫描视频和图片，FFprobe 提取信息、FFmpeg 生成封面，跳过损坏文件并支持增量扫描。
- 局域网配对：一次性二维码/8 位配对码、HTTPS 自签证书与 SHA-256 指纹固定、设备撤销。
- 原画播放：视频 Range 分段直放，手机端可拖动定位和续播。
- 图片共享：按目录选择是否共享 JPG/JPEG/PNG/WebP/GIF，提供混合分页、缩略图与原图接口。
- 分发与部署：Windows ZIP、macOS `.app`/DMG、Linux tar.gz（amd64/arm64）、Docker 与 Compose。

## 快速开始

```bash
# Linux 分发包解压后直接运行（默认管理页 http://127.0.0.1:9527）
./piko-server
```

打包与 Docker 用法见 [build/README.md](build/README.md)。

## 许可证

[AGPL-3.0-or-later](LICENSE)。随包分发的 FFmpeg 为 LGPL-2.1-or-later 构建，说明见 [build/THIRD-PARTY-NOTICES.txt](build/THIRD-PARTY-NOTICES.txt)。
