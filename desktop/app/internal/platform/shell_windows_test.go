//go:build windows

package platform

import "testing"

func TestToWebDAVUNC(t *testing.T) {
	cases := []struct {
		url       string
		wantUNC   string
		wantHTTPS bool
	}{
		{
			url:       "http://127.0.0.1:8080/webdav/drv-1/",
			wantUNC:   `\\127.0.0.1@8080\DavWWWRoot\webdav\drv-1`,
			wantHTTPS: false,
		},
		{
			url:       "https://drive.example.com/webdav/drv-2/",
			wantUNC:   `\\drive.example.com@SSL\DavWWWRoot\webdav\drv-2`,
			wantHTTPS: true,
		},
		{
			url:       "https://drive.example.com:8443/webdav/drv-3",
			wantUNC:   `\\drive.example.com@SSL@8443\DavWWWRoot\webdav\drv-3`,
			wantHTTPS: true,
		},
	}

	for _, tc := range cases {
		got, isHTTPS, err := toWebDAVUNC(tc.url)
		if err != nil {
			t.Fatalf("轉換失敗 %q: %v", tc.url, err)
		}
		if got != tc.wantUNC || isHTTPS != tc.wantHTTPS {
			t.Fatalf("輸入 %q：預期 (%q, %v)，實際 (%q, %v)", tc.url, tc.wantUNC, tc.wantHTTPS, got, isHTTPS)
		}
	}
}
