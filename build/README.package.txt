Piko Server
===========

局域网视频服务端：在电脑上运行，用浏览器管理目录和设备，Android 客户端
配对后直接播放原画。无需云盘账号，也不依赖 Jellyfin 或 WebDAV。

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

包内容
------
  piko-server            服务端本体（Windows 为 piko-server.exe）
  bin/ffmpeg             随包附带的通用媒体工具
  bin/ffprobe
  licenses/              FFmpeg LGPL 许可、源码构建说明与 Go 依赖许可
  LICENSE                AGPL-3.0

数据目录保存设置、管理员密码、设备令牌、证书身份与封面缓存。升级时保留
该目录即可保留全部配置；移除共享目录不会删除你的源视频文件。

FFmpeg 为 LGPL 2.1+ 构建，源码与构建脚本信息见 licenses/。

