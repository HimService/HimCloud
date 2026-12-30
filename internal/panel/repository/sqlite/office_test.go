package sqlite

import (
	"context"
	"github.com/go-chi/chi/v5"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
	"github.com/mycloud/mycloud/internal/panel/wopi"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOfficeRoundTrip(t *testing.T) {
	ctx := context.Background()
	s, user, node, drive := setupTestStoreWithDrive(t, 25)
	if e := s.SetSetting(ctx, features.SettingKey, `{"integrations":{"wopi_enabled":true}}`); e != nil {
		t.Fatal(e)
	}
	if e := s.CreateFile(ctx, &domain.FileNode{ID: "doc", DriveID: drive, CreatedBy: user, Name: "a.docx", ObjectID: "before", SizeBytes: 6}); e != nil {
		t.Fatal(e)
	}
	h := wopi.NewHandler(s, features.NewManager(s), "testing-secret-for-office-host-123")
	h.Open = func(ctx context.Context, d *domain.Drive, f *domain.FileNode) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(f.ObjectID)), nil
	}
	h.Save = func(ctx context.Context, d *domain.Drive, f *domain.FileNode, uid string, b []byte) error {
		if e := s.SaveOfficeVersion(ctx, f, node, string(b), "hash", int64(len(b)), uid); e != nil {
			return e
		}
		f.ObjectID = string(b)
		f.VersionCount++
		return nil
	}
	router := chi.NewRouter()
	router.Handle("/wopi/files/{id}", h)
	router.Handle("/wopi/files/{id}/contents", h)
	tok := h.SignAccessToken("doc", user, time.Minute)
	call := func(op, key, body string, want int) string {
		t.Helper()
		path := "/wopi/files/doc"
		method := "POST"
		if op == "PUT" || op == "GET" {
			path += "/contents"
		}
		if op == "GET" || op == "INFO" {
			method = "GET"
		}
		req := httptest.NewRequest(method, path+"?access_token="+tok, strings.NewReader(body))
		req.Header.Set("X-WOPI-Lock", key)
		req.Header.Set("X-WOPI-Override", op)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s got %d %s", op, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	call("INFO", "", "", 200)
	call("LOCK", "alpha", "", 200)
	call("LOCK", "beta", "", 409)
	call("REFRESH_LOCK", "alpha", "", 200)
	call("PUT", "beta", "wrong", 409)
	call("PUT", "alpha", "after", 200)
	if call("GET", "", "", 200) != "after" {
		t.Fatal("data")
	}
	call("PUT", "alpha", strings.Repeat("x", 20), 507)
	assertDriveUsage(t, s, drive, 5, 0, 0, 6)
	call("UNLOCK", "alpha", "", 200)
	tok = "bad"
	call("GET", "", "", 401)
}
