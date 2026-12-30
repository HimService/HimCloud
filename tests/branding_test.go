package tests

import (
	nodedb "github.com/mycloud/mycloud/internal/node/db"
	nodesvc "github.com/mycloud/mycloud/internal/node/service"
	"github.com/mycloud/mycloud/internal/node/storage"

	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/events"
	httpapi "github.com/mycloud/mycloud/internal/panel/http"
	"github.com/mycloud/mycloud/internal/panel/nodes"
	panelsqlite "github.com/mycloud/mycloud/internal/panel/repository/sqlite"
	"github.com/mycloud/mycloud/internal/shared/config"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/security"
)

func TestBranding(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tmpDir := t.TempDir()
	logger := logging.New("error", "text")

	cfg := config.Default()
	cfg.Database.PanelDBPath = filepath.Join(tmpDir, "panel.db")
	cfg.Security.SigningSecret = "0123456789abcdef0123456789abcdef"

	panelStore, err := panelsqlite.Open(ctx, cfg.Database.PanelDBPath, 5000)
	if err != nil {
		t.Fatalf("開啟 Panel DB 失敗: %v", err)
	}
	defer panelStore.Close()

	signer, _ := security.NewTokenSigner(cfg.Security.SigningSecret)
	broker := events.NewBroker()
	authSvc := auth.NewService(panelStore, cfg)
	nodeMgr := nodes.NewManager(panelStore, broker, cfg.Security.SigningSecret, logger)

	localNodeDB, err := nodedb.Open(ctx, filepath.Join(tmpDir, "node.db"), 5000)
	if err != nil {
		t.Fatalf("開啟 Node DB 失敗: %v", err)
	}
	defer localNodeDB.Close()
	localStorage, err := storage.NewManager(filepath.Join(tmpDir, "storage"), 50, 1)
	if err != nil {
		t.Fatalf("建立儲存失敗: %v", err)
	}
	localSvc := nodesvc.New("", "Local-TW", "TW", localNodeDB, localStorage, logger)
	localNode, err := nodeMgr.RegisterLocalNode(ctx, "Local-TW", "TW", "", 50, localSvc)
	if err != nil {
		t.Fatalf("註冊內建節點失敗: %v", err)
	}
	localSvc.SetNodeID(localNode.ID)
	localSvc.SetSigner(signer.ForNode(localNode.ID))

	srv := httpapi.NewServer(cfg, panelStore, authSvc, nodeMgr, broker, signer, nil, nil, nil, logger)
	router := srv.Router()
	call := func(method, path, body string, session *httptest.ResponseRecorder, want int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost/api/v1/"+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if session != nil {
			for _, cookie := range session.Result().Cookies() {
				req.AddCookie(cookie)
			}
			var info struct {
				Token string `json:"csrf_token"`
			}
			json.Unmarshal(session.Body.Bytes(), &info)
			req.Header.Set(auth.CSRFHeaderName, info.Token)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w
	}
	admin := call(http.MethodPost, "setup/initialize", `{"site_name":"Original","username":"admin","email":"admin@example.com","password":"StrongPass123!"}`, nil, 201)
	check := func(name string) {
		res := call("GET", "branding", "", nil, 200)
		var b struct{ Name string }
		if json.Unmarshal(res.Body.Bytes(), &b) != nil || b.Name != name {
			t.Fatal(res.Body.String())
		}
	}
	check("Original")
	data := `{"name":"新站台","color":"#047857","theme":"dark"}`
	call("PUT", "admin/branding", data, nil, 401)
	call("POST", "admin/users", `{"username":"bob","email":"bob@example.com","password":"BobStrongPass123!","role":"user","storage_limit_gb":5}`, admin, 201)
	user := call("POST", "auth/login", `{"identifier":"bob","password":"BobStrongPass123!"}`, nil, 200)
	call("PUT", "admin/branding", data, user, 403)
	call("PUT", "admin/branding", data, admin, 200)
	call("PUT", "admin/branding", `{"name":"bad","color":"#047857","theme":"dark","logo":"data:image/png;base64,YWJj"}`, admin, 400)
	check("新站台")
	call("PUT", "me/preferences", `{"nickname":"user-only"}`, user, 200)
	if !bytes.Contains(call("GET", "me/preferences", "", user, 200).Body.Bytes(), []byte("user-only")) || bytes.Contains(call("GET", "me/preferences", "", admin, 200).Body.Bytes(), []byte("user-only")) {
		t.Fatal("preference isolation")
	}
	call("GET", "me/catalog", "", nil, 401)
	call("GET", "me/catalog", "", user, 200)
	var sessions struct {
		Current string
		Devices []map[string]any
	}
	res := call("GET", "me/devices", "", user, 200)
	if json.Unmarshal(res.Body.Bytes(), &sessions) != nil || sessions.Current == "" || len(sessions.Devices) != 1 || bytes.Contains(res.Body.Bytes(), []byte("token")) {
		t.Fatal(res.Body.String())
	}
	call("DELETE", "me/devices/"+sessions.Current, "", user, 400)
	call("DELETE", "me/devices/"+sessions.Current, "", admin, 200)
	call("GET", "me/devices", "", user, 200)
	other := call("POST", "auth/login", `{"identifier":"bob","password":"BobStrongPass123!"}`, nil, 200)
	call("DELETE", "me/devices/"+sessions.Current, "", other, 200)
	call("GET", "me/devices", "", user, 401)
	keep := call("POST", "auth/login", `{"identifier":"bob","password":"BobStrongPass123!"}`, nil, 200)
	call("PUT", "me/account", `{"email":"bob2@example.com","password":"BobStrongPass123!","newPassword":"NewPasswordStrong123!"}`, other, 200)
	call("GET", "me/devices", "", keep, 401)
	keep = call("POST", "auth/login", `{"identifier":"bob","password":"NewPasswordStrong123!"}`, nil, 200)
	call("GET", "me/devices", "", keep, 200)
	call("DELETE", "me/devices/others", "", other, 200)
	call("GET", "me/devices", "", keep, 401)
	call("GET", "me/devices", "", other, 200)
	call("GET", "me/devices", "", admin, 200)
	call("POST", "auth/login", `{"identifier":"bob2@example.com","password":"NewPasswordStrong123!"}`, nil, 200)
}
