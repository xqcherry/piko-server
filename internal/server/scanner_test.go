package server

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func makeVideo(t *testing.T, path string) []byte {
	t.Helper()
	exe := tool("ffmpeg")
	if exe == "" || tool("ffprobe") == "" {
		t.Skip("integration test requires ffmpeg and ffprobe")
	}
	cmd := exec.Command(exe, "-hide_banner", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=15", "-t", "2", "-c:v", "mpeg4", "-threads", "1", "-movflags", "+faststart", path)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("sample failed: %v %s", e, out)
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func libraryState(t *testing.T, a *App) Library {
	t.Helper()
	libs, e := a.libraries(t.Context())
	if e != nil || len(libs) != 1 {
		t.Fatal(libs, e)
	}
	return libs[0]
}

func TestIndexAndCache(t *testing.T) {
	a := testApp(t)
	c := setupConsole(t, a)
	dir := filepath.Join(t.TempDir(), "共享 #1")
	folder := filepath.Join(dir, "旅行")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(folder, "夏 日.mp4")
	video := makeVideo(t, path)
	os.WriteFile(filepath.Join(dir, "bad.mkv"), []byte("not media"), 0600)
	os.WriteFile(filepath.Join(dir, "ignored.txt"), video, 0600)
	os.Symlink(path, filepath.Join(dir, "symlink.mp4"))
	id := c.add(dir)
	rescan := func() Library {
		t.Helper()
		c.call("POST", "libraries/"+id+"/scan", "", 202)
		if !a.scanNext(t.Context()) {
			t.Fatal("no task")
		}
		return libraryState(t, a)
	}
	if !a.scanNext(t.Context()) {
		t.Fatal("missing first task")
	}
	l := libraryState(t, a)
	if l.Status != "ready" || l.Videos != 1 || l.Bytes != int64(len(video)) || l.Detail == "" {
		t.Fatal(l)
	}
	var it Item
	if err := a.db.QueryRow("SELECT id,version,width,height,duration FROM items WHERE kind='video'").Scan(&it.ID, &it.Version, &it.Width, &it.Height, &it.Duration); err != nil {
		t.Fatal(err)
	}
	if it.Width != 320 || it.Height != 180 || it.Duration != 2000 {
		t.Fatal(it)
	}
	buf, e := a.cached(t.Context(), it)
	if e != nil || !bytes.HasPrefix(buf, []byte{255, 216}) {
		t.Fatalf("missing JPEG: %v", e)
	}
	// The next scan must reuse stable entries even when spawning the probe would fail.
	probe := a.ffprobe
	a.ffprobe = filepath.Join(dir, "none")
	if l = rescan(); l.Videos != 1 {
		t.Fatal(l)
	}
	a.ffprobe = probe
	renamed := filepath.Join(dir, "第二个文件.MP4")
	if err := os.Rename(path, renamed); err != nil {
		t.Fatal(err)
	}
	if l = rescan(); l.Videos != 1 {
		t.Fatal(l)
	}
	if _, err := a.cached(t.Context(), it); err == nil {
		t.Fatal("old cache not evicted")
	}
	if err := os.Rename(dir, dir+"-unmounted"); err != nil {
		t.Fatal(err)
	}
	if l = rescan(); l.Status != "offline" || l.Videos != 1 {
		t.Fatal(l)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if l = rescan(); l.Status != "offline" || l.Videos != 1 {
		t.Fatal(l)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"-unmounted", dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(renamed); err != nil {
		t.Fatal(err)
	}
	if l = rescan(); l.Videos != 0 || l.Status != "ready" {
		t.Fatal(l)
	}
	var n int
	if e = a.db.QueryRow("SELECT used FROM usage").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
func TestWorker(t *testing.T) {
	a := testApp(t)
	if a.ffprobe == "" {
		t.Skip("no ffprobe")
	}
	a.Start()
	c := setupConsole(t, a)
	id := c.add(t.TempDir())
	deadline := time.Now().Add(5 * time.Second)
	for libraryState(t, a).Status != "ready" {
		if time.Now().After(deadline) {
			t.Fatal("worker did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.call("DELETE", "libraries/"+id, "", 204)
}
