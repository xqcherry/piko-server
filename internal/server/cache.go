package server

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"time"
)

// Concurrent views of the same poster share the cached result. Waiters can
// cancel independently; the next caller takes over if the first is cancelled.
type coverQueue struct {
	mu      sync.Mutex
	pending map[string]chan struct{}
}

func (q *coverQueue) acquire(ctx context.Context, key string) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		q.mu.Lock()
		if ready := q.pending[key]; ready != nil {
			q.mu.Unlock()
			select {
			case <-ready:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if q.pending == nil {
			q.pending = make(map[string]chan struct{})
		}
		ready := make(chan struct{})
		q.pending[key] = ready
		q.mu.Unlock()
		return func() {
			q.mu.Lock()
			delete(q.pending, key)
			close(ready)
			q.mu.Unlock()
		}, nil
	}
}

// Cache entries live in SQLite; a deleted/changed file cannot leave behind a reusable thumbnail.
func (a *App) cached(ctx context.Context, it Item) ([]byte, error) {
	var b []byte
	err := a.db.QueryRowContext(ctx, "SELECT jpeg FROM covers WHERE id=? AND version=?", it.ID, it.Version).Scan(&b)
	if err == nil {
		now := time.Now().Unix()
		_, _ = a.db.ExecContext(ctx, "UPDATE covers SET used=? WHERE id=? AND used<?", now, it.ID, now-60)
	}
	return b, err
}
func (a *App) makeCover(ctx context.Context, f *os.File, it Item) ([]byte, error) {
	release, err := a.covers.acquire(ctx, it.ID+":"+it.Version)
	if err != nil {
		return nil, err
	}
	defer release()
	if data, e := a.cached(ctx, it); e == nil {
		return data, nil
	}
	var data []byte
	if it.Kind == "image" {
		data, err = a.prepareImage(ctx, f, &it)
	} else {
		select {
		case a.encoders <- struct{}{}:
			defer func() { <-a.encoders }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		data, err = cover(ctx, a.ffmpeg, f, it)
	}
	if err != nil {
		return nil, err
	}
	a.storeCover(ctx, it, data)
	return data, nil
}

func (a *App) storeCover(ctx context.Context, it Item, data []byte) {
	_, e := a.db.ExecContext(ctx, `INSERT OR REPLACE INTO covers(id,version,jpeg,used)
 SELECT id,version,?,? FROM items WHERE id=? AND version=?`, data, time.Now().Unix(), it.ID, it.Version)
	if e == nil {
		_ = a.prune(ctx)
	}
}
func (a *App) prune(ctx context.Context) error {
	tx, e := a.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var used, limit int64
	if e = tx.QueryRowContext(ctx, "SELECT used,cache_mb*1048576 FROM usage,settings").Scan(&used, &limit); e != nil {
		return e
	}
	if used > limit {
		if e = dropOldest(ctx, tx, used-limit*95/100); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func dropOldest(ctx context.Context, tx *sql.Tx, excess int64) error {
	for excess > 0 {
		var id string
		var bytes int64
		if e := tx.QueryRowContext(ctx, "SELECT id,length(jpeg) FROM covers ORDER BY used,id LIMIT 1").Scan(&id, &bytes); e != nil {
			return e
		}
		if _, e := tx.ExecContext(ctx, "DELETE FROM covers WHERE id=?", id); e != nil {
			return e
		}
		excess -= bytes
	}
	return nil
}
