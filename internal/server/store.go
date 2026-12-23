package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Migrations run transactionally. Never reinterpret a database written by a newer binary.
var migrations = []string{
	`CREATE TABLE settings (
 slot INTEGER PRIMARY KEY CHECK(slot=1),
 server_id TEXT NOT NULL,
 name TEXT NOT NULL,
 password BLOB,
 address TEXT NOT NULL DEFAULT '',
 port INTEGER NOT NULL DEFAULT 9528,
 scan_minutes INTEGER NOT NULL DEFAULT 0,
 cache_mb INTEGER NOT NULL DEFAULT 512
 );`,
	`CREATE TABLE libraries (
 id TEXT PRIMARY KEY, name TEXT NOT NULL, path TEXT NOT NULL UNIQUE,
 status TEXT NOT NULL DEFAULT 'pending', videos INTEGER NOT NULL DEFAULT 0,
 bytes INTEGER NOT NULL DEFAULT 0, updated INTEGER NOT NULL DEFAULT 0,
 detail TEXT NOT NULL DEFAULT ''
 );`,
	mediaTables,
	`CREATE TABLE identity (slot INTEGER PRIMARY KEY CHECK(slot=1),certificate BLOB NOT NULL,private_key BLOB NOT NULL);
 CREATE TABLE devices (id TEXT PRIMARY KEY,name TEXT NOT NULL,token_hash BLOB UNIQUE NOT NULL,created INTEGER NOT NULL,last_seen INTEGER NOT NULL);`,
	`ALTER TABLE libraries ADD COLUMN include_images INTEGER NOT NULL DEFAULT 0;
 ALTER TABLE libraries ADD COLUMN images INTEGER NOT NULL DEFAULT 0;
 CREATE INDEX mixed_folder ON items(parent,kind!='folder',name,id);`,
}

type Settings struct {
	ID          string `json:"serverId"`
	Name        string `json:"name"`
	Address     string `json:"address"`
	Port        int    `json:"port"`
	ScanMinutes int    `json:"scanMinutes"`
	CacheMB     int    `json:"cacheMb"`
}

func openStore(dir string) (*sql.DB, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("无法创建数据目录，请检查 -data：%w", err)
	}
	path := filepath.Join(dir, "piko.db")
	f, e := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, fmt.Errorf("数据目录不可写，请检查 -data 权限：%w", e)
	}
	if e = f.Close(); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite", path)
	if e != nil {
		return nil, e
	}
	// Keep connection-local foreign keys and writer serialization deterministic.
	db.SetMaxOpenConns(1)
	if e = initialize(db); e != nil {
		db.Close()
		return nil, fmt.Errorf("初始化数据库失败，请检查数据目录权限及版本：%w", e)
	}
	return db, nil
}
func initialize(db *sql.DB) error {
	for _, q := range []string{"PRAGMA busy_timeout=5000", "PRAGMA journal_mode=WAL", "PRAGMA foreign_keys=ON", "PRAGMA recursive_triggers=ON"} {
		if _, e := db.Exec(q); e != nil {
			return e
		}
	}
	tx, e := db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var v int
	if e = tx.QueryRow("PRAGMA user_version").Scan(&v); e != nil {
		return e
	}
	if v < 0 || v > len(migrations) {
		return errors.New("数据库版本不兼容")
	}
	for ; v < len(migrations); v++ {
		if _, e = tx.Exec(migrations[v]); e != nil {
			return e
		}
		if _, e = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", v+1)); e != nil {
			return e
		}
	}
	if _, e = tx.Exec("INSERT OR IGNORE INTO settings(slot,server_id,name) VALUES(1,?,?)", rand.Text(), "Piko Server"); e != nil {
		return e
	}
	return tx.Commit()
}
func (a *App) settings(ctx context.Context) (s Settings, err error) {
	err = a.db.QueryRowContext(ctx, "SELECT server_id,name,address,port,scan_minutes,cache_mb FROM settings WHERE slot=1").Scan(&s.ID, &s.Name, &s.Address, &s.Port, &s.ScanMinutes, &s.CacheMB)
	return
}
