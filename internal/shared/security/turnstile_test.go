package security

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCloudflareTurnstileVerifier(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if r.FormValue("secret") == "sec-ok" && r.FormValue("response") == "tok-valid" {
			_, _ = w.Write([]byte(`{"success":true,"hostname":"cloud.example.com"}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
	}))
	defer srv.Close()

	v := NewTurnstileVerifier(srv.URL, srv.Client())
	if err := v.Verify(context.Background(), "sec-ok", "tok-valid", "203.0.113.1"); err != nil {
		t.Fatalf("預期驗證通過，實際錯誤: %v", err)
	}
	if err := v.Verify(context.Background(), "sec-ok", "tok-bad", "203.0.113.1"); err == nil {
		t.Fatalf("預期無效權杖回傳錯誤")
	}
	if err := v.Verify(context.Background(), "sec-ok", "", "203.0.113.1"); err == nil {
		t.Fatalf("預期空權杖回傳錯誤")
	}
}
