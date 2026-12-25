package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePreviewFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func libraryViews(t *testing.T, m mobileClient) []LibraryView {
	t.Helper()
	_, body := m.call("GET", "/api/v1/libraries", "", "", 200)
	var page struct {
		Items []LibraryView `json:"items"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		t.Fatal(err)
	}
	return page.Items
}

func TestFolderPreviews(t *testing.T) {
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	dir := t.TempDir()
	pic := testPicture(t, "png", 64, 48)
	vid := makeVideo(t, filepath.Join(dir, "z.mp4"))

	for _, name := range []string{"a.png", "b.png", "c.png", "d.png", "e.png"} {
		writePreviewFile(t, filepath.Join(dir, "多图", name), pic)
	}
	writePreviewFile(t, filepath.Join(dir, "混合", "b.png"), pic)
	writePreviewFile(t, filepath.Join(dir, "混合", "a.mp4"), vid)
	writePreviewFile(t, filepath.Join(dir, "混合", "c.mp4"), vid)
	writePreviewFile(t, filepath.Join(dir, "空", "keep"), nil)
	writePreviewFile(t, filepath.Join(dir, "只有子目录", "子", "深层.png"), pic)
	writePreviewFile(t, filepath.Join(dir, "a-root.png"), pic)

	lib := c.addWithImages(dir)
	scanLibrary(t, a)
	m := mobileClient{t, client, url, ""}
	m.connect(c)

	views := libraryViews(t, m)
	if len(views) != 1 || views[0].ID != lib {
		t.Fatal(views)
	}

	page := m.list("files?folderId=" + lib + "&kind=all")
	byName := make(map[string]Item)
	for _, it := range page.Items {
		byName[it.Name] = it
	}
	if got := namesForPreview(views[0].Previews, page.Items); strings.Join(got, ",") != "a-root.png,z.mp4" {
		t.Fatalf("library previews = %v", got)
	}
	many := byName["多图"]
	manyChildren := m.list("files?folderId=" + many.ID + "&kind=all")
	if got := namesForPreview(many.Previews, manyChildren.Items); strings.Join(got, ",") != "a.png,b.png,c.png,d.png" {
		t.Fatalf("many previews = %v", got)
	}
	for _, p := range many.Previews {
		if p.ID == "" || p.Kind != "image" || p.Version == "" || p.Width != 64 || p.Height != 48 {
			t.Fatal(p)
		}
	}
	mixed := byName["混合"]
	if len(mixed.Previews) != 3 {
		t.Fatalf("mixed previews = %v", mixed.Previews)
	}
	if mixed.Previews[0].Kind != "video" || mixed.Previews[1].Kind != "image" || mixed.Previews[2].Kind != "video" {
		t.Fatal(mixed.Previews)
	}
	if len(byName["空"].Previews) != 0 || len(byName["只有子目录"].Previews) != 0 {
		t.Fatal("empty or indirect folder should not have previews")
	}
	empty := byName["空"]
	if len(empty.Previews) != 0 {
		t.Fatal(empty.Previews)
	}

	if _, body := m.call("GET", "/api/v1/thumbnail/"+mixed.Previews[0].ID, "", "", 200); len(body) == 0 {
		t.Fatal("preview thumbnail unavailable")
	}

}

func TestFolderPreviewsRespectImageSharing(t *testing.T) {
	if tool("ffprobe") == "" {
		t.Skip("image-sharing preview test requires ffprobe")
	}
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	dir := t.TempDir()
	writePreviewFile(t, filepath.Join(dir, "照片", "a.png"), testPicture(t, "png", 32, 24))
	writePreviewFile(t, filepath.Join(dir, "照片", "b.png"), testPicture(t, "png", 32, 24))
	lib := c.add(dir)
	scanLibrary(t, a)
	m := mobileClient{t, client, url, ""}
	m.connect(c)

	if got := libraryViews(t, m)[0].Previews; len(got) != 0 {
		t.Fatalf("images leaked while sharing disabled: %v", got)
	}
	page := m.list("files?folderId=" + lib + "&kind=all")
	if len(page.Items) != 1 || len(page.Items[0].Previews) != 0 {
		t.Fatal(page)
	}

	c.call("PUT", "libraries/"+lib+"/images", `{"includeImages":true}`, 204)
	scanLibrary(t, a)
	if got := libraryViews(t, m)[0].Previews; len(got) != 0 {
		t.Fatalf("root has no direct images; got %v", got)
	}
	page = m.list("files?folderId=" + lib + "&kind=all")
	if len(page.Items) != 1 || len(page.Items[0].Previews) != 2 {
		t.Fatal(page)
	}
	if page.Items[0].Previews[0].Kind != "image" || page.Items[0].Previews[0].Width != 32 {
		t.Fatal(page.Items[0].Previews)
	}
}

func namesForPreview(refs []PreviewRef, items []Item) []string {
	byID := make(map[string]string, len(items))
	for _, it := range items {
		byID[it.ID] = it.Name
	}
	names := make([]string, 0, len(refs))
	for _, ref := range refs {
		names = append(names, byID[ref.ID])
	}
	return names
}
