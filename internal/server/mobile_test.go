package server

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func mobileFixture(t *testing.T, a *App) (*console, *http.Client, string) {
	t.Helper()
	c := setupConsole(t, a)
	l, err := Listen("127.0.0.1", 0)
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	settings := fmt.Sprintf(`{"name":"客厅","address":"127.0.0.1","port":%d,"cacheMb":32,"scanMinutes":0}`, port)
	c.call("PUT", "settings", settings, 204)
	cert, e := x509.ParseCertificate(a.net.certificate.Certificate[0])
	if e != nil {
		t.Fatal(e)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}
	t.Cleanup(tr.CloseIdleConnections)
	return c, &http.Client{Transport: tr, Timeout: 5 * time.Second}, "https://127.0.0.1:" + strconv.Itoa(port)
}
func (c *console) invitation() invitation {
	c.t.Helper()
	var p invitation
	if e := json.Unmarshal([]byte(c.call("POST", "invitation", "", 201)), &p); e != nil {
		c.t.Fatal(e)
	}
	return p
}

type mobileClient struct {
	t          *testing.T
	http       *http.Client
	url, token string
}

func (m mobileClient) call(method, path, body, rng string, status int) (http.Header, []byte) {
	m.t.Helper()
	req, e := http.NewRequest(method, m.url+path, strings.NewReader(body))
	if e != nil {
		m.t.Fatal(e)
	}
	if m.token != "" {
		req.Header.Set("Authorization", "Bearer "+m.token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	r, e := m.http.Do(req)
	if e != nil {
		m.t.Fatal(e)
	}
	defer r.Body.Close()
	b, e := io.ReadAll(r.Body)
	if e != nil || r.StatusCode != status {
		m.t.Fatalf("%s got %d want %d: %.180s err=%v", path, r.StatusCode, status, b, e)
	}
	return r.Header, b
}
func (m mobileClient) pair(code string, want int) []byte {
	_, b := m.call("POST", "/api/v1/pair", fmt.Sprintf(`{"code":"%s","deviceName":"Android 测试"}`, code), "", want)
	return b
}
func (m *mobileClient) connect(c *console) string {
	m.t.Helper()
	invitation := c.invitation()
	if invitation.Address != m.url || len(invitation.Code) != 8 || len(invitation.Fingerprint) != 64 {
		m.t.Fatal("bad invitation")
	}
	var pair struct{ Token, DeviceId, ServerId string }
	if e := json.Unmarshal(m.pair(invitation.Code, 201), &pair); e != nil || pair.Token == "" || pair.ServerId == "" {
		m.t.Fatal(e)
	}
	m.pair(invitation.Code, 410)
	m.token = pair.Token
	return pair.DeviceId
}
func (m mobileClient) list(path string) Page {
	m.t.Helper()
	_, b := m.call("GET", "/api/v1/"+path, "", "", 200)
	var p Page
	if e := json.Unmarshal(b, &p); e != nil {
		m.t.Fatal(e)
	}
	return p
}

func TestPairAndRevoke(t *testing.T) {
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	m := mobileClient{t, client, url, ""}
	m.call("GET", "/api/v1/info", "", "", 401)
	m.call("GET", "/admin/state", "", "", 401)
	p := c.invitation()
	a.pairing.Lock()
	a.pairing.expires = time.Now().Add(-time.Second)
	a.pairing.Unlock()
	m.pair(p.Code, 410)
	p = c.invitation()
	for range 5 {
		m.pair("invalid", 401)
	}
	m.pair(p.Code, 410)
	id := m.connect(c)
	m.call("GET", "/admin/state", "", "", 404)
	m.call("GET", "/api/v1/info", "", "", 200)
	body := c.call("GET", "state", "", 200)
	if strings.Contains(body, m.token) || !strings.Contains(body, "Android 测试") {
		t.Fatal("invalid device details")
	}
	req := httptest.NewRequest("GET", "/api/v1/stream/example", nil)
	req.Header.Set("Authorization", "Bearer "+m.token)
	active, cleanup, ok := a.authorize(req)
	if !ok {
		t.Fatal("not authorized")
	}
	defer cleanup()
	c.call("DELETE", "devices/"+id, "", 204)
	if active.Context().Err() == nil {
		t.Fatal("revocation must cancel active streams")
	}
	m.call("GET", "/api/v1/info", "", "", 401)
}

func TestMediaOverTLS(t *testing.T) {
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	m := mobileClient{t, client, url, ""}
	m.connect(c)
	dir := t.TempDir()
	nested := filepath.Join(dir, "片段")
	if e := os.Mkdir(nested, 0700); e != nil {
		t.Fatal(e)
	}
	original := filepath.Join(nested, "original.mp4")
	video := makeVideo(t, original)
	for _, path := range []string{"z.mp4", "片段/out.mp4", "片段之外/other.mp4"} {
		file := filepath.Join(dir, path)
		if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
			t.Fatal(e)
		}
		if e := os.WriteFile(file, video, 0600); e != nil {
			t.Fatal(e)
		}
	}
	id := c.add(dir)
	if !a.scanNext(t.Context()) {
		t.Fatal("no task")
	}
	_, view := m.call("GET", "/api/v1/libraries", "", "", 200)
	if strings.Contains(string(view), dir) || !bytes.Contains(view, []byte(id)) {
		t.Fatal("library paths leaked or missing id")
	}
	root := m.list("files?folderId=" + id + "&limit=1")
	if len(root.Items) != 1 || root.Items[0].Name != "片段" || root.Next == "" {
		t.Fatal(root)
	}
	more := m.list("files?folderId=" + id + "&cursor=" + root.Next)
	if len(more.Items) != 2 || more.Items[1].Name != "z.mp4" || more.Next != "" {
		t.Fatal(more)
	}
	nestedURL := "videos?folderId=" + root.Items[0].ID
	sub := m.list(nestedURL)
	if len(sub.Items) != 2 || sub.Items[0].Duration != 2000 || sub.Items[0].Width != 320 {
		t.Fatal(sub)
	}
	if p := m.list("videos?folderId=" + id); len(p.Items) != 4 {
		t.Fatal(p)
	}
	m.call("GET", "/api/v1/"+nestedURL+"&cursor="+more.Items[1].ID, "", "", 400)
	m.call("GET", "/api/v1/files?folderId=unknown", "", "", 404)
	m.call("GET", "/api/v1/files?folderId="+id+"&limit=-1", "", "", 400)
	it := sub.Items[0]
	thumb := "/api/v1/thumbnail/" + it.ID
	stream := "/api/v1/stream/" + it.ID
	h, b := m.call("GET", thumb, "", "", 200)
	if h.Get("Content-Type") != "image/jpeg" || !bytes.HasPrefix(b, []byte{255, 216}) {
		t.Fatal("bad thumb")
	}
	for _, check := range []struct {
		name, value string
		status      int
	}{
		{"If-Match", `"stale"`, http.StatusPreconditionFailed},
		{"If-None-Match", h.Get("ETag"), http.StatusNotModified},
	} {
		req, err := http.NewRequest("GET", m.url+thumb, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+m.token)
		req.Header.Set(check.name, check.value)
		res, err := m.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != check.status {
			t.Fatalf("thumbnail %s: %d", check.name, res.StatusCode)
		}
	}
	h, b = m.call("HEAD", stream, "", "", 200)
	if h.Get("Content-Length") != strconv.Itoa(len(video)) || len(b) != 0 || h.Get("Accept-Ranges") != "bytes" {
		t.Fatal(h)
	}
	_, b = m.call("GET", stream, "", "", 200)
	if !bytes.Equal(video, b) {
		t.Fatal("original mismatch")
	}
	h, b = m.call("GET", stream, "", "bytes=800-949", 206)
	if !bytes.Equal(video[800:950], b) || h.Get("Content-Range") != fmt.Sprintf("bytes 800-949/%d", len(video)) {
		t.Fatal(h)
	}
	_, b = m.call("GET", stream, "", "bytes=-30", 206)
	if !bytes.Equal(video[len(video)-30:], b) {
		t.Fatal("incorrect suffix")
	}
	m.call("GET", stream, "", "bytes=9999999999-", 416)
	m.call("GET", stream, "", "bytes=0-1,5-6", 416)
	external := filepath.Join(t.TempDir(), "external.mp4")
	if err := os.Rename(original, external); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(external, original); err == nil {
		m.call("GET", stream, "", "", 404)
		m.call("GET", thumb, "", "", 404)
	}
	req := httptest.NewRequest("GET", "/api/v1/stream/"+sub.Items[1].ID, nil)
	req.Header.Set("Authorization", "Bearer "+m.token)
	pending, finish, ok := a.authorize(req)
	if !ok {
		t.Fatal("auth rejected")
	}
	defer finish()
	c.call("DELETE", "libraries/"+id, "", 204)
	if pending.Context().Err() == nil {
		t.Fatal("removal did not stop the active stream")
	}
	m.call("GET", "/api/v1/stream/"+sub.Items[1].ID, "", "", 404)
}
func TestPersistentIdentity(t *testing.T) {
	dir := t.TempDir()
	a, e := New(dir)
	if e != nil {
		t.Fatal(e)
	}
	c, client, url := mobileFixture(t, a)
	m := mobileClient{t, client, url, ""}
	m.connect(c)
	old := a.net.fingerprint
	client.CloseIdleConnections()
	if e = a.Close(); e != nil {
		t.Fatal(e)
	}
	a, e = New(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	a.Start()
	if a.net.fingerprint != old {
		t.Fatal("identity changed")
	}
	m.call("GET", "/api/v1/info", "", "", 200)
}
