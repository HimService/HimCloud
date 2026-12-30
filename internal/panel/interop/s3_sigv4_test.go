package interop

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSigV4ParseAndVerify(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "https://s3.example.com/s3/drv-1?list-type=2&prefix=docs/", nil)
	req.Host = "s3.example.com"
	req.Header.Set("X-Amz-Date", "20261229T080000Z")
	req.Header.Set("X-Amz-Content-Sha256", "UNSIGNED-PAYLOAD")

	p := &SigV4Params{
		AccessKey:     "mc_access_test",
		Date:          "20261229",
		Region:        "auto",
		Service:       "s3",
		SignedHeaders: []string{"host", "x-amz-content-sha256", "x-amz-date"},
	}
	sig := ComputeSigV4Signature(req, "super-secret-key", p)
	header := "AWS4-HMAC-SHA256 Credential=mc_access_test/20261229/auto/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=" + sig
	parsed, err := ParseSigV4Header(header)
	if err != nil {
		t.Fatalf("解析 SigV4 標頭失敗: %v", err)
	}
	if !VerifySigV4Request(req, "super-secret-key", parsed) {
		t.Fatal("正確密鑰應通過 SigV4 簽章驗證")
	}
	if VerifySigV4Request(req, "wrong-secret", parsed) {
		t.Fatal("錯誤密鑰不應通過 SigV4 簽章驗證")
	}
}
