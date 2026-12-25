package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"
)

var Version = "dev"

type App struct {
	net             network
	pairing         pairState
	active          activeRequests
	ContainerIP     string
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
	scan            scanner
	ffprobe, ffmpeg string
	encoders        chan struct{}
	imageDecoder    chan struct{}
	covers          coverQueue
	auth            adminAuth
	libraryMu       sync.Mutex
	db              *sql.DB
	dir             string
}

func New(dir string) (*App, error) {
	path, e := filepath.Abs(dir)
	if e != nil {
		return nil, e
	}
	db, e := openStore(path)
	if e != nil {
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	app := &App{
		db: db, dir: path, ctx: ctx, cancel: cancel,
		ffprobe: tool("ffprobe"), ffmpeg: tool("ffmpeg"),
		encoders: make(chan struct{}, 2), imageDecoder: make(chan struct{}, 1),
		scan: scanner{wake: make(chan struct{}, 1)},
	}
	if e = app.migrateLegacyRootKeys(ctx); e != nil {
		app.Close()
		return nil, fmt.Errorf("升级目录标识失败：%w", e)
	}
	if e = app.loadIdentity(); e != nil {
		app.Close()
		return nil, fmt.Errorf("初始化服务端身份失败：%w", e)
	}
	return app, nil
}
func (a *App) Start() { a.startNetwork(); a.startScanner() }
func (a *App) Close() error {
	a.cancel()
	a.net.Lock()
	a.stopNetwork()
	a.net.Unlock()
	a.wg.Wait()
	return a.db.Close()
}

func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"error": msg})
}
func (a *App) Admin() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if a.db.PingContext(r.Context()) != nil {
			fail(w, 503, "数据库暂不可用")
			return
		}
		respond(w, 200, map[string]string{"status": "ok", "version": Version})
	})
	a.registerAdmin(mux)
	return adminOnly(mux)
}
func Listen(host string, port int) (net.Listener, error) {
	l, e := net.Listen("tcp4", net.JoinHostPort(host, fmt.Sprint(port)))
	if e != nil {
		return nil, fmt.Errorf("无法监听 %s:%d，请检查地址或更换端口：%w", host, port, e)
	}
	return l, nil
}

// Do not log URLs, query parameters, file names or HTTP headers.
type sanitizedLog struct{}

func (sanitizedLog) Write(p []byte) (int, error) { log.Print("HTTP 连接异常"); return len(p), nil }

func Serve(ctx context.Context, l net.Listener, h http.Handler) error {
	srv := &http.Server{Handler: h, BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10, ErrorLog: log.New(sanitizedLog{}, "", 0)}
	done := make(chan struct{})
	stopped := make(chan struct{})
	defer close(stopped)
	go func() {
		defer close(done)
		select {
		case <-ctx.Done():
			stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if srv.Shutdown(stop) != nil {
				_ = srv.Close()
			}
		case <-stopped:
		}
	}()
	err := srv.Serve(l)
	if !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}
