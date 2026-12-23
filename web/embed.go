package web

import (
	"embed"
	"io/fs"
	"net/http"
	"strings"
)

// The logo is tracked so backend-only unit tests do not require a Node toolchain.
//
//go:embed public
var site embed.FS

func Handler() http.Handler {
	dist, _ := fs.Sub(site, "public/dist")
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/logo.svg" {
			b, _ := site.ReadFile("public/logo.svg")
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write(b)
			return
		}
		if r.URL.Path != "/" && !strings.HasPrefix(r.URL.Path, "/assets/") {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path != "/" && strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		if _, err := fs.Stat(dist, "index.html"); err != nil {
			http.Error(w, "先在 web/ 执行 npm ci && npm run build，然后重新构建服务端。", 503)
			return
		}
		files.ServeHTTP(w, r)
	})
}
