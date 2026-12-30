package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mycloud/mycloud/internal/panel/features"
)

func TestCollectorAuthAndOutput(t *testing.T) {
	mgr := features.NewManager(nil)
	col := NewCollector(nil, mgr)

	// 預設停用應回傳 404
	rec := httptest.NewRecorder()
	col.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("停用狀態預期 404，實際 %d", rec.Code)
	}

	// 啟用並設定 Bearer Token
	cfg := features.DefaultSettings()
	cfg.Metrics.Enabled = true
	cfg.Metrics.BearerToken = "secret-prom-token"
	if _, err := mgr.Save(context.Background(), cfg, false, false); err != nil {
		t.Fatalf("儲存設定失敗: %v", err)
	}

	rec = httptest.NewRecorder()
	col.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("缺少 Token 預期 401，實際 %d", rec.Code)
	}

	col.RecordHTTPRequest(200)
	col.RecordInstantUpload()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	req.Header.Set("Authorization", "Bearer secret-prom-token")
	rec = httptest.NewRecorder()
	col.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("合法 Token 預期 200，實際 %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "mycloud_http_requests_total 1") || !strings.Contains(body, "mycloud_instant_uploads_total 1") {
		t.Fatalf("指標輸出不符預期:\n%s", body)
	}
}
