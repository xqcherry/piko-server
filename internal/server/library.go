package server

import (
	"context"
	"crypto/rand"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

type Library struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Videos  int    `json:"videos"`
	Bytes   int64  `json:"bytes"`
	Updated int64  `json:"updated"`
	Detail  string `json:"detail"`
}

func (a *App) libraries(ctx context.Context) ([]Library, error) {
	rows, e := a.db.QueryContext(ctx, `SELECT id,name,path,status,videos,bytes,updated,detail FROM libraries ORDER BY rowid`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	libs := []Library{}
	for rows.Next() {
		var l Library
		if e = rows.Scan(&l.ID, &l.Name, &l.Path, &l.Status, &l.Videos, &l.Bytes, &l.Updated, &l.Detail); e != nil {
			return nil, e
		}
		libs = append(libs, l)
	}
	return libs, rows.Err()
}

func readableDir(path string) (string, bool) {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, "\\\\") {
		return "", false
	}
	real, e := filepath.EvalSymlinks(filepath.Clean(path))
	if e != nil {
		return "", false
	}
	f, e := os.Open(real)
	if e != nil {
		return "", false
	}
	defer f.Close()
	info, e := f.Stat()
	return real, e == nil && info.IsDir()
}

func (a *App) browse(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
	}
	if !decode(w, r, &in) {
		return
	}
	home, _ := os.UserHomeDir()
	if in.Path == "" {
		in.Path = home
	}
	path, ok := readableDir(in.Path)
	if !ok {
		fail(w, 400, "目录不存在或无读取权限")
		return
	}
	items, e := os.ReadDir(path)
	if e != nil {
		fail(w, 403, "无法列出目录，请检查权限")
		return
	}
	dirs := []string{}
	for _, d := range items {
		if d.IsDir() && !strings.HasPrefix(d.Name(), ".") {
			dirs = append(dirs, filepath.Join(path, d.Name()))
		}
	}
	roots := []string{home}
	if runtime.GOOS == "windows" {
		for c := 'A'; c <= 'Z'; c++ {
			drive := string(c) + ":\\"
			if _, err := os.Stat(drive); err == nil {
				roots = append(roots, drive)
			}
		}
	} else {
		roots = append(roots, "/")
	}
	respond(w, 200, map[string]any{"path": path, "parent": filepath.Dir(path), "directories": dirs, "roots": roots})
}

func overlaps(dir, path string) bool {
	rel, e := filepath.Rel(dir, path)
	return e == nil && (rel == "." || filepath.IsLocal(rel))
}

func (a *App) addLibrary(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
		Path string `json:"path"`
	}
	if !decode(w, r, &input) {
		return
	}
	path, ok := readableDir(input.Path)
	if !ok || filepath.Dir(path) == path {
		fail(w, 400, "请选择可读取的文件夹，而非整个磁盘")
		return
	}
	if overlaps(a.dir, path) || overlaps(path, a.dir) {
		fail(w, 400, "请勿共享服务端数据目录或其父目录")
		return
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = filepath.Base(path)
	}
	if utf8.RuneCountInString(name) > 100 {
		fail(w, 400, "共享名称过长")
		return
	}
	a.libraryMu.Lock()
	defer a.libraryMu.Unlock()
	libs, e := a.libraries(r.Context())
	if e != nil {
		internalError(w)
		return
	}
	if slices.ContainsFunc(libs, func(l Library) bool {
		if overlaps(l.Path, path) || overlaps(path, l.Path) {
			return true
		}
		s1, e1 := os.Stat(l.Path)
		s2, e2 := os.Stat(path)
		return e1 == nil && e2 == nil && os.SameFile(s1, s2)
	}) {
		fail(w, 409, "该目录与已有共享目录重复或重叠")
		return
	}
	f, e := os.Open(path)
	if e != nil {
		fail(w, 400, "目录不可读")
		return
	}
	key, e := fileKey(f)
	f.Close()
	if e != nil {
		fail(w, 400, "无法获取目录标识")
		return
	}
	id := rand.Text()
	if _, e = a.db.ExecContext(r.Context(), "INSERT INTO libraries(id,name,path,root_key) VALUES(?,?,?,?)", id, name, path, key); e != nil {
		internalError(w)
		return
	}
	a.scan.notify()
	respond(w, 201, map[string]string{"id": id})
}
func (a *App) removeLibrary(w http.ResponseWriter, r *http.Request) {
	a.libraryMu.Lock()
	defer a.libraryMu.Unlock()
	id := r.PathValue("id")
	result, err := a.db.ExecContext(r.Context(), "DELETE FROM libraries WHERE id=?", id)
	if err != nil {
		internalError(w)
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		fail(w, 404, "共享目录不存在")
		return
	}
	a.scan.interrupt(id)
	a.active.interruptLibrary(id)
	w.WriteHeader(204)
}
