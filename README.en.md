# Piko LAN Server

[简体中文](README.md) | English

> This repository provides the LAN server for the [Piko LAN Client](https://github.com/xqcherry/piko-client). Piko LAN Client is an unofficial fork of [NihilDigit/piko](https://github.com/NihilDigit/piko), and all existing features of the original project remain available in the client branch. This repository only implements the LAN server and does not repeat the original project's feature documentation; see the [upstream project](https://github.com/NihilDigit/piko) and the [Piko LAN Client README](https://github.com/xqcherry/piko-client) for those features.
>
> Thanks to NihilDigit and all Piko contributors. This is an unofficial companion project and is not affiliated with the upstream project.

[![Windows, macOS, Linux](https://img.shields.io/badge/server-Windows%20%2F%20macOS%20%2F%20Linux-126B58)](https://github.com/xqcherry/piko-server/releases/latest)
[![Android client](https://img.shields.io/badge/Piko_LAN-Android-2563EB?logo=android&logoColor=white)](https://github.com/xqcherry/piko-client)
[![Release](https://img.shields.io/badge/release-GitHub-2563EB?logo=github)](https://github.com/xqcherry/piko-server/releases/latest)
[![AGPL-3.0-or-later](https://img.shields.io/badge/license-AGPL--3.0--or--later-5755A5)](LICENSE)

**Choose shared folders on your computer, then browse original-quality videos and images from your phone over the local network.**

<p align="center">
  <img src="docs/screenshots/overview.png" width="900" alt="Piko LAN admin page: media statistics, shared folders, image switches, and phone connection">
</p>

## Features

- **Browser-based administration**: administrator login, shared-folder management, settings, scan tasks, and device authorization management.
- **Local media index**: recursively scans shared folders for videos and images, extracts video information and duration, generates covers, skips damaged files, and supports rescanning.
- **LAN pairing**: one-time QR code or 8-character pairing code, HTTPS with a self-signed certificate, certificate fingerprint pinning in the client, and revocable device authorizations.
- **Original-quality playback**: videos are served directly with HTTP Range requests, supporting seeking, resume, and full-video playback on the client.
- **Image sharing**: image sharing is enabled per folder; supports JPG, JPEG, PNG, WebP, and GIF, with thumbnail and original-image endpoints.
- **Multiple deployment options**: Windows, macOS, and Linux packages for amd64 and arm64, plus a Docker image.
- **Runs locally**: no cloud-drive account is required, and no external media service such as Jellyfin or WebDAV is needed.

## Download

- Download Windows, macOS, and Linux packages plus `SHA256SUMS.txt` from [GitHub Releases](https://github.com/xqcherry/piko-server/releases/latest).
- Docker image: `ghcr.io/xqcherry/piko-server` (`latest` or a specific version number).
- macOS packages are not signed or notarized with an Apple Developer ID. On first launch, allow the app in **System Settings → Privacy & Security** if needed.
- Windows packages are not code-signed and may show a SmartScreen warning on first launch.

## Quick start

1. Start the server, open the admin page at `http://127.0.0.1:9527` on the computer, and set an administrator password of at least 10 characters.
2. Add the video or image folders you want to share under **Shared folders**. Videos are shared by default; enable **Share images** per folder to include images. Supported image formats are JPG, JPEG, PNG, WebP, and GIF. Limits per image: 128 MiB, 64 megapixels, and 32768 pixels on the longest side.
3. In **Settings**, choose a LAN address that the phone can reach and confirm the phone API port (default `9528`), then save.
4. Return to **Overview** and click **Connect phone**, or create a one-time pairing QR code under **Devices**.
5. In the [Piko LAN Client](https://github.com/xqcherry/piko-client), open **Local Server → Add Server** and scan the code or enter the address, port, and pairing code manually.

After pairing, the phone can browse the shared videos and images. Pairing codes are single-use, and device authorizations can be viewed and revoked under **Devices** in the server admin page.

## Command-line options

| Option | Description |
| --- | --- |
| `-data <dir>` | Data directory for settings, the administrator password, device tokens, certificate identity, and cover cache |
| `-port <port>` | Admin page listen port (default `9527`) |
| `-admin-host <address>` | Admin page listen address (default `127.0.0.1`) |
| `-container-ip <IPv4>` | LAN IPv4 address shown in the admin page when running in Docker |
| `-no-browser` | Do not open the admin page in a browser automatically |
| `-version` | Print the version and exit |

With native deployment, the admin page listens only on the loopback address by default. Phones connect using the server's configured LAN address and phone API port (default `9528`).

## Docker deployment

The following Compose configuration can be used to deploy the server. `/media` is the shared media directory inside the container; paths shown in the admin page must start with `/media/...`.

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

Deployment steps:

```bash
mkdir -p piko-lan/data
cd piko-lan
# Create compose.yaml, then start:
docker compose up -d
docker compose logs -f --tail=50
```

Notes:

- `PIKO_CONTAINER_IP` must be a private IPv4 address reachable by the phone, such as `192.168.1.10`; do not use a public IP or `127.0.0.1`.
- The admin page is published only on host loopback (`127.0.0.1:9527`); do not expose it directly to the public internet.
- The phone API port `9528` must be bound to a LAN address. If the computer's firewall is enabled, allow LAN access to this port.
- Mount each host media directory to a separate `/media/<name>` path and add that container path in the admin page.
- `./data` stores all server configuration and device state. Stop the server and back up this directory before upgrading.
- To update the image, run `docker compose pull` and then `docker compose up -d`.

## Requirements

- The server supports Windows 10+, macOS 11+, and Linux, with amd64 and arm64 builds.
- A computer or server on the same LAN as the phone.
- Android 8.0 or later on the phone.
- Docker and Docker Compose for containerized deployment.

## Network and security

- The admin page listens only on loopback by default; access it from the local browser or through an SSH port forward.
- The phone API uses HTTPS with a self-signed certificate, and the client pins its fingerprint during initial pairing.
- Pairing codes are single-use. Revoke an authorization under **Devices** if a device is lost or no longer used.
- Deploy the server only on a LAN or trusted internal network. Do not map the admin port or phone API port directly to the public internet.
- For remote access, use WireGuard, Tailscale, or an SSH tunnel.
- The data directory contains the administrator password hash, device credentials, certificate identity, and cover cache. Back it up before upgrading or migrating.

## FAQ

**macOS says the app cannot be verified?**

The current package is not signed or notarized with an Apple Developer ID. Allow it in **Privacy & Security**, or right-click and choose **Open**. For long-term distribution, sign it with your own Apple developer certificate.

**Windows shows a SmartScreen warning on first launch?**

The current package is not code-signed. Choose **More info → Run anyway**. If that is not acceptable, sign it with your own code-signing certificate before distributing it.

**Can't find the server from my phone?**

Make sure the phone and computer are on the same LAN, the server is running, port `9528` is not blocked by a firewall, and the router is not using AP isolation or guest-network isolation. For Docker, make sure `PIKO_CONTAINER_IP` is the host's LAN IP.

**The image list is empty?**

Videos are shared by default. Enable **Share images** for the corresponding folder in the admin page, save, and wait for scanning to finish. JPG, JPEG, PNG, WebP, and GIF are supported.

**Docker says a folder path does not exist?**

The admin page runs inside the container and can only see directories mounted in Compose. Mount the host directory under `/media/<name>`, then add `/media/<name>` in the admin page instead of the host's absolute path.

**How do I upgrade or migrate the server?**

Stop the server, back up the data directory, then replace the program or update the Docker image. Keeping the data directory preserves settings, device authorizations, and cover cache. If the media paths or LAN address change after migrating machines, add the folders again or pair the client again.

**What is needed to run from source?**

Go 1.26+, Node.js and npm, with `ffmpeg` and `ffprobe` available in `PATH`:

```sh
(cd web && npm ci && npm run build)
go run ./cmd/piko-server
```

## License and credits

This project is licensed under [AGPL-3.0-or-later](LICENSE). Copyright for the original Piko project belongs to its authors and contributors. Piko LAN Client preserves all original features; see [NihilDigit/piko](https://github.com/NihilDigit/piko) and the [Piko LAN Client](https://github.com/xqcherry/piko-client) for details.

Bundled FFmpeg binaries are LGPL-2.1-or-later builds. See [FFmpeg and third-party notices](build/THIRD-PARTY-NOTICES.txt) for details.
