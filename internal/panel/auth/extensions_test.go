package auth_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/auth"
	"github.com/mycloud/mycloud/internal/panel/features"
)

func TestOIDCDiscoveryAndAuthorizeURL(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			_ = json.NewEncoder(w).Encode(auth.OIDCDiscovery{
				Issuer:                srv.URL,
				AuthorizationEndpoint: srv.URL + "/authorize",
				TokenEndpoint:         srv.URL + "/token",
				UserinfoEndpoint:      srv.URL + "/userinfo",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	mgr := auth.NewOIDCManager()
	cfg := features.AuthExtensionSettings{
		OIDCEnabled:   true,
		OIDCIssuerURL: srv.URL,
		OIDCClientID:  "client-123",
	}
	authURL, err := mgr.BuildAuthorizeURL(context.Background(), cfg, "https://drive.test/api/v1/auth/oidc/callback")
	if err != nil {
		t.Fatalf("建立 OIDC 授權網址失敗: %v", err)
	}
	if !strings.Contains(authURL, "code_challenge_method=S256") || !strings.Contains(authURL, "client_id=client-123") {
		t.Fatalf("OIDC 授權網址缺少 PKCE 參數: %s", authURL)
	}
}

func TestPasskeyChallengeOneTimeConsume(t *testing.T) {
	store := auth.NewPasskeyChallengeStore(2 * time.Minute)
	ch, err := store.Issue("u-1", "register")
	if err != nil || ch == "" {
		t.Fatalf("簽發 Passkey Challenge 失敗: %v", err)
	}
	if err := store.Consume(ch, "u-1", "register"); err != nil {
		t.Fatalf("首次消耗合法 Challenge 不應失敗: %v", err)
	}
	if err := store.Consume(ch, "u-1", "register"); err == nil {
		t.Fatal("已消耗的 Challenge 不可重複使用（防重放攻擊）")
	}
}
