Piko Server
===========

局域网媒体服务端：在电脑上运行，用浏览器管理目录和设备，Android 客户端
配对后直接播放原画、浏览图片。无需云盘账号，也不依赖 Jellyfin 或 WebDAV。

启动
----
Linux:
  ./piko-server
macOS:
  双击 Piko Server.app（首次启动会打开管理页；已随包附带服务端本体）
  macOS 未签名/未公证的本地构建可能被 Gatekeeper 拦截，请使用右键“打开”
  或在允许后运行；正式签名与公证需在 macOS 上使用开发者证书完成。
Windows:
  piko-server.exe

可选参数:
  -data <目录>        数据目录（默认是当前用户配置目录下的 PikoServer）
  -port <端口>        WebUI 端口（默认 9527，只监听本机）
  -no-browser         不自动打开浏览器
  -version            打印版本
  其余参数见 piko-server -help。

管理页默认地址：http://127.0.0.1:9527
首次打开时设置至少 10 位的管理员密码；在“设置”中选择本机局域网地址并
启用手机接口（默认端口 9528），然后在“设备管理”生成一次性配对码。

共享图片
--------
新建和已有目录默认只共享视频。在管理页选择“共享目录”，按目录开启
“共享图片”后会自动扫描子目录。支持 JPG、JPEG、PNG、WebP 和 GIF。
已配对设备可读取原图（含照片自身的元数据）。关闭后立即停止提供图片并清除
服务端对应缩略图，不删除原文件。手机上刷新目录即可更新。
单张图片上限为 128 MiB、6400 万像素，最长边 32768 像素。

包内容
------
  piko-server            服务端本体（Windows 为 piko-server.exe）
  bin/ffmpeg             随包附带的通用媒体工具
  bin/ffprobe
  licenses/              FFmpeg LGPL 许可、源码构建说明与 Go 依赖许可
  LICENSE                AGPL-3.0

数据目录保存设置、管理员密码、设备令牌、证书身份与封面缓存。升级时保留
该目录即可保留全部配置。升级前先停服并备份数据目录；切回旧版时请还原备份。

FFmpeg 为 LGPL 2.1+ 构建，源码与构建脚本信息见 licenses/。

