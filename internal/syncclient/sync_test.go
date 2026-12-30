package syncclient

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (f mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestDesktopSync(t *testing.T) {
	dir := t.TempDir()
	if e := os.WriteFile(filepath.Join(dir, "local.txt"), []byte("local"), 0600); e != nil {
		t.Fatal(e)
	}
	remote := "cloud.txt"
	content := "cloud"
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	client, e := New(Config{PanelURL: "https://example.test", APIKey: "mc_test", DriveID: "d", SyncDir: dir, HTTPClient: &http.Client{Transport: mockTransport(func(r *http.Request) (*http.Response, error) {
		code := 200
		body := "{}"
		switch r.URL.Path {
		case "/api/v1/drives/d/files":
			body = fmt.Sprintf(`{"files":[{"id":"c","name":%q,"sha256":%q,"size_bytes":5}]}`, remote, hash)
		case "/api/v1/files/c/download-ticket":
			body = `{"url":"/node/content"}`
		case "/node/content":
			body = content
		case "/api/v1/uploads":
			code = 201
			body = `{"upload":{"id":"u","total_chunks":1,"chunk_size":10},"node_base_url":"/node","upload_token":"ticket"}`
		case "/node/uploads/u/chunks/0":
			b, _ := io.ReadAll(r.Body)
			if string(b) != "local" || r.Header.Get("Authorization") != "Bearer ticket" {
				t.Fatal("chunk")
			}
		case "/node/uploads/u/complete":
			code = 202
		case "/api/v1/uploads/u":
			body = `{"upload":{"status":"completed","file_id":"f"}}`
		default:
			t.Fatal(r.URL.Path)
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}})
	if e != nil {
		t.Fatal(e)
	}
	s, e := client.SyncOnce(context.Background())
	if e != nil || s.Uploaded != 1 || s.Downloaded != 1 {
		t.Fatal(s, e)
	}
	if b, e := os.ReadFile(filepath.Join(dir, remote)); e != nil || string(b) != "cloud" {
		t.Fatal(e)
	}
	remote = "../escape"
	if _, e := client.SyncOnce(context.Background()); e == nil {
		t.Fatal("unsafe path")
	}
	if e := os.Remove(filepath.Join(dir, "cloud.txt")); e != nil {
		t.Fatal(e)
	}
	remote = "bad.txt"
	content = "wrong"
	if _, e := client.SyncOnce(context.Background()); e == nil {
		t.Fatal("bad checksum")
	}
	client.cfg.DriveID = "different"
	if _, e := client.SyncOnce(context.Background()); e == nil {
		t.Fatal("wrong drive")
	}
}
