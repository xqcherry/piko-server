package server

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestUpgradeKeepsLegacyLibrariesVideoOnly(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "piko.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range migrations[:4] {
		if _, err = db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec("PRAGMA user_version=4; INSERT INTO libraries(id,name,path,videos,bytes) VALUES('before','影片','old',9,800)"); err != nil {
		t.Fatal(err)
	}
	if err = initialize(db); err != nil {
		t.Fatal(err)
	}
	l := libraryState(t, &App{db: db})
	if l.IncludeImages || l.Images != 0 || l.Videos != 9 || l.Bytes != 800 {
		t.Fatal(l)
	}
}

func testPicture(t *testing.T, kind string, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{200, 30, 60, 255}
			if x >= w/2 {
				c = color.RGBA{80, 160, 220, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	var err error
	switch kind {
	case "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "png":
		err = png.Encode(&buf, img)
	case "gif":
		p := image.NewPaletted(img.Bounds(), color.Palette{color.White, color.Black})
		err = gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{p, p}, Delay: []int{10, 10}})
	case "webp":
		// Solid green 23 x 17 lossless WebP; the stdlib doesn't have a WebP encoder.
		data, e := hex.DecodeString("524946461e000000574542505650384c110000002f1600040007d0d19ad4aeff8188e87f0000")
		if e != nil {
			t.Fatal(e)
		}
		return data
	default:
		t.Fatal(kind)
	}
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func putFile(t *testing.T, file string, data []byte) {
	t.Helper()
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func scanLibrary(t *testing.T, a *App) Library {
	t.Helper()
	if !a.scanNext(t.Context()) {
		t.Fatal("no scan queued")
	}
	l := libraryState(t, a)
	if l.Status != "ready" {
		t.Fatal(l)
	}
	return l
}

func (c *console) addWithImages(dir string) string {
	c.t.Helper()
	body, _ := json.Marshal(map[string]any{"path": dir, "includeImages": true})
	var res struct{ ID string }
	if err := json.Unmarshal([]byte(c.call("POST", "libraries", string(body), 201)), &res); err != nil {
		c.t.Fatal(err)
	}
	return res.ID
}

func TestPhotoFormatsRotationAndIncrementalIndex(t *testing.T) {
	a := testApp(t)
	a.ffmpeg, a.ffprobe = "", ""
	c := setupConsole(t, a)
	dir := t.TempDir()
	jpg := testPicture(t, "jpeg", 1280, 640)
	// APP1, TIFF little-endian, orientation 6 (rotate 90 degrees clockwise).
	exif, err := hex.DecodeString("ffe1002245786966000049492a0008000000010012010300010000000600000000000000")
	if err != nil {
		t.Fatal(err)
	}
	portrait := bytes.Join([][]byte{jpg[:2], exif, jpg[2:]}, nil)
	animated, err := hex.DecodeString("524946468800000057454250565038580a00000002000000160000100000414e494d06000000ffffffff0000414e4d462a000000000000000000160000100000640000025650384c110000002f1600040007d0d19ad4aeff8188e87f0000414e4d462a000000000000000000160000100000640000005650384c110000002f160004000750a1be17adff8188e87f0000")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{
		"动态.webp": animated,
		"海 边.jpg": jpg, "手机.JPEG": portrait, "画板.PNG": testPicture(t, "png", 31, 43),
		"风景.weBP": testPicture(t, "webp", 23, 17), "动画.gif": testPicture(t, "gif", 23, 17),
	}
	var size int64
	for name, data := range files {
		putFile(t, filepath.Join(dir, name), data)
		size += int64(len(data))
	}
	putFile(t, filepath.Join(dir, ".隐藏.jpg"), jpg)
	putFile(t, filepath.Join(dir, "损坏.jpg"), jpg[:len(jpg)/2])
	putFile(t, filepath.Join(dir, "假图.png"), jpg)
	putFile(t, filepath.Join(dir, "其他.svg"), []byte("<svg></svg>"))
	_ = os.Symlink(filepath.Join(dir, "手机.JPEG"), filepath.Join(dir, "链接.JPEG"))
	lib := c.addWithImages(dir)
	l := scanLibrary(t, a)
	if !l.IncludeImages || l.Images != len(files) || l.Videos != 0 || l.Bytes != size || !strings.Contains(l.Detail, "2 个") {
		t.Fatal(l)
	}
	for name := range files {
		var it Item
		if err = a.db.QueryRow("SELECT id,version,width,height FROM items WHERE name=? AND kind='image'", name).Scan(&it.ID, &it.Version, &it.Width, &it.Height); err != nil {
			t.Fatal(name, err)
		}
		data, e := a.cached(t.Context(), it)
		if e != nil {
			t.Fatal(name, e)
		}
		poster, e := jpeg.Decode(bytes.NewReader(data))
		if e != nil || poster.Bounds().Dx() > coverEdge || poster.Bounds().Dy() > coverEdge {
			t.Fatal(name, e)
		}
		switch name {
		case "手机.JPEG":
			if it.Width != 640 || it.Height != 1280 || poster.Bounds().Size() != image.Pt(320, 640) {
				t.Fatal(it, poster.Bounds())
			}
			r, _, b, _ := poster.At(80, 40).RGBA()
			if r <= b {
				t.Fatal("rotation reversed")
			}
		case "海 边.jpg":
			if it.Width != 1280 || it.Height != 640 {
				t.Fatal(it)
			}
		case "画板.PNG":
			if it.Width != 31 || it.Height != 43 {
				t.Fatal(it)
			}
		default:
			if it.Width != 23 || it.Height != 17 {
				t.Fatal(it)
			}
		}
	}
	// An unchanged scan must not write either successful or failed entries again.
	if _, err = a.db.Exec("CREATE TRIGGER unchanged BEFORE INSERT ON items BEGIN SELECT RAISE(ABORT,'re-probed'); END;"); err != nil {
		t.Fatal(err)
	}
	c.call("POST", "libraries/"+lib+"/scan", "", 202)
	if after := scanLibrary(t, a); after.Images != l.Images || after.Detail != l.Detail {
		t.Fatal(after)
	}
	if _, err = a.db.Exec("DROP TRIGGER unchanged"); err != nil {
		t.Fatal(err)
	}
	putFile(t, filepath.Join(dir, "损坏.jpg"), jpg)
	putFile(t, filepath.Join(dir, "海 边.jpg"), testPicture(t, "jpeg", 45, 33))
	if err = os.Remove(filepath.Join(dir, "动画.gif")); err != nil {
		t.Fatal(err)
	}
	c.call("POST", "libraries/"+lib+"/scan", "", 202)
	if after := scanLibrary(t, a); after.Images != len(files) || !strings.Contains(after.Detail, "1 个") {
		t.Fatal(after)
	}
	var n int
	if err = a.db.QueryRow("SELECT count(*) FROM items WHERE kind='image' AND width=45 AND height=33").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err = a.db.QueryRow("SELECT count(*) FROM covers").Scan(&n); err != nil || n != len(files) {
		t.Fatal(n, err)
	}
}

func TestImageSharingMixedPagesAndRevocation(t *testing.T) {
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	m := mobileClient{t, client, url, ""}
	m.connect(c)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "旅行"), 0700); err != nil {
		t.Fatal(err)
	}
	vid := makeVideo(t, filepath.Join(dir, "b.mp4"))
	pic := testPicture(t, "png", 320, 180)
	putFile(t, filepath.Join(dir, "a.png"), pic)
	putFile(t, filepath.Join(dir, "旅行", "旅途.png"), pic)
	putFile(t, filepath.Join(dir, "c.PNG"), pic)
	lib := c.add(dir)
	old := scanLibrary(t, a)
	photos := "libraries/" + lib + "/images"
	if old.IncludeImages || old.Images != 0 || old.Videos != 1 || old.Bytes != int64(len(vid)) {
		t.Fatal(old)
	}
	if p := m.list("media?folderId=" + lib); len(p.Items) != 1 {
		t.Fatal(p)
	}
	c.call("PUT", photos, "{}", 400)
	c.call("PUT", photos, `{"includeImages":true}`, 204)
	l := scanLibrary(t, a)
	if !l.IncludeImages || l.Images != 3 || l.Videos != 1 || l.Bytes != int64(len(vid)+len(pic)*3) {
		t.Fatal(l)
	}
	legacy := m.list("files?folderId=" + lib)
	if len(legacy.Items) != 2 || legacy.Items[1].Kind != "video" {
		t.Fatal(legacy)
	}
	video := legacy.Items[1].ID
	if p := m.list("videos?folderId=" + lib); len(p.Items) != 1 || p.Items[0].ID != video {
		t.Fatal(p)
	}
	m.call("GET", "/api/v1/videos?folderId="+lib+"&kind=image", "", "", 400)
	nested := m.list("media?folderId=" + legacy.Items[0].ID + "&kind=image")
	if len(nested.Items) != 1 || nested.Items[0].ParentName != "旅行" || nested.Items[0].Kind != "image" {
		t.Fatal(nested)
	}
	pageAll := func(path string) []string {
		t.Helper()
		names := []string{}
		cursor := ""
		for {
			p := m.list(path + "&limit=1&cursor=" + cursor)
			if len(p.Items) != 1 || len(names) > 6 {
				t.Fatal(p.Items, names)
			}
			names = append(names, p.Items[0].Name)
			if p.Next == "" {
				return names
			}
			cursor = p.Next
		}
	}
	if names := pageAll("files?folderId=" + lib + "&kind=all"); !slices.Equal(names, []string{"旅行", "a.png", "b.mp4", "c.PNG"}) {
		t.Fatal(names)
	}
	if names := pageAll("media?folderId=" + lib); !slices.Equal(names, []string{"a.png", "b.mp4", "c.PNG", "旅途.png"}) {
		t.Fatal(names)
	}
	if names := pageAll("files?folderId=" + lib + "&kind=image"); !slices.Equal(names, []string{"旅行", "a.png", "c.PNG"}) {
		t.Fatal(names)
	}
	item := nested.Items[0]
	m.call("GET", "/api/v1/media?folderId="+lib+"&kind=video&cursor="+item.ID, "", "", 400)
	original := "/api/v1/image/" + item.ID
	cover := "/api/v1/thumbnail/" + item.ID
	mobileClient{t, client, url, ""}.call("GET", original, "", "", 401)
	m.call("GET", "/api/v1/stream/"+item.ID, "", "", 404)
	m.call("GET", "/api/v1/image/"+video, "", "", 404)
	headers, body := m.call("GET", original, "", "", 200)
	if !bytes.Equal(body, pic) || headers.Get("ETag") != strconv.Quote(item.Version) || headers.Get("Content-Type") != "image/png" || headers.Get("Cache-Control") != "private, no-store" {
		t.Fatal(headers)
	}
	_, part := m.call("GET", original, "", "bytes=3-7", 206)
	if !bytes.Equal(part, pic[3:8]) {
		t.Fatal(part)
	}
	if _, err := a.db.Exec("DELETE FROM covers WHERE id=?", item.ID); err != nil {
		t.Fatal(err)
	}
	headers, thumb := m.call("GET", cover, "", "", 200)
	if headers.Get("Content-Type") != "image/jpeg" || !bytes.HasPrefix(thumb, []byte{0xff, 0xd8}) {
		t.Fatal(headers)
	}
	for _, path := range []string{original, cover} {
		req, _ := http.NewRequest("GET", url+path, nil)
		req.Header.Set("Authorization", "Bearer "+m.token)
		req.Header.Set("If-Match", `"previous"`)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 412 {
			t.Fatal(path, res.StatusCode)
		}
	}
	leaseFor := func(path string) *http.Request {
		r, _ := http.NewRequest("GET", url+path, nil)
		r.Header.Set("Authorization", "Bearer "+m.token)
		req, cleanup, ok := a.authorize(r)
		if !ok {
			t.Fatal("unauthorized")
		}
		t.Cleanup(cleanup)
		return req
	}
	movie, photo := leaseFor("/api/v1/stream/"+video), leaseFor(original)
	c.call("PUT", photos, `{"includeImages":false}`, 204)
	if movie.Context().Err() != nil || photo.Context().Err() == nil {
		t.Fatal("wrong lease canceled")
	}
	// No intervening rescan is needed, including for a cached poster.
	m.call("GET", original, "", "", 404)
	m.call("GET", cover, "", "", 404)
	m.call("GET", "/api/v1/stream/"+video, "", "bytes=0-1", 206)
	if p := m.list("media?folderId=" + lib + "&kind=image"); len(p.Items) != 0 {
		t.Fatal(p)
	}
	if _, err := a.cached(t.Context(), item); err == nil {
		t.Fatal("cached poster retained")
	}
	if after := libraryState(t, a); after.IncludeImages || after.Images != 0 || after.Bytes != old.Bytes {
		t.Fatal(after)
	}
	if _, err := os.Stat(filepath.Join(dir, "旅行", "旅途.png")); err != nil {
		t.Fatal(err)
	}
}

func TestImageLimitsAndInvalidExif(t *testing.T) {
	a := testApp(t)
	c := setupConsole(t, a)
	dir := t.TempDir()
	for i, size := range [][2]uint32{{32769, 1}, {10000, 8000}} {
		b := testPicture(t, "png", 8, 4)
		binary.BigEndian.PutUint32(b[16:20], size[0])
		binary.BigEndian.PutUint32(b[20:24], size[1])
		binary.BigEndian.PutUint32(b[29:33], crc32.ChecksumIEEE(b[12:29]))
		if _, err := png.DecodeConfig(bytes.NewReader(b)); err != nil {
			t.Fatal(err)
		}
		putFile(t, filepath.Join(dir, fmt.Sprintf("%d.png", i)), b)
	}
	c.addWithImages(dir)
	if l := scanLibrary(t, a); l.Images != 0 || !strings.Contains(l.Detail, "2 个") {
		t.Fatal(l)
	}
	if _, err := a.prepareImage(t.Context(), nil, &Item{Size: maxImageBytes + 1}); err == nil {
		t.Fatal("oversize image")
	}
	if v := exifOrientation([]byte("II*\x00\xff\xff\xff\xff")); v != 1 {
		t.Fatal(v)
	}
}

func TestDisablePhotosCancelsPendingDecode(t *testing.T) {
	a := testApp(t)
	c := setupConsole(t, a)
	dir := t.TempDir()
	putFile(t, filepath.Join(dir, "海.PNG"), testPicture(t, "png", 16, 9))
	lib := c.addWithImages(dir)
	a.imageDecoder <- struct{}{}
	defer func() { <-a.imageDecoder }()
	done := make(chan bool, 1)
	go func() { done <- a.scanNext(t.Context()) }()
	deadline := time.Now().Add(4 * time.Second)
	for a.scan.progress().Total == 0 {
		if time.Now().After(deadline) {
			t.Fatal("scanner did not reach image")
		}
		time.Sleep(time.Millisecond)
	}
	c.call("PUT", fmt.Sprintf("libraries/%s/images", lib), `{"includeImages":false}`, 204)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("scanner did not stop")
	}
	if l := libraryState(t, a); l.Status != "pending" || l.Images != 0 || l.IncludeImages {
		t.Fatal(l)
	}
	var n int
	if err := a.db.QueryRow("SELECT count(*) FROM items WHERE library_id=?", lib).Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
