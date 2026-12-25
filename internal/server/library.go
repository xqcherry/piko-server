package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"
)

type Library struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Path          string `json:"path"`
	Status        string `json:"status"`
	Videos        int    `json:"videos"`
	Images        int    `json:"images"`
	IncludeImages bool   `json:"includeImages"`
	Bytes         int64  `json:"bytes"`
	Updated       int64  `json:"updated"`
	Detail        string `json:"detail"`
}

func (a *App) libraries(ctx context.Context) ([]Library, error) {
	rows, e := a.db.QueryContext(ctx, `SELECT id,name,path,status,videos,images,include_images,bytes,updated,detail FROM libraries ORDER BY rowid`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	libs := []Library{}
	for rows.Next() {
		var l Library
		if e = rows.Scan(&l.ID, &l.Name, &l.Path, &l.Status, &l.Videos, &l.Images, &l.IncludeImages, &l.Bytes, &l.Updated, &l.Detail); e != nil {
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
		Name          string `json:"name"`
		Path          string `json:"path"`
		IncludeImages bool   `json:"includeImages"`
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
	key, e := fileKey(path, f)
	f.Close()
	if e != nil {
		fail(w, 400, "无法获取目录标识")
		return
	}
	id := rand.Text()
	if _, e = a.db.ExecContext(r.Context(), "INSERT INTO libraries(id,name,path,root_key,include_images) VALUES(?,?,?,?,?)", id, name, path, key, input.IncludeImages); e != nil {
		internalError(w)
		return
	}
	a.scan.notify()
	respond(w, 201, map[string]string{"id": id})
}

// A disabled library must lose all image rows and their cached previews immediately,
// even if the drive is offline. Never rely on a later scan to enforce this choice.
func (a *App) shareImages(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IncludeImages *bool `json:"includeImages"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.IncludeImages == nil {
		fail(w, 400, "请选择是否共享图片")
		return
	}
	a.libraryMu.Lock()
	defer a.libraryMu.Unlock()
	ctx, id, enabled := r.Context(), r.PathValue("id"), *in.IncludeImages
	tx, err := a.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w)
		return
	}
	defer tx.Rollback()

	var previous bool
	err = tx.QueryRowContext(ctx, "SELECT include_images FROM libraries WHERE id=?", id).Scan(&previous)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "共享目录不存在")
		return
	}
	if err != nil {
		internalError(w)
		return
	}
	if enabled == previous {
		w.WriteHeader(204)
		return
	}
	if !enabled {
		if _, err = tx.ExecContext(ctx, "DELETE FROM items WHERE library_id=? AND kind IN ('image','failed_image')", id); err != nil {
			internalError(w)
			return
		}
	}
	_, err = tx.ExecContext(ctx, `UPDATE libraries SET include_images=?,images=0,status='pending',detail='',
        bytes=COALESCE((SELECT sum(size) FROM items WHERE library_id=? AND kind='video'),0) WHERE id=?`, enabled, id, id)
	if err != nil || tx.Commit() != nil {
		internalError(w)
		return
	}
	a.scan.interrupt(id)
	if !enabled {
		a.active.interruptImages(id)
	}
	a.scan.notify()
	w.WriteHeader(204)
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
