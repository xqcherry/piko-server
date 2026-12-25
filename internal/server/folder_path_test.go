package server

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestFolderPath(t *testing.T) {
	a := testApp(t)
	c, client, url := mobileFixture(t, a)
	dir := t.TempDir()
	writePreviewFile(t, filepath.Join(dir, "一层", "二层", "深层.png"), testPicture(t, "png", 16, 16))
	lib := c.addWithImages(dir)
	scanLibrary(t, a)
	m := mobileClient{t, client, url, ""}
	m.connect(c)

	root := m.list("files?folderId=" + lib + "&kind=all")
	if len(root.Items) != 1 || root.Items[0].Name != "一层" {
		t.Fatal(root)
	}
	first := root.Items[0]
	if _, body := m.call("GET", "/api/v1/folder-path/"+first.ID, "", "", 200); len(body) == 0 {
		t.Fatal("empty path response")
	} else {
		var path folderPathResponse
		if err := json.Unmarshal(body, &path); err != nil {
			t.Fatal(err)
		}
		if path.LibraryID != lib || len(path.Crumbs) != 2 ||
			path.Crumbs[0].ID != lib || path.Crumbs[1].ID != first.ID {
			t.Fatal(path)
		}
	}
	secondPage := m.list("files?folderId=" + first.ID + "&kind=all")
	if len(secondPage.Items) != 1 || secondPage.Items[0].Name != "二层" {
		t.Fatal(secondPage)
	}
	_, body := m.call("GET", "/api/v1/folder-path/"+secondPage.Items[0].ID, "", "", 200)
	var path folderPathResponse
	if err := json.Unmarshal(body, &path); err != nil {
		t.Fatal(err)
	}
	if len(path.Crumbs) != 3 || path.Crumbs[2].Name != "二层" {
		t.Fatal(path)
	}
	_, body = m.call("GET", "/api/v1/folder-path/"+lib, "", "", 200)
	path = folderPathResponse{}
	if err := json.Unmarshal(body, &path); err != nil || len(path.Crumbs) != 1 || path.Crumbs[0].ID != lib {
		t.Fatal(path, err)
	}
	m.call("GET", "/api/v1/folder-path/"+root.Items[0].ID+"/invalid", "", "", 404)
	deepPage := m.list("files?folderId=" + secondPage.Items[0].ID + "&kind=all")
	if len(deepPage.Items) != 1 || deepPage.Items[0].Kind != "image" {
		t.Fatal(deepPage)
	}
	m.call("GET", "/api/v1/folder-path/"+deepPage.Items[0].ID, "", "", 404)
	m.call("GET", "/api/v1/folder-path/unknown", "", "", 404)
	unauth := mobileClient{t, client, url, ""}
	unauth.call("GET", "/api/v1/folder-path/"+lib, "", "", 401)
}
