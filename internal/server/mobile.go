package server

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (a *App) Mobile() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/info", func(w http.ResponseWriter, r *http.Request) {
		s, e := a.settings(r.Context())
		if e != nil {
			internalError(w)
			return
		}
		respond(w, 200, map[string]any{
			"name": s.Name, "serverId": s.ID, "apiVersion": 1, "supportsImages": true,
			"supportsFolderPreviews": true, "supportsFolderPath": true,
		})
	})
	mux.HandleFunc("GET /api/v1/libraries", a.listLibraries)
	mux.HandleFunc("GET /api/v1/files", a.listItems)
	mux.HandleFunc("GET /api/v1/videos", a.listItems)
	mux.HandleFunc("GET /api/v1/media", a.listItems)
	mux.HandleFunc("GET /api/v1/folder-path/{id}", a.folderPath)
	mux.HandleFunc("GET /api/v1/image/{id}", a.original)
	mux.HandleFunc("GET /api/v1/thumbnail/{id}", a.thumbnail)
	mux.HandleFunc("GET /api/v1/stream/{id}", a.stream)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method == "POST" && r.URL.Path == "/api/v1/pair" {
			a.pair(w, r)
			return
		}
		authed, cleanup, ok := a.authorize(r)
		if !ok {
			fail(w, 401, "设备未授权，请重新配对")
			return
		}
		defer cleanup()
		mux.ServeHTTP(w, authed)
	})
}

type LibraryView struct {
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Status        string       `json:"status"`
	Videos        int          `json:"videos"`
	Images        int          `json:"images"`
	IncludeImages bool         `json:"includeImages"`
	Previews      []PreviewRef `json:"previews,omitempty"`
}

func (a *App) listLibraries(w http.ResponseWriter, r *http.Request) {
	libs, e := a.libraries(r.Context())
	if e != nil {
		internalError(w)
		return
	}
	previews, e := a.libraryPreviews(r.Context(), libs)
	if e != nil {
		internalError(w)
		return
	}
	items := make([]LibraryView, 0, len(libs))
	for _, l := range libs {
		items = append(items, LibraryView{
			ID: l.ID, Name: l.Name, Status: l.Status, Videos: l.Videos, Images: l.Images,
			IncludeImages: l.IncludeImages, Previews: previews[l.ID],
		})
	}
	respond(w, 200, map[string]any{"items": items})
}

type Page struct {
	Items []Item `json:"items"`
	Next  string `json:"nextCursor"`
}

func (a *App) listItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	folder, cursor := q.Get("folderId"), q.Get("cursor")
	limit := 100
	if q.Has("limit") {
		limit, _ = strconv.Atoi(q.Get("limit"))
	}
	if limit < 1 || limit > 300 || len(folder) > 64 || folder == "" || len(cursor) > 64 {
		fail(w, 400, "分页参数或目录无效")
		return
	}
	ctx := r.Context()
	var lib, rel string
	e := a.db.QueryRowContext(ctx, `SELECT id,'' FROM libraries WHERE id=?
 UNION ALL SELECT library_id,rel FROM items WHERE id=? AND kind='folder'`, folder, folder).Scan(&lib, &rel)
	if errors.Is(e, sql.ErrNoRows) {
		fail(w, 404, "目录不存在")
		return
	}
	if e != nil {
		internalError(w)
		return
	}
	// Old clients reject unknown item types. The default directory and the feed
	// endpoint therefore keep their video-only contract; mixed browsing opts in.
	recursive := r.URL.Path != "/api/v1/files"
	filter := q.Get("kind")
	if filter == "" {
		filter = "video"
		if r.URL.Path == "/api/v1/media" {
			filter = "all"
		}
	}
	if (filter != "video" && filter != "image" && filter != "all") ||
		(r.URL.Path == "/api/v1/videos" && filter != "video") {
		fail(w, 400, "媒体类型无效")
		return
	}
	video, picture, directory := "video", "image", "folder"
	if recursive {
		directory = ""
	}
	if filter == "video" {
		picture = ""
	}
	if filter == "image" {
		video = ""
	}
	if rel != "" {
		rel += "/"
	}
	var name, after string
	group := -1
	if cursor != "" {
		var kind, parent string
		err := a.db.QueryRowContext(ctx, "SELECT kind,name,rel,parent FROM items WHERE id=? AND library_id=?", cursor, lib).Scan(&kind, &name, &after, &parent)
		if err != nil || (kind != video && kind != picture && kind != directory) ||
			(recursive && !strings.HasPrefix(after, rel)) || (!recursive && parent != folder) {
			fail(w, 400, "分页位置已失效，请刷新")
			return
		}
		group = 1
		if kind == "folder" {
			group = 0
		}
	}
	fields := `SELECT i.id,i.parent,COALESCE(p.name,l.name),i.kind,i.name,i.size,i.mtime,i.version,i.duration,i.width,i.height
 FROM items i JOIN libraries l ON l.id=i.library_id LEFT JOIN items p ON p.id=i.parent
 WHERE i.library_id=? AND i.kind IN (?,?,?) AND (i.kind!='image' OR l.include_images=1) AND `
	var rows *sql.Rows
	if recursive {
		// The upper bound increments the trailing slash in the directory prefix.
		end := strings.TrimSuffix(rel, "/") + "0"
		if rel == "" {
			end = "\xff"
		}
		rows, e = a.db.QueryContext(ctx, fields+`i.rel>=? AND i.rel<? AND i.rel>? ORDER BY i.rel LIMIT ?`,
			lib, video, picture, directory, rel, end, after, limit+1)
	} else {
		// Keep directories first, then interleave pictures and videos by file name.
		rows, e = a.db.QueryContext(ctx, fields+`i.parent=? AND (i.kind!='folder',i.name,i.id)>(?,?,?)
 ORDER BY i.kind!='folder',i.name,i.id LIMIT ?`, lib, video, picture, directory, folder, group, name, cursor, limit+1)
	}
	if e != nil {
		internalError(w)
		return
	}
	defer rows.Close()
	page := Page{Items: make([]Item, 0, limit)}
	for rows.Next() {
		if len(page.Items) == limit {
			page.Next = page.Items[limit-1].ID
			break
		}
		var it Item
		if err := rows.Scan(&it.ID, &it.Parent, &it.ParentName, &it.Kind, &it.Name, &it.Size, &it.MTime, &it.Version, &it.Duration, &it.Width, &it.Height); err != nil {
			internalError(w)
			return
		}
		page.Items = append(page.Items, it)
	}
	if rows.Err() != nil {
		internalError(w)
		return
	}
	rows.Close()
	if !recursive && len(page.Items) > 0 {
		folderIDs := make([]string, 0)
		for _, it := range page.Items {
			if it.Kind == "folder" {
				folderIDs = append(folderIDs, it.ID)
			}
		}
		if len(folderIDs) > 0 {
			previews, e := a.folderPreviews(ctx, lib, folderIDs)
			if e != nil {
				internalError(w)
				return
			}
			for i := range page.Items {
				if page.Items[i].Kind == "folder" {
					page.Items[i].Previews = previews[page.Items[i].ID]
				}
			}
		}
	}
	respond(w, 200, page)
}

type FolderCrumb struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type folderPathResponse struct {
	LibraryID string        `json:"libraryId"`
	Crumbs    []FolderCrumb `json:"crumbs"`
}

var errFolderMissing = errors.New("folder missing")

func (a *App) resolveFolderPath(ctx context.Context, id string) (folderPathResponse, error) {
	if id == "" || len(id) > 64 {
		return folderPathResponse{}, errFolderMissing
	}
	var rootName string
	err := a.db.QueryRowContext(ctx, "SELECT name FROM libraries WHERE id=?", id).Scan(&rootName)
	if err == nil {
		return folderPathResponse{
			LibraryID: id,
			Crumbs:    []FolderCrumb{{ID: id, Name: rootName}},
		}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return folderPathResponse{}, err
	}
	var libID, kind, name, parent string
	err = a.db.QueryRowContext(ctx,
		"SELECT library_id,kind,name,parent FROM items WHERE id=?", id,
	).Scan(&libID, &kind, &name, &parent)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && kind != "folder") {
		return folderPathResponse{}, errFolderMissing
	}
	if err != nil {
		return folderPathResponse{}, err
	}
	crumbs := []FolderCrumb{{ID: id, Name: name}}
	seen := map[string]bool{id: true}
	for parent != libID {
		if parent == "" || seen[parent] || len(crumbs) > 256 {
			return folderPathResponse{}, errFolderMissing
		}
		seen[parent] = true
		var parentName, grandparent, parentKind string
		err = a.db.QueryRowContext(ctx,
			"SELECT name,parent,kind FROM items WHERE id=? AND library_id=?", parent, libID,
		).Scan(&parentName, &grandparent, &parentKind)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && parentKind != "folder") {
			return folderPathResponse{}, errFolderMissing
		}
		if err != nil {
			return folderPathResponse{}, err
		}
		crumbs = append(crumbs, FolderCrumb{ID: parent, Name: parentName})
		parent = grandparent
	}
	var libraryName string
	if err = a.db.QueryRowContext(ctx, "SELECT name FROM libraries WHERE id=?", libID).Scan(&libraryName); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return folderPathResponse{}, errFolderMissing
		}
		return folderPathResponse{}, err
	}
	crumbs = append(crumbs, FolderCrumb{ID: libID, Name: libraryName})
	for i, j := 0, len(crumbs)-1; i < j; i, j = i+1, j-1 {
		crumbs[i], crumbs[j] = crumbs[j], crumbs[i]
	}
	return folderPathResponse{LibraryID: libID, Crumbs: crumbs}, nil
}

func (a *App) folderPath(w http.ResponseWriter, r *http.Request) {
	path, err := a.resolveFolderPath(r.Context(), r.PathValue("id"))
	if errors.Is(err, errFolderMissing) {
		fail(w, 404, "目录不存在")
		return
	}
	if err != nil {
		internalError(w)
		return
	}
	respond(w, 200, path)
}

func (a *App) openMedia(ctx context.Context, id, kind string) (Item, *os.File, error) {
	var it Item
	var dir, key string
	e := a.db.QueryRowContext(ctx, `SELECT i.id,i.kind,i.name,i.rel,i.size,i.mtime,i.duration,i.version,l.path,l.root_key FROM items i
 JOIN libraries l ON l.id=i.library_id WHERE i.id=? AND (i.kind='video' OR (i.kind='image' AND l.include_images=1))
 AND (?='' OR i.kind=?)`, id, kind, kind).Scan(&it.ID, &it.Kind, &it.Name, &it.rel, &it.Size, &it.MTime, &it.Duration, &it.Version, &dir, &key)
	if e != nil {
		return it, nil, e
	}
	root, e := openLibrary(dir, key)
	if e != nil {
		return it, nil, e
	}
	defer root.Close()
	f, e := openItem(root, it)
	return it, f, e
}
func (a *App) thumbnail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	it, f, e := a.openMedia(ctx, r.PathValue("id"), "")
	if e != nil {
		fail(w, 404, "媒体文件不存在或已更改")
		return
	}
	defer f.Close()
	data, e := a.cached(ctx, it)
	if e != nil {
		data, e = a.makeCover(ctx, f, it)
	}
	if e != nil {
		fail(w, 404, "封面暂不可用")
		return
	}
	if ctx.Err() != nil {
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("ETag", strconv.Quote(it.Version))
	// Honor If-Match so an updated cover cannot enter a cache keyed by an old version.
	http.ServeContent(w, r, "cover.jpg", time.Time{}, bytes.NewReader(data))
}

type cancellableFile struct {
	ctx  context.Context
	file *os.File
}

func (f cancellableFile) Read(b []byte) (int, error) {
	if e := f.ctx.Err(); e != nil {
		return 0, e
	}
	return f.file.Read(b)
}
func (f cancellableFile) Seek(offset int64, whence int) (int64, error) {
	return f.file.Seek(offset, whence)
}
func (a *App) stream(w http.ResponseWriter, r *http.Request) {
	a.serveMedia(w, r, "video")
}

func (a *App) original(w http.ResponseWriter, r *http.Request) {
	a.serveMedia(w, r, "image")
}

func (a *App) serveMedia(w http.ResponseWriter, r *http.Request, kind string) {
	ctx := r.Context()
	it, f, e := a.openMedia(ctx, r.PathValue("id"), kind)
	if e != nil {
		fail(w, 404, "媒体文件不存在或已更改")
		return
	}
	defer f.Close()
	if len(r.Header.Values("Range")) > 1 || strings.Contains(r.Header.Get("Range"), ",") {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", it.Size))
		fail(w, 416, "仅支持单段 Range")
		return
	}
	content := mime.TypeByExtension(strings.ToLower(filepath.Ext(it.Name)))
	if kind == "image" {
		content = "image/" + imageFormat(it.Name)
	} else if !strings.HasPrefix(content, "video/") {
		content = "application/octet-stream"
	}
	w.Header().Set("Content-Type", content)
	w.Header().Set("ETag", strconv.Quote(it.Version))
	// Revocation interrupts both reads and blocked writes. Do not leave a deadline on a reused connection.
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now())
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	http.ServeContent(w, r, it.Name, time.Unix(0, it.MTime), cancellableFile{ctx, f})
}
