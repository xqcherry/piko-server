package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"piko.local/server/internal/server"
	"syscall"
)

func main() {
	if e := run(); e != nil {
		log.Fatal(e)
	}
}
func run() error {
	data := flag.String("data", "", "数据目录（默认用户配置目录下的 PikoServer）")
	port := flag.Int("port", 9527, "本机 WebUI 端口")
	version := flag.Bool("version", false, "打印版本并退出")
	noBrowser := flag.Bool("no-browser", false, "仅打印地址，不启动浏览器")
	flag.Parse()
	if *version {
		fmt.Println(server.Version)
		return nil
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
	l, e := server.Listen("127.0.0.1", *port)
	if e != nil {
		return e
	}
	defer l.Close()
	app, e := server.New(*data)
	if e != nil {
		return e
	}
	defer app.Close()
	app.Start()
	log.Printf("Piko Server %s  管理地址 http://%s", server.Version, l.Addr())
	if !*noBrowser {
		openBrowser("http://" + l.Addr().String())
	}
	return server.Serve(ctx, l, app.Admin())
}
