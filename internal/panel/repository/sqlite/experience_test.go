package sqlite

import (
	"context"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"testing"
	"time"
)

func TestCatalogTenThousand(t *testing.T) {
	ctx := context.Background()
	s, u, _, d := setupTestStoreWithDrive(t, 100000000)
	for _, f := range []domain.FileNode{{ID: "gone", IsDir: true, IsTrashed: true}, {ID: "child", ParentID: "gone"}} {
		f.DriveID = d
		f.Name = f.ID
		f.CreatedBy = u
		if err := s.CreateFile(ctx, &f); err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.db.SQL.ExecContext(ctx, `WITH RECURSIVE series(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM series WHERE i<10000)
INSERT INTO files(id,drive_id,parent_id,name,is_dir,mime_type,size_bytes,object_id,sha256,version_count,is_starred,is_trashed,created_by,created_at,updated_at)
SELECT printf('test%05d',i),?,'',printf('file%05d',i),0,'text/plain',1,'','',1,0,0,?,'2026-01-01T00:00:00Z','2026-01-01T00:00:00Z' FROM series`, d, u)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	cursor := ""
	count := 0
	for {
		page, err := s.Catalog(ctx, u, cursor, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range page {
			if f.ID <= cursor || f.ID == "child" {
				t.Fatal(f.ID)
			}
			cursor = f.ID
			count++
		}
		if len(page) < 500 {
			break
		}
	}
	if count != 10000 {
		t.Fatal(count)
	}
	t.Log("catalog", count, time.Since(start))
	if rows, err := s.Catalog(ctx, "other", "", false); err != nil || len(rows) != 0 {
		t.Fatal(err, len(rows))
	}
	start = time.Now()
	rows, err := s.ListFiles(ctx, d, "", false)
	if err != nil || len(rows) != 10000 {
		t.Fatal(err, len(rows))
	}
	t.Log("folder", len(rows), time.Since(start))
	ids := make([]string, len(rows))
	for i, f := range rows {
		ids[i] = f.ID
	}
	if s.BatchTrash(ctx, d, []string{ids[0], "missing"}, true) == nil {
		t.Fatal("invalid batch")
	}
	start = time.Now()
	for _, trash := range []bool{true, false} {
		if err := s.BatchTrash(ctx, d, ids, trash); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetFileByID(ctx, ids[0])
		if err != nil || got.IsTrashed != trash {
			t.Fatal(got, err)
		}
	}
	t.Log("batch trash and restore", time.Since(start))
}
