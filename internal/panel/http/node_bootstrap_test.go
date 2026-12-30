package httpapi

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
)

func TestValidateNodePublicURL(t *testing.T) {
	validCases := []struct {
		in   string
		want string
	}{
		{"https://tw02-drive.example.com/", "https://tw02-drive.example.com"},
		{"http://192.168.1.10:8081", "http://192.168.1.10:8081"},
		{"http://localhost:8081/", "http://localhost:8081"},
	}
	for _, tc := range validCases {
		got, err := validateNodePublicURL(tc.in, true)
		if err != nil {
			t.Fatalf("預期合法網址 %q 通過驗證，卻失敗: %v", tc.in, err)
		}
		if got != tc.want {
			t.Fatalf("正規化結果不符: got %q, want %q", got, tc.want)
		}
	}

	invalidCases := []string{
		"",
		"192.168.0.1",
		"ftp://node.example.com",
		"https://node.example.com?foo=bar",
		"https://node.example.com#frag",
		"https://node.example.com/with space",
	}
	for _, in := range invalidCases {
		if _, err := validateNodePublicURL(in, true); err == nil {
			t.Fatalf("預期無效網址 %q 被攔截，卻意外通過", in)
		}
	}
}

func TestBuildNodeBootstrapDynamicFromConfigAndParseable(t *testing.T) {
	cfg := config.Default()
	cfg.App.Mode = config.ModePanel
	cfg.App.PublicURL = "https://drive.example.com"
	cfg.Transfer.Mode = config.TransferModeCloudflare

	srv := &Server{cfg: cfg}
	node := &domain.Node{
		ID:                   "node-tw-02",
		Name:                 "TW-02",
		Region:               "Taiwan",
		PublicURL:            "http://192.168.1.25:8085",
		TransferMode:         "inherit",
		StorageReservedBytes: 12 * bytesPerGiB,
	}
	req := httptest.NewRequest("POST", "http://localhost:8080/api/v1/admin/nodes", nil)

	snap := srv.buildNodeBootstrap(req, node, "enroll-token-123456")
	if snap.PanelURL != "https://drive.example.com" {
		t.Fatalf("預期讀取設定檔 public_url，got %q", snap.PanelURL)
	}
	if snap.PanelURLSource != "config" || snap.PanelURLIsLocal {
		t.Fatalf("預期來源為 config 且非本機，got source=%q isLocal=%v", snap.PanelURLSource, snap.PanelURLIsLocal)
	}
	if snap.NodePort != 8085 {
		t.Fatalf("預期依對外傳輸 URL 推斷 port=8085，got %d", snap.NodePort)
	}
	if !snap.ViaCloudflare {
		t.Fatalf("預期在 cloudflare 傳輸模式下自動啟用 panel_via_cloudflare=true")
	}

	// 驗證產生的 YAML 確實可被 config.Load 直接載入與通過 Validate()
	tmpPath := filepath.Join(t.TempDir(), "node.yaml")
	if err := os.WriteFile(tmpPath, []byte(snap.YAML), 0o600); err != nil {
		t.Fatalf("寫入暫存 YAML 失敗: %v", err)
	}
	loaded, err := config.Load(tmpPath, config.ModeNode)
	if err != nil {
		t.Fatalf("產生的 node.yaml 無法直接載入運行: %v\nYAML:\n%s", err, snap.YAML)
	}
	if loaded.App.Port != 8085 {
		t.Fatalf("loaded.App.Port = %d, want 8085", loaded.App.Port)
	}
	if loaded.Node.PanelURL != "https://drive.example.com" {
		t.Fatalf("loaded.Node.PanelURL = %q, want https://drive.example.com", loaded.Node.PanelURL)
	}
	if loaded.Node.EnrollmentToken != "enroll-token-123456" {
		t.Fatalf("loaded.Node.EnrollmentToken = %q", loaded.Node.EnrollmentToken)
	}
	if loaded.Node.StorageReservedGB != 12 {
		t.Fatalf("loaded.Node.StorageReservedGB = %d, want 12", loaded.Node.StorageReservedGB)
	}
	if !loaded.Node.PanelViaCloudflare {
		t.Fatalf("loaded.Node.PanelViaCloudflare = false, want true")
	}
}

func TestResolvePanelPublicURLFallbackToForwardedRequest(t *testing.T) {
	cfg := config.Default() // App.PublicURL 預設為 http://localhost:8080
	srv := &Server{cfg: cfg}

	req := httptest.NewRequest("POST", "http://localhost:8080/api/v1/admin/nodes", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	req.Header.Set("X-Forwarded-Host", "cloud.my-domain.com")

	gotURL, source, isLocal := srv.resolvePanelPublicURL(req)
	if gotURL != "https://cloud.my-domain.com" || source != "request" || isLocal {
		t.Fatalf("預期自動推斷反代網址，got url=%q source=%q isLocal=%v", gotURL, source, isLocal)
	}
}

func TestResolveConfigPathAutoDetection(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	tmpDir := t.TempDir()
	if err := os.Chdir(tmpDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	if err := os.WriteFile(filepath.Join(tmpDir, "config.panel.yaml"), []byte("app:\n  public_url: https://drive.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := config.ResolveConfigPath("", config.ModePanel)
	if got != "config.panel.yaml" {
		t.Fatalf("預期自動偵測 config.panel.yaml，got %q", got)
	}
	explicit := config.ResolveConfigPath("custom.yaml", config.ModePanel)
	if explicit != "custom.yaml" {
		t.Fatalf("明確傳入 -config 不應被覆寫，got %q", explicit)
	}
}

func TestStoreDeleteNodeSafetyChecks(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "panel.db")
	store, err := panelsqlite.Open(ctx, dbPath, 5000)
	if err != nil {
		t.Fatalf("開啟 SQLite 失敗: %v", err)
	}
	defer store.Close()

	now := time.Now().UTC()
	localNode := &domain.Node{
		ID: "node-local", Name: "local", Region: "Default", IsLocal: true,
		Status: domain.NodeStatusOnline, StorageLimitBytes: 10 * bytesPerGiB,
		CreatedAt: now, UpdatedAt: now,
	}
	extNode := &domain.Node{
		ID: "node-ext", Name: "TW-02", Region: "Taiwan", IsLocal: false,
		PublicURL: "https://tw02.example.com", Status: domain.NodeStatusPending,
		StorageLimitBytes: 100 * bytesPerGiB, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateNode(ctx, localNode); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateNode(ctx, extNode); err != nil {
		t.Fatal(err)
	}

	// 1. 禁止刪除內建節點
	if err := store.DeleteNode(ctx, localNode.ID); err == nil || !strings.Contains(err.Error(), "內建") {
		t.Fatalf("預期禁止刪除內建節點，got err=%v", err)
	}

	// 2. 可安全刪除無硬碟的外部節點
	if err := store.DeleteNode(ctx, extNode.ID); err != nil {
		t.Fatalf("預期成功刪除外部節點，卻失敗: %v", err)
	}
	if _, err := store.GetNodeByID(ctx, extNode.ID); err == nil {
		t.Fatalf("刪除後不應再查到外部節點")
	}
}
