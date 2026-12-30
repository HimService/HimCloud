package service

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	nodedb "github.com/mycloud/mycloud/internal/node/db"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/shared/logging"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"github.com/mycloud/mycloud/internal/shared/security"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type vaultTransport func(*http.Request) (*http.Response, error)

func (f vaultTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestVaultResumeAndVerify(t *testing.T) {
	t.Setenv("MYCLOUD_VAULT_KEY", strings.Repeat("x", 32))
	root := t.TempDir()
	extra := t.TempDir()
	t.Setenv("MYCLOUD_VAULT_PATHS", extra)
	b := bytes.Repeat([]byte("a"), int(vaultChunk)+19)
	calls := 0
	client := &http.Client{Transport: vaultTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if calls == 2 {
			return nil, errors.New("network unavailable")
		}
		var a, z int
		if _, e := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &a, &z); e != nil {
			t.Fatal(e)
		}
		return &http.Response{StatusCode: 206, Header: http.Header{"Content-Range": {fmt.Sprintf("bytes %d-%d/%d", a, z, len(b))}}, Body: io.NopCloser(bytes.NewReader(b[a : z+1]))}, nil
	})}
	req := protocol.VaultRequest{Pool: "1", URL: "https://node.local/object", Size: int64(len(b)), Digest: fmt.Sprintf("%x", sha256.Sum256(b)), Encrypted: true}
	run := func() (int64, error) { return vaultTransfer(t.Context(), root, req, client) }
	if n, e := run(); e == nil || n != vaultChunk {
		t.Fatal(n, e)
	}
	if n, e := run(); e != nil || n != 19 || calls != 3 {
		t.Fatal(n, e, calls)
	}
	req.VerifyOnly = true
	req.RestoreTest = true
	if n, e := run(); e != nil || n != 0 || calls != 3 {
		t.Fatal(n, e, calls)
	}
	var restored bytes.Buffer
	if _, e := vaultStream(t.Context(), root, req, nil, &restored); e != nil || !bytes.Equal(b, restored.Bytes()) {
		t.Fatal("restore", e)
	}
	path := filepath.Join(extra, "protection", "encrypted", req.Digest[:2], req.Digest, "0000000000000000")
	chunk, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	chunk[len(chunk)-1] ^= 1
	if e = os.WriteFile(path, chunk, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = run(); e == nil {
		t.Fatal("corruption accepted")
	}
	chunk[len(chunk)-1] ^= 1
	if e = os.WriteFile(path, chunk, 0600); e != nil {
		t.Fatal(e)
	}
	t.Setenv("MYCLOUD_VAULT_KEY", strings.Repeat("y", 32))
	if _, e := run(); e == nil {
		t.Fatal("wrong key accepted")
	}
}
func TestVaultSignedNodeRoundTrip(t *testing.T) {
	ctx := t.Context()
	secret := strings.Repeat("m", 32)
	t.Setenv("MYCLOUD_VAULT_KEY", strings.Repeat("k", 32))
	t.Setenv("MYCLOUD_VAULT_PATHS", "")
	makeSvc := func(id string) *Service {
		root := t.TempDir()
		db, e := nodedb.Open(ctx, filepath.Join(root, "node.db"), 3000)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { db.Close() })
		st, e := storage.NewManager(filepath.Join(root, "data"), 10, 1)
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(st.Close)
		svc := New(id, id, "tw", db, st, logging.New("error", "text"))
		signer, e := security.NewNodeTokenSigner(security.DeriveNodeSecret(secret, id))
		if e != nil {
			t.Fatal(e)
		}
		svc.SetSigner(signer)
		return svc
	}
	a, b := makeSvc("a"), makeSvc("b")
	signer, e := security.NewTokenSigner(secret)
	if e != nil {
		t.Fatal(e)
	}
	body := bytes.Repeat([]byte("mycloud"), 10000)
	id, digest, e := a.SaveInlineObject(ctx, "drive", body)
	if e != nil {
		t.Fatal(e)
	}
	token, e := signer.Sign(security.TransferClaims{Scope: security.ScopeDownload, NodeID: "a", DriveID: "drive", FileID: id}, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	client := &http.Client{Transport: vaultTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		a.Router().ServeHTTP(w, r)
		return w.Result(), nil
	})}
	req := protocol.VaultRequest{Source: "a", URL: "https://a/files/" + id + "/content?token=" + token, Size: int64(len(body)), Digest: digest, Encrypted: true}
	if _, e = vaultTransfer(ctx, b.storage.RootPath(), req, client); e != nil {
		t.Fatal(e)
	}
	restore, e := signer.Sign(security.TransferClaims{Scope: "vault.restore", NodeID: "b", DriveID: "drive", UserID: "a", VersionID: "encrypted", MaxBytes: req.Size, FileID: digest}, time.Minute)
	if e != nil {
		t.Fatal(e)
	}
	for _, ticket := range []string{"", token, restore} {
		w := httptest.NewRecorder()
		b.Router().ServeHTTP(w, httptest.NewRequest("GET", "/protection/content?token="+ticket, nil))
		if ticket == restore {
			if w.Code != 200 || !bytes.Equal(body, w.Body.Bytes()) {
				t.Fatal("invalid restored data", w.Code)
			}
		} else if w.Code != 403 {
			t.Fatal("wrong scope accepted")
		}
	}
	// A promoted node must be able to serve the original object ID from normal storage.
	server := httptest.NewServer(b.Router())
	defer server.Close()
	if err := b.PullObject(ctx, protocol.PullObjectRequest{ObjectID: id, DriveID: "drive", ExpectedSHA256: digest, SourceURL: server.URL + "/protection/content?token=" + restore}); err != nil {
		t.Fatal(err)
	}
	if err := b.VerifyObject(ctx, id); err != nil {
		t.Fatal(err)
	}
	testMirrorUpload(t, a, b, signer)
	req.VerifyOnly = true
	req.Prune = true
	if _, e = b.Vault(ctx, req); e != nil {
		t.Fatal(e)
	}
	req.Prune = false
	if _, e = b.Vault(ctx, req); e == nil {
		t.Fatal("pruned object still present")
	}
}
func testMirrorUpload(t *testing.T, a, b *Service, signer *security.TokenSigner) {
	t.Helper()
	offline := true
	old := vaultHTTP
	defer func() { vaultHTTP = old }()
	vaultHTTP = &http.Client{Transport: vaultTransport(func(r *http.Request) (*http.Response, error) {
		if offline {
			return nil, errors.New("simulated outage")
		}
		w := httptest.NewRecorder()
		b.Router().ServeHTTP(w, r)
		return w.Result(), nil
	})}
	data := bytes.Repeat([]byte("z"), int(vaultChunk)+13)
	upload := "mirror-test"
	ticket, e := signer.Sign(security.TransferClaims{Scope: "vault.mirror", UserID: "a", NodeID: "b", UploadID: upload, DriveID: "drive", VersionID: "encrypted", MaxBytes: int64(len(data))}, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	e = a.CreateUpload(t.Context(), protocol.UploadRequest{UploadID: upload, DriveID: "drive", FileName: "test.bin", TotalBytes: int64(len(data)), ChunkSize: vaultChunk, MirrorURL: "https://b/protection/mirror?token=" + ticket})
	if e != nil {
		t.Fatal(e)
	}
	tok, e := signer.Sign(security.TransferClaims{Scope: security.ScopeUpload, UserID: "u", NodeID: "a", UploadID: upload, DriveID: "drive", MaxBytes: int64(len(data))}, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	push := func(i int, d []byte, want int) {
		req := httptest.NewRequest("PUT", fmt.Sprintf("/uploads/%s/chunks/%d", upload, i), bytes.NewReader(d))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("X-Chunk-SHA256", fmt.Sprintf("%x", sha256.Sum256(d)))
		w := httptest.NewRecorder()
		a.Router().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	push(0, data[:vaultChunk], 503)
	chunks, e := a.store.ListChunks(t.Context(), upload)
	if e != nil || len(chunks) > 0 {
		t.Fatal("unconfirmed chunk recorded")
	}
	offline = false
	push(1, data[vaultChunk:], 200)
	push(0, data[:vaultChunk], 200)
	a.runBackgroundVerify(upload)
	u, e := a.store.GetUpload(t.Context(), upload)
	if e != nil || u.Status != "completed" {
		t.Fatal("strict upload failed", e)
	}
	req := protocol.VaultRequest{Source: "a", Digest: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data)), VerifyOnly: true, Encrypted: true}
	if _, e = b.Vault(t.Context(), req); e != nil {
		t.Fatal(e)
	}
}
