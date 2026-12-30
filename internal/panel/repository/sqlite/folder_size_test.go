package sqlite

import (
	"context"
	"testing"

	"github.com/mycloud/mycloud/internal/panel/domain"
)

func TestFolderSize(t *testing.T) {
	ctx := context.Background()
	s, user, _, drive := setupTestStoreWithDrive(t, 10000)
	for _, f := range []domain.FileNode{
		{ID: "folder", IsDir: true},
		{ID: "nested", ParentID: "folder", IsDir: true},
		{ID: "empty", IsDir: true},
		{ID: "a", ParentID: "folder", SizeBytes: 10},
		{ID: "b", ParentID: "nested", SizeBytes: 25},
		{ID: "gone", ParentID: "nested", IsTrashed: true, IsDir: true},
		{ID: "c", ParentID: "gone", SizeBytes: 50},
	} {
		f.Name, f.DriveID, f.CreatedBy = f.ID, drive, user
		if err := s.CreateFile(ctx, &f); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.ListFiles(ctx, drive, "", false)
	if err != nil || len(rows) != 2 || rows[0].SizeBytes != 0 || rows[1].SizeBytes != 35 {
		t.Fatalf("list %+v %v", rows, err)
	}
	rows, err = s.SearchFiles(ctx, user, "folder")
	if err != nil || len(rows) != 1 || rows[0].SizeBytes != 35 {
		t.Fatalf("search %+v %v", rows, err)
	}
}
