package server

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
	"time"
)

type Progress struct {
	Library string `json:"libraryId"`
	Done    int    `json:"done"`
	Total   int    `json:"total"`
	Probed  int    `json:"probed"`
	Failed  int    `json:"failed"`
}
type scanner struct {
	mu      sync.Mutex
	current Progress
	cancel  context.CancelFunc
	wake    chan struct{}
}

func (s *scanner) report(p Progress)  { s.mu.Lock(); s.current = p; s.mu.Unlock() }
func (s *scanner) progress() Progress { s.mu.Lock(); defer s.mu.Unlock(); return s.current }
func (s *scanner) notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}
func (s *scanner) interrupt(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current.Library == id && s.cancel != nil {
		s.cancel()
	}
}
func (a *App) startScanner() {
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		ctx := a.ctx
		_, _ = a.db.ExecContext(ctx, "UPDATE libraries SET status='pending' WHERE status='scanning'")
		timer := time.NewTicker(time.Minute)
		defer timer.Stop()
		for ctx.Err() == nil {
			if a.scanNext(ctx) {
				continue
			}
			select {
			case <-ctx.Done():
				return
			case <-a.scan.wake:
			case <-timer.C:
				if s, e := a.settings(ctx); e == nil && s.ScanMinutes > 0 {
					_, _ = a.db.ExecContext(ctx, "UPDATE libraries SET status='pending' WHERE status IN ('ready','offline','error') AND updated<=?", time.Now().Unix()-int64(s.ScanMinutes*60))
				}
			}
		}
	}()
}

func (a *App) rescan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	result, e := a.db.ExecContext(r.Context(), "UPDATE libraries SET status='pending' WHERE id=? AND status!='scanning'", id)
	if e != nil {
		internalError(w)
		return
	}
	if n, _ := result.RowsAffected(); n == 0 {
		fail(w, 409, "目录正在扫描或已移除")
		return
	}
	a.scan.notify()
	w.WriteHeader(202)
}

func (a *App) scanNext(parent context.Context) bool {
	// Claim and install cancellation together, so a sharing change cannot miss the worker.
	a.libraryMu.Lock()
	var l Library
	var key string
	e := a.db.QueryRowContext(parent, `UPDATE libraries SET status='scanning',detail=''
 WHERE id=(SELECT id FROM libraries WHERE status='pending' ORDER BY updated,rowid LIMIT 1)
 RETURNING id,path,root_key,include_images`).Scan(&l.ID, &l.Path, &key, &l.IncludeImages)
	if e != nil {
		a.libraryMu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(parent)
	a.scan.mu.Lock()
	a.scan.cancel = cancel
	a.scan.current = Progress{Library: l.ID}
	a.scan.mu.Unlock()
	a.libraryMu.Unlock()
	defer func() { cancel(); a.scan.report(Progress{}) }()
	if needsRootKeyMigration(key) {
		oldKey := key
		if upgraded, e := rootKeyForPath(l.Path); e == nil {
			if _, e = a.db.ExecContext(ctx, "UPDATE libraries SET root_key=? WHERE id=? AND root_key=?", upgraded, l.ID, oldKey); e == nil {
				key = upgraded
			}
		}
	}
	status, detail := a.index(ctx, l, key)
	_, _ = a.db.ExecContext(ctx, `UPDATE libraries SET status=?, detail=?, updated=? WHERE id=? AND status='scanning' AND include_images=?`, status, detail, time.Now().Unix(), l.ID, l.IncludeImages)
	return true
}

func enumerate(ctx context.Context, root *os.Root, l Library) ([]Item, error) {
	library := l.ID
	items := []Item{}
	err := fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if rel == "." {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		it := Item{ID: itemID(library, rel), Parent: itemID(library, path.Dir(rel)), lib: library, rel: rel, Name: d.Name(), Kind: "folder"}
		if !d.IsDir() {
			switch {
			case videoExt(d.Name()):
				it.Kind = "video"
			case l.IncludeImages && imageFormat(d.Name()) != "":
				it.Kind = "image"
			default:
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			if !fi.Mode().IsRegular() {
				return nil
			}
			it.Size, it.MTime = fi.Size(), fi.ModTime().UnixNano()
			it.Version = digest(fmt.Sprintf("%s:%d:%d", it.ID, it.Size, it.MTime))
		}
		items = append(items, it)
		return nil
	})
	return items, err
}

type signature struct{ kind, version string }

func (a *App) known(ctx context.Context, lib string) (map[string]signature, error) {
	rows, e := a.db.QueryContext(ctx, "SELECT id,kind,version FROM items WHERE library_id=?", lib)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	seen := make(map[string]signature)
	for rows.Next() {
		var id string
		var s signature
		if e = rows.Scan(&id, &s.kind, &s.version); e != nil {
			return nil, e
		}
		seen[id] = s
	}
	return seen, rows.Err()
}
func (a *App) index(ctx context.Context, l Library, key string) (string, string) {
	const offline = "目录不可用或已更换，保留上次索引。请连接原磁盘后重新扫描。"
	const badDB = "更新索引失败，请检查数据目录权限和空间。"
	root, e := openLibrary(l.Path, key)
	if e != nil {
		return "offline", offline
	}
	defer root.Close()
	if a.ffprobe == "" && !l.IncludeImages {
		return "error", "未找到 ffprobe，请安装媒体工具后重启服务。"
	}
	items, e := enumerate(ctx, root, l)
	if e != nil {
		return "offline", "目录读取不完整，请检查文件权限后重试。已保留上次索引。"
	}
	known, e := a.known(ctx, l.ID)
	if e != nil {
		return "error", badDB
	}
	missingProbe := false
	hasVideos := false
	p := Progress{Library: l.ID, Total: len(items)}
	a.scan.report(p)
	for _, it := range items {
		if ctx.Err() != nil {
			return "error", "已中断"
		}
		old, exists := known[it.ID]
		delete(known, it.ID)
		failed := old.kind == "failed" || old.kind == "failed_image"
		unchanged := exists && old.version == it.Version && (old.kind == it.Kind || failed)
		if it.Kind == "video" {
			hasVideos = true
			if a.ffprobe == "" && !unchanged {
				// A missing video tool must not turn a photo-only library into an error,
				// or permanently cache a probe failure for a new movie.
				missingProbe = true
				p.Done++
				a.scan.report(p)
				continue
			}
		}
		if unchanged && failed {
			p.Failed++
		}
		if !unchanged {
			if e = a.analyze(ctx, root, &it, &p); e != nil {
				if errors.Is(e, fs.ErrNotExist) {
					return "offline", offline
				}
				return "error", badDB
			}
		}
		p.Done++
		a.scan.report(p)
	}
	// A detached drive or replaced root must never turn into an empty, successful scan.
	verify, e := openLibrary(l.Path, key)
	if e != nil {
		return "offline", offline
	}
	verify.Close()
	if e = a.finishIndex(ctx, l.ID, known); e != nil {
		return "error", badDB
	}
	detail := ""
	if p.Failed > 0 {
		detail = fmt.Sprintf("%d 个媒体文件无法读取，已跳过。", p.Failed)
	}
	if missingProbe {
		detail += "未找到 ffprobe，已跳过新增或变更的视频。"
	}
	if hasVideos && a.ffmpeg == "" {
		detail += "未找到 ffmpeg，视频封面不可用。"
	}
	return "ready", detail
}

func (a *App) analyze(ctx context.Context, root *os.Root, it *Item, p *Progress) error {
	var f *os.File
	var thumb []byte
	if it.Kind != "folder" {
		var e error
		f, e = openItem(root, *it)
		if errors.Is(e, fs.ErrNotExist) {
			return e
		}
		if f != nil {
			defer f.Close()
		}
		p.Probed++
		if it.Kind == "image" {
			if e == nil {
				thumb, e = a.prepareImage(ctx, f, it)
			}
			if e != nil {
				it.Kind = "failed_image"
				p.Failed++
			}
		} else if e != nil || probeVideo(ctx, a.ffprobe, f, it) != nil {
			p.Failed++
			it.Kind = "failed"
		}
	}
	// Reject late results from a scanner that was decoding while sharing was disabled.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	_, e := a.db.ExecContext(ctx, `INSERT OR REPLACE INTO items
 (id,library_id,parent,rel,name,kind,size,mtime,version,duration,width,height)
 SELECT ?,?,?,?,?,?,?,?,?,?,?,? FROM libraries WHERE id=? AND (include_images OR ? NOT IN ('image','failed_image'))`,
		it.ID, it.lib, it.Parent, it.rel, it.Name, it.Kind, it.Size, it.MTime, it.Version, it.Duration, it.Width, it.Height, it.lib, it.Kind)
	if e == nil && it.Kind == "image" {
		a.storeCover(ctx, *it, thumb)
	}
	if e == nil && it.Kind == "video" && a.ffmpeg != "" {
		_, _ = a.makeCover(ctx, f, *it)
	}
	return e
}

func (a *App) finishIndex(ctx context.Context, lib string, removed map[string]signature) error {
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	for id := range removed {
		if _, e = tx.ExecContext(ctx, "DELETE FROM items WHERE id=? AND library_id=?", id, lib); e != nil {
			return e
		}
	}
	if _, e = tx.ExecContext(ctx, `UPDATE libraries SET (videos,images,bytes)=
 (SELECT count(*) FILTER (WHERE kind='video'),count(*) FILTER (WHERE kind='image'),COALESCE(sum(size),0)
 FROM items WHERE library_id=? AND kind IN ('video','image'))
 WHERE id=?`, lib, lib); e != nil {
		return e
	}
	return tx.Commit()
}
