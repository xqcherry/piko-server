package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSwitchNetwork(t *testing.T) {
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	current, e := a.settings(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	m := mobileClient{t, client, url, ""}
	m.connect(c)
	bad := current
	bad.Address = "203.0.113.1"
	body, _ := json.Marshal(bad)
	c.call("PUT", "settings", string(body), 400)
	after, e := a.settings(t.Context())
	if e != nil || current != after {
		t.Fatal("invalid settings changed the running configuration")
	}
	m.call("GET", "/api/v1/info", "", "", 200)
	c.invitation()
	current.Address = ""
	body, _ = json.Marshal(current)
	c.call("PUT", "settings", string(body), 204)
	c.call("POST", "invitation", "", 409)
	a.pairing.Lock()
	defer a.pairing.Unlock()
	if !a.pairing.expires.IsZero() {
		t.Fatal("old invitation is still valid")
	}
}

func TestLargeMediaAndVersions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("avoid allocating a non-sparse file on Windows")
	}
	// Simulate a pre-indexed sparse 5 GiB movie; only the trailer occupies disk blocks.
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	m := mobileClient{t, client, url, ""}
	m.connect(c)
	dir := t.TempDir()
	lib := c.add(dir)
	name := "模拟大文件.mp4"
	path := filepath.Join(dir, name)
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	trailer := []byte("trailer")
	const offset int64 = 5 << 30
	if _, e = f.WriteAt(trailer, offset); e != nil {
		f.Close()
		t.Skipf("sparse file unsupported: %v", e)
	}
	f.Close()
	fileInfo, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	_, e = a.db.Exec(`INSERT INTO items VALUES('large',?,?,?,?, 'video', ?, ?, 'rev', 100000, 1920,1080)`, lib, lib, name, name, fileInfo.Size(), fileInfo.ModTime().UnixNano())
	if e != nil {
		t.Fatal(e)
	}
	h, b := m.call("GET", "/api/v1/stream/large", "", fmt.Sprintf("bytes=%d-", offset), 206)
	if !bytes.Equal(b, trailer) || h.Get("ETag") != `"rev"` {
		t.Fatal(h, b)
	}
	if e = os.Truncate(path, 10); e != nil {
		t.Fatal(e)
	}
	m.call("GET", "/api/v1/stream/large", "", "", 404)
}

func TestThumbnailBudget(t *testing.T) {
	a := testApp(t)
	ctx := t.Context()
	_, err := a.db.Exec("INSERT INTO libraries(id,name,path) VALUES('lib','test','folder')")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		id := fmt.Sprint(i)
		_, err = a.db.Exec("INSERT INTO items VALUES(?, 'lib','lib',?,?,'video',100,1,'v',1,1,1)", id, id, id)
		if err != nil {
			t.Fatal(err)
		}
		_, err = a.db.Exec("INSERT INTO covers VALUES(?,'v',zeroblob(400000),?)", id, i)
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err = a.db.Exec("UPDATE settings SET cache_mb=1"); err != nil {
		t.Fatal(err)
	}
	if err = a.prune(ctx); err != nil {
		t.Fatal(err)
	}
	var total, count int
	if err = a.db.QueryRow("SELECT used,(SELECT count(*) FROM covers) FROM usage").Scan(&total, &count); err != nil || total != 800000 || count != 2 {
		t.Fatal(total, count, err)
	}
	if _, err = a.cached(ctx, Item{ID: "0", Version: "v"}); err == nil {
		t.Error("oldest cover was not evicted")
	}
	if _, err = a.cached(ctx, Item{ID: "2", Version: "v"}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.db.Exec("DELETE FROM libraries"); err != nil {
		t.Fatal(err)
	}
	if err = a.db.QueryRow("SELECT used FROM usage").Scan(&total); err != nil || total != 0 {
		t.Fatal(total, err)
	}
}

func TestInterruptedScanRestarts(t *testing.T) {
	a := testApp(t)
	if a.ffprobe == "" {
		t.Skip("no media tools")
	}
	c := setupConsole(t, a)
	c.add(t.TempDir())
	if _, e := a.db.Exec("UPDATE libraries SET status='scanning'"); e != nil {
		t.Fatal(e)
	}
	a.Start()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	for libraryState(t, a).Status != "ready" {
		if ctx.Err() != nil {
			t.Fatal("scan did not recover")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCoverQueueCancellationAndIsolation(t *testing.T) {
	var q coverQueue
	first, err := q.acquire(t.Context(), "film:one")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
	defer cancel()
	if _, err := q.acquire(ctx, "film:one"); err != context.DeadlineExceeded {
		t.Fatalf("same version must wait and honor cancellation: %v", err)
	}
	next, cancelNext := context.WithTimeout(t.Context(), time.Second)
	defer cancelNext()
	other, err := q.acquire(next, "film:two")
	if err != nil {
		t.Fatal("new version waited on old version", err)
	}
	other()
	first()
	retry, err := q.acquire(next, "film:one")
	if err != nil {
		t.Fatal(err)
	}
	retry()
	if len(q.pending) != 0 {
		t.Fatal("outstanding poster jobs")
	}
}
