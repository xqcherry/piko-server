package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type console struct {
	t      *testing.T
	h      http.Handler
	cookie *http.Cookie
}

func (c *console) call(method, path, body string, expected int) string {
	c.t.Helper()
	r := httptest.NewRequest(method, "http://localhost:9527/admin/"+path, strings.NewReader(body))
	r.Header.Set("X-Piko", "1")
	r.Header.Set("Content-Type", "application/json")
	if c.cookie != nil {
		r.AddCookie(c.cookie)
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	if w.Code != expected {
		c.t.Fatalf("%s %s got %d, want %d: %s", method, path, w.Code, expected, w.Body.String())
	}
	if cs := w.Result().Cookies(); len(cs) > 0 {
		c.cookie = cs[0]
	}
	return w.Body.String()
}

const setupBody = `{"password":"testing-console-only"}`

func setupConsole(t *testing.T, a *App) *console {
	t.Helper()
	c := &console{t, a.Admin(), nil}
	c.call("POST", "setup", setupBody, 204)
	return c
}
func TestAdminBoundaries(t *testing.T) {
	a := testApp(t)
	c := &console{t, a.Admin(), nil}
	c.call("GET", "state", "", 401)
	c.call("POST", "setup", `{"password":"bad"}`, 400)
	for _, url := range []string{"http://localhost:9527/admin/setup", "http://example.org/admin/setup"} {
		r := httptest.NewRequest("POST", url, strings.NewReader(setupBody))
		r.Header.Set("Origin", "http://invalid.example")
		r.Header.Set("X-Piko", "1")
		w := httptest.NewRecorder()
		c.h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
	c.call("POST", "setup", setupBody, 204)
	if !c.cookie.HttpOnly || c.cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	c.call("POST", "setup", setupBody, 409)
	c.call("PUT", "settings", `{"name":"客厅","port":9528,"cacheMb":128,"scanMinutes":30}`, 204)
	data := c.call("GET", "state", "", 200)
	if strings.Contains(data, "password") || !strings.Contains(data, "客厅") {
		t.Fatal(data)
	}
	old := c.cookie
	c.call("POST", "logout", "", 204)
	c.cookie = old
	c.call("GET", "state", "", 401)
	c.call("POST", "login", `{"password":"different-password"}`, 401)
	c.call("POST", "login", setupBody, 204)
}
func libraryJSON(path string) string {
	b, _ := json.Marshal(map[string]string{"path": path})
	return string(b)
}
func (c *console) add(path string) string {
	c.t.Helper()
	var response struct{ ID string }
	if e := json.Unmarshal([]byte(c.call("POST", "libraries", libraryJSON(path), 201)), &response); e != nil || response.ID == "" {
		c.t.Fatal(e)
	}
	return response.ID
}
func TestLibraryManagement(t *testing.T) {
	a := testApp(t)
	c := setupConsole(t, a)
	dir := t.TempDir()
	child := filepath.Join(dir, "中文 目录")
	file := filepath.Join(child, "原文件.txt")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	c.call("POST", "browse", libraryJSON(dir), 200)
	c.call("POST", "libraries", libraryJSON(file), 400)
	c.call("POST", "libraries", libraryJSON(a.dir), 400)
	c.call("POST", "libraries", libraryJSON(filepath.Join(dir, "missing")), 400)
	id := c.add(dir)
	c.call("POST", "libraries", libraryJSON(dir), 409)
	c.call("POST", "libraries", libraryJSON(child), 409)
	c.call("DELETE", "libraries/"+id, "", 204)
	if b, e := os.ReadFile(file); e != nil || string(b) != "untouched" {
		t.Fatal(e)
	}
	if os.Chmod(child, 0) == nil {
		defer os.Chmod(child, 0700)
		if _, err := os.ReadDir(child); err != nil {
			c.call("POST", "libraries", libraryJSON(child), 400)
		}
	}
}
