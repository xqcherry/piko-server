package server

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testApp(t *testing.T) *App {
	t.Helper()
	a, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if e := a.Close(); e != nil {
			t.Error(e)
		}
	})
	return a
}
func TestPersist(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "初次启动")
	a, e := New(dir)
	if e != nil {
		t.Fatal(e)
	}
	s, e := a.settings(t.Context())
	if e != nil || s.ID == "" || s.Port != 9528 {
		t.Fatal(s, e)
	}
	if _, e = a.db.Exec("UPDATE settings SET name='我的电脑'"); e != nil {
		t.Fatal(e)
	}
	if e = a.Close(); e != nil {
		t.Fatal(e)
	}
	a, e = New(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	after, e := a.settings(t.Context())
	if e != nil || s.ID != after.ID || after.Name != "我的电脑" {
		t.Fatal(after, e)
	}
}
func TestInvalidDirectory(t *testing.T) {
	p := filepath.Join(t.TempDir(), "file")
	if e := os.WriteFile(p, nil, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := New(p); e == nil || !strings.Contains(e.Error(), "-data") {
		t.Fatal(e)
	}
}
func TestPortAndHealth(t *testing.T) {
	a := testApp(t)
	l, e := Listen("127.0.0.1", 0)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if _, e := Listen("127.0.0.1", l.Addr().(*net.TCPAddr).Port); e == nil || !strings.Contains(e.Error(), "端口") {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- Serve(ctx, l, a.Admin()) }()
	r, e := (&http.Client{Timeout: 3 * time.Second}).Get("http://" + l.Addr().String() + "/healthz")
	if e != nil {
		t.Fatal(e)
	}
	data, e := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 200 || e != nil || !strings.Contains(string(data), `"status":"ok"`) {
		t.Fatal(r.Status, e)
	}
	cancel()
	if e = <-result; e != nil {
		t.Fatal(e)
	}
}
func TestFutureDatabase(t *testing.T) {
	a := testApp(t)
	if _, e := a.db.Exec("PRAGMA user_version=9999"); e != nil {
		t.Fatal(e)
	}
	if e := initialize(a.db); e == nil {
		t.Fatal("accepted newer database")
	}
}
