package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"piko.local/server/internal/server"
	"syscall"
)

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
func run() error {
	data := flag.String("data", "", "数据目录（默认用户配置目录下的 PikoServer）")
	port := flag.Int("port", 9527, "本机 WebUI 端口")
	adminHost := flag.String("admin-host", envOr("PIKO_ADMIN_HOST", "127.0.0.1"), "WebUI 监听地址（仅本机回环或容器内 0.0.0.0）")
	containerIP := flag.String("container-ip", os.Getenv("PIKO_CONTAINER_IP"), "Docker 部署时在管理页展示的私网 IPv4 地址")
	version := flag.Bool("version", false, "打印版本并退出")
	noBrowser := flag.Bool("no-browser", false, "仅打印地址，不启动浏览器")
	flag.Parse()
	if *version {
		fmt.Println(server.Version)
		return nil
	}
	if e := server.ValidateAdminHost(*adminHost); e != nil {
		return e
	}
	if e := server.ValidateContainerIP(*containerIP); e != nil {
		return e
	}
	if *data == "" {
		base, e := os.UserConfigDir()
		if e != nil {
			return fmt.Errorf("请设置 -data 指定数据目录：%w", e)
		}
		*data = filepath.Join(base, "PikoServer")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	l, e := server.Listen(*adminHost, *port)
	if e != nil {
		return e
	}
	defer l.Close()
	app, e := server.New(*data)
	if e != nil {
		return e
	}
	defer app.Close()
	app.ContainerIP = *containerIP
	app.Start()
	actualPort := l.Addr().(*net.TCPAddr).Port
	adminURL := "http://" + net.JoinHostPort(displayAdminHost(*adminHost), fmt.Sprint(actualPort))
	log.Printf("Piko Server %s  管理地址 %s", server.Version, adminURL)
	if !*noBrowser {
		openBrowser(adminURL)
	}
	return server.Serve(ctx, l, app.Admin())
}

func displayAdminHost(host string) string {
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		return "127.0.0.1"
	}
	return host
}
