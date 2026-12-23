package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"math/big"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type pairState struct {
	sync.Mutex
	hash     [32]byte
	attempts int
	expires  time.Time
}

func (p *pairState) clear() { p.Lock(); p.expires = time.Time{}; p.Unlock() }

type invitation struct {
	Type        string `json:"type"`
	Address     string `json:"address"`
	Fingerprint string `json:"fingerprint"`
	Code        string `json:"code"`
	Expires     int64  `json:"expires"`
}

func (a *App) invite(w http.ResponseWriter, r *http.Request) {
	a.net.Lock()
	defer a.net.Unlock()
	if a.net.url == "" {
		fail(w, 409, "请先在设置中选择局域网地址")
		return
	}
	num, e := rand.Int(rand.Reader, big.NewInt(100000000))
	if e != nil {
		internalError(w)
		return
	}
	code := fmt.Sprintf("%08d", num.Int64())
	p := &a.pairing
	p.Lock()
	p.hash = sha256.Sum256([]byte(code))
	p.attempts = 0
	p.expires = time.Now().Add(2 * time.Minute)
	expires := p.expires.Unix()
	p.Unlock()
	respond(w, 201, invitation{"piko-server/1", a.net.url, a.net.fingerprint, code, expires})
}

type Device struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Created  int64  `json:"created"`
	LastSeen int64  `json:"lastSeen"`
}

func (a *App) devices(ctx context.Context) ([]Device, error) {
	rows, e := a.db.QueryContext(ctx, "SELECT id,name,created,last_seen FROM devices ORDER BY last_seen DESC")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []Device{}
	for rows.Next() {
		var d Device
		if e = rows.Scan(&d.ID, &d.Name, &d.Created, &d.LastSeen); e != nil {
			return nil, e
		}
		result = append(result, d)
	}
	return result, rows.Err()
}
func (a *App) pair(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Code       string `json:"code"`
		DeviceName string `json:"deviceName"`
	}
	if !decode(w, r, &input) {
		return
	}
	input.DeviceName = strings.TrimSpace(input.DeviceName)
	if input.DeviceName == "" || utf8.RuneCountInString(input.DeviceName) > 64 || strings.IndexFunc(input.DeviceName, unicode.IsControl) >= 0 {
		fail(w, 400, "请填写设备名称")
		return
	}
	p := &a.pairing
	p.Lock()
	defer p.Unlock()
	if p.attempts >= 5 || !time.Now().Before(p.expires) {
		fail(w, 410, "配对码已失效，请重新生成")
		return
	}
	got := sha256.Sum256([]byte(input.Code))
	if subtle.ConstantTimeCompare(got[:], p.hash[:]) != 1 {
		p.attempts++
		fail(w, 401, "配对码不正确")
		return
	}
	s, e := a.settings(r.Context())
	if e != nil {
		internalError(w)
		return
	}
	id, token := rand.Text(), rand.Text()
	hash := sha256.Sum256([]byte(token))
	now := time.Now().Unix()
	_, e = a.db.ExecContext(r.Context(), "INSERT INTO devices(id,name,token_hash,created,last_seen) VALUES(?,?,?,?,?)", id, input.DeviceName, hash[:], now, now)
	if e != nil {
		internalError(w)
		return
	}
	p.expires = time.Time{}
	respond(w, 201, map[string]any{"serverId": s.ID, "name": s.Name, "deviceId": id, "token": token, "apiVersion": 1})
}

type lease struct {
	library string
	image   bool
	cancel  context.CancelFunc
}

func (active *activeRequests) interruptLibrary(id string) {
	active.interrupt(id, false)
}

func (active *activeRequests) interruptImages(id string) {
	active.interrupt(id, true)
}

func (active *activeRequests) interrupt(id string, imagesOnly bool) {
	active.Lock()
	defer active.Unlock()
	for _, leases := range active.byDevice {
		for _, lease := range leases {
			if lease.library == id && (!imagesOnly || lease.image) {
				lease.cancel()
			}
		}
	}
}

// Revoke also cancels in-flight streams, rather than only preventing the next GET.
type activeRequests struct {
	sync.Mutex
	byDevice map[string]map[*http.Request]lease
}

func (a *App) revoke(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	a.active.Lock()
	defer a.active.Unlock()
	result, e := a.db.ExecContext(r.Context(), "DELETE FROM devices WHERE id=?", id)
	if e != nil {
		internalError(w)
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		fail(w, 404, "设备不存在")
		return
	}
	for _, request := range a.active.byDevice[id] {
		request.cancel()
	}
	w.WriteHeader(204)
}

func (a *App) authorize(r *http.Request) (*http.Request, func(), bool) {
	raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(raw) < 20 || len(raw) > 256 {
		return nil, nil, false
	}
	hash := sha256.Sum256([]byte(raw))
	var id, library string
	var image bool
	var last int64
	a.active.Lock()
	defer a.active.Unlock()
	if e := a.db.QueryRowContext(r.Context(), `SELECT d.id,d.last_seen,COALESCE(i.library_id,''),COALESCE(i.kind='image',0)
 FROM devices d LEFT JOIN items i ON i.id=? WHERE d.token_hash=?`, path.Base(r.URL.Path), hash[:]).Scan(&id, &last, &library, &image); e != nil {
		return nil, nil, false
	}
	now := time.Now().Unix()
	if now-last > 30 {
		_, _ = a.db.ExecContext(r.Context(), "UPDATE devices SET last_seen=? WHERE id=?", now, id)
	}
	ctx, cancel := context.WithCancel(r.Context())
	if a.active.byDevice == nil {
		a.active.byDevice = make(map[string]map[*http.Request]lease)
	}
	if a.active.byDevice[id] == nil {
		a.active.byDevice[id] = make(map[*http.Request]lease)
	}
	a.active.byDevice[id][r] = lease{library: library, image: image, cancel: cancel}
	cleanup := func() {
		cancel()
		a.active.Lock()
		defer a.active.Unlock()
		delete(a.active.byDevice[id], r)
		if len(a.active.byDevice[id]) == 0 {
			delete(a.active.byDevice, id)
		}
	}
	return r.WithContext(ctx), cleanup, true
}
