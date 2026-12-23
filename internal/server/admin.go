package server

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
	"piko.local/server/web"
)

const adminCookie = "pikoAdmin"

type adminAuth struct {
	sync.Mutex
	sessions map[[32]byte]time.Time
	attempts []time.Time
}

func adminOnly(h http.Handler) http.Handler {
	// Loopback binding alone is not enough: reject rebinding and cross-origin writes.
	protected := http.NewCrossOriginProtection().Handler(h)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; form-action 'self'")
		host := (&url.URL{Host: r.Host}).Hostname()
		if host != "localhost" && !net.ParseIP(host).IsLoopback() {
			fail(w, 403, "请通过本机地址访问管理页")
			return
		}
		if strings.HasPrefix(r.URL.Path, "/admin/") && r.Header.Get("X-Piko") != "1" {
			fail(w, 403, "请求来源无效")
			return
		}
		protected.ServeHTTP(w, r)
	})
}

func decode(w http.ResponseWriter, r *http.Request, out any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		fail(w, 415, "需要 JSON")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	d.DisallowUnknownFields()
	if d.Decode(out) != nil || d.Decode(new(any)) != io.EOF {
		fail(w, 400, "参数格式不正确")
		return false
	}
	return true
}
func (a *App) authenticated(r *http.Request) bool {
	c, err := r.Cookie(adminCookie)
	if err != nil {
		return false
	}
	a.auth.Lock()
	defer a.auth.Unlock()
	return time.Now().Before(a.auth.sessions[sha256.Sum256([]byte(c.Value))])
}
func (a *App) registerAdmin(mux *http.ServeMux) {
	mux.Handle("GET /", web.Handler())
	mux.HandleFunc("GET /admin/session", a.session)
	mux.HandleFunc("POST /admin/setup", a.login)
	mux.HandleFunc("POST /admin/login", a.login)
	private := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !a.authenticated(r) {
				fail(w, 401, "请重新登录")
				return
			}
			h(w, r)
		})
	}
	private("POST /admin/logout", a.logout)
	private("GET /admin/state", a.dashboard)
	private("POST /admin/invitation", a.invite)
	private("DELETE /admin/invitation", func(w http.ResponseWriter, r *http.Request) { a.pairing.clear(); w.WriteHeader(204) })
	private("DELETE /admin/devices/{id}", a.revoke)
	private("PUT /admin/settings", a.updateSettings)
	private("POST /admin/browse", a.browse)
	private("POST /admin/libraries", a.addLibrary)
	private("POST /admin/libraries/{id}/scan", a.rescan)
	private("PUT /admin/libraries/{id}/images", a.shareImages)
	private("DELETE /admin/libraries/{id}", a.removeLibrary)
}
func (a *App) session(w http.ResponseWriter, r *http.Request) {
	var setup bool
	if err := a.db.QueryRowContext(r.Context(), "SELECT password IS NULL FROM settings").Scan(&setup); err != nil {
		internalError(w)
		return
	}
	respond(w, 200, map[string]any{"needsSetup": setup, "authenticated": a.authenticated(r), "version": Version})
}
func internalError(w http.ResponseWriter) {
	fail(w, 500, "读取或写入失败，请检查存储空间及权限")
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	if utf8.RuneCountInString(strings.TrimSpace(req.Password)) < 10 || len(req.Password) > 72 {
		fail(w, 400, "密码至少 10 个字符，最多 72 字节")
		return
	}
	now := time.Now()
	a.auth.Lock()
	defer a.auth.Unlock()
	for len(a.auth.attempts) > 0 && now.Sub(a.auth.attempts[0]) > time.Minute {
		a.auth.attempts = a.auth.attempts[1:]
	}
	if len(a.auth.attempts) >= 6 {
		fail(w, 429, "尝试次数过多，请稍后再试")
		return
	}
	a.auth.attempts = append(a.auth.attempts, now)
	ctx := r.Context()
	if r.URL.Path == "/admin/setup" {
		hash, e := bcrypt.GenerateFromPassword([]byte(req.Password), 12)
		if e != nil {
			internalError(w)
			return
		}
		result, e := a.db.ExecContext(ctx, "UPDATE settings SET password=? WHERE password IS NULL", hash)
		if e != nil {
			internalError(w)
			return
		}
		if n, _ := result.RowsAffected(); n != 1 {
			fail(w, 409, "已设置管理员密码，请刷新页面")
			return
		}
	} else {
		var hash []byte
		if e := a.db.QueryRowContext(ctx, "SELECT password FROM settings").Scan(&hash); e != nil {
			internalError(w)
			return
		}
		if bcrypt.CompareHashAndPassword(hash, []byte(req.Password)) != nil {
			fail(w, 401, "管理密码不正确")
			return
		}
	}
	a.auth.attempts = nil
	token := rand.Text()
	for id, until := range a.auth.sessions {
		if !until.After(now) {
			delete(a.auth.sessions, id)
		}
	}
	if a.auth.sessions == nil {
		a.auth.sessions = make(map[[32]byte]time.Time)
	}
	a.auth.sessions[sha256.Sum256([]byte(token))] = now.Add(12 * time.Hour)
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Value: token, Path: "/admin", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 43200})
	w.WriteHeader(204)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	a.pairing.clear()
	if c, e := r.Cookie(adminCookie); e == nil {
		a.auth.Lock()
		delete(a.auth.sessions, sha256.Sum256([]byte(c.Value)))
		a.auth.Unlock()
	}
	http.SetCookie(w, &http.Cookie{Name: adminCookie, Path: "/admin", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	w.WriteHeader(204)
}
func (a *App) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg, err := a.settings(ctx)
	if err != nil {
		internalError(w)
		return
	}
	libs, err := a.libraries(ctx)
	if err != nil {
		internalError(w)
		return
	}
	devices, e := a.devices(ctx)
	if e != nil {
		internalError(w)
		return
	}
	respond(w, 200, map[string]any{"settings": cfg, "devices": devices, "network": a.networkInfo(), "libraries": libs, "progress": a.scan.progress(), "version": Version})
}

func (a *App) updateSettings(w http.ResponseWriter, r *http.Request) {
	var s Settings
	if !decode(w, r, &s) {
		return
	}
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || utf8.RuneCountInString(s.Name) > 60 || s.Port < 1024 || s.Port > 65535 || s.ScanMinutes < 0 || s.ScanMinutes > 10080 || s.CacheMB < 32 || s.CacheMB > 16384 {
		fail(w, 400, "请检查名称、端口、扫描间隔和缓存上限")
		return
	}
	if e := a.saveSettings(r, s); e != nil {
		var input *settingError
		if errors.As(e, &input) {
			fail(w, 400, input.Error())
			return
		}
		internalError(w)
		return
	}
	w.WriteHeader(204)
}

type settingError struct{ msg string }

func (e *settingError) Error() string { return e.msg }
func (a *App) saveSettings(r *http.Request, s Settings) error {
	e := a.configure(r.Context(), s, true)
	if e == nil {
		e = a.prune(r.Context())
	}
	return e
}
