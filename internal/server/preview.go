package server

import (
	"context"
	"strings"
)

// PreviewRef is a lightweight reference to a direct child media item that can
// provide a thumbnail for a folder card. Binary thumbnails still come from the
// authenticated /thumbnail/{id} endpoint with If-Match validation.
type PreviewRef struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Version string `json:"version"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

func previewPlaceholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func (a *App) folderPreviews(ctx context.Context, libraryID string, folderIDs []string) (map[string][]PreviewRef, error) {
	out := make(map[string][]PreviewRef)
	if len(folderIDs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(folderIDs)+1)
	args = append(args, libraryID)
	for _, id := range folderIDs {
		args = append(args, id)
	}
	query := `WITH ranked AS (
 SELECT i.id,i.parent,i.kind,i.version,i.width,i.height,
        ROW_NUMBER() OVER (PARTITION BY i.parent ORDER BY i.name,i.id) AS rn
 FROM items i JOIN libraries l ON l.id=i.library_id
 WHERE i.library_id=? AND i.parent IN (` + previewPlaceholders(len(folderIDs)) + `)
   AND i.kind IN ('video','image') AND (i.kind!='image' OR l.include_images=1)
)
 SELECT id,parent,kind,version,width,height FROM ranked
 WHERE rn<=4 ORDER BY parent,rn`
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PreviewRef
		var parent string
		if err = rows.Scan(&p.ID, &parent, &p.Kind, &p.Version, &p.Width, &p.Height); err != nil {
			return nil, err
		}
		out[parent] = append(out[parent], p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// libraryPreviews returns root-folder previews for each shared library. A
// library root is also the parent ID of its top-level children, so one query
// can cover every library.
func (a *App) libraryPreviews(ctx context.Context, libs []Library) (map[string][]PreviewRef, error) {
	out := make(map[string][]PreviewRef)
	if len(libs) == 0 {
		return out, nil
	}
	args := make([]any, 0, len(libs))
	for _, l := range libs {
		args = append(args, l.ID)
	}
	query := `WITH ranked AS (
 SELECT i.id,i.parent,i.kind,i.version,i.width,i.height,
        ROW_NUMBER() OVER (PARTITION BY i.parent ORDER BY i.name,i.id) AS rn
 FROM items i JOIN libraries l ON l.id=i.library_id
 WHERE i.parent IN (` + previewPlaceholders(len(libs)) + `)
   AND i.library_id=i.parent AND i.kind IN ('video','image')
   AND (i.kind!='image' OR l.include_images=1)
)
 SELECT id,parent,kind,version,width,height FROM ranked
 WHERE rn<=4 ORDER BY parent,rn`
	rows, err := a.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p PreviewRef
		var parent string
		if err = rows.Scan(&p.ID, &parent, &p.Kind, &p.Version, &p.Width, &p.Height); err != nil {
			return nil, err
		}
		out[parent] = append(out[parent], p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
