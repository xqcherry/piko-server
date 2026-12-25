package server

import (
	"context"
	"errors"
	"os"
)

type rootKeyMigration struct {
	id, path, key string
}

func rootKeyForPath(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil {
		return "", e
	}
	if !info.IsDir() {
		return "", errors.New("not a directory")
	}
	return fileKey(path, f)
}

// Upgrade legacy Dev:Ino keys once paths are available. This is what lets an
// already-configured library survive the move to the stable Darwin identity.
func (a *App) migrateLegacyRootKeys(ctx context.Context) error {
	rows, e := a.db.QueryContext(ctx, "SELECT id,path,root_key FROM libraries")
	if e != nil {
		return e
	}
	var todo []rootKeyMigration
	for rows.Next() {
		var m rootKeyMigration
		if e = rows.Scan(&m.id, &m.path, &m.key); e != nil {
			rows.Close()
			return e
		}
		if needsRootKeyMigration(m.key) {
			todo = append(todo, m)
		}
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return e
	}
	changed := false
	for _, m := range todo {
		key, e := rootKeyForPath(m.path)
		if e != nil {
			continue
		}
		result, e := a.db.ExecContext(ctx, `UPDATE libraries
 SET root_key=?, detail=CASE WHEN status='offline' THEN '' ELSE detail END,
 status=CASE WHEN status='offline' THEN 'pending' ELSE status END
 WHERE id=? AND root_key=?`, key, m.id, m.key)
		if e != nil {
			return e
		}
		if n, _ := result.RowsAffected(); n > 0 {
			changed = true
		}
	}
	if changed {
		a.scan.notify()
	}
	return nil
}
