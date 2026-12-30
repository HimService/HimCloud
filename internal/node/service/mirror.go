package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/shared/protocol"
)

// The bearer ticket is stored on the source node, never returned to the browser.
func sendMirror(ctx context.Context, endpoint, path string, index int, offset, size int64, digest string) error {
	method := "POST"
	var body io.Reader
	if index >= 0 {
		method = "PUT"
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		body = io.NewSectionReader(f, offset, size)
	}
	req, e := http.NewRequestWithContext(ctx, method, endpoint, body)
	if e != nil || req.URL.Scheme != "https" || req.URL.Host == "" || req.URL.User != nil {
		return errors.New("invalid standby endpoint")
	}
	req.Header.Set("X-Chunk-Index", strconv.Itoa(index))
	req.Header.Set("X-Content-SHA256", digest)
	req.ContentLength = size
	resp, e := vaultHTTP.Do(req)
	if e != nil {
		return errors.New("standby connection failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 204 || resp.Header.Get("X-Verified-SHA256") != digest {
		return errors.New("standby verification failed")
	}
	return nil
}
func (s *Service) serveMirror(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	signer, id := s.signer, s.nodeID
	s.mu.RUnlock()
	if signer == nil {
		http.Error(w, "unavailable", 503)
		return
	}
	c, e := signer.Verify(r.URL.Query().Get("token"), id, "vault.mirror")
	if e != nil || c.UploadID == "" || c.UserID == "" || c.MaxBytes < 0 {
		http.Error(w, "denied", 403)
		return
	}
	digest := r.Header.Get("X-Content-SHA256")
	if _, e = hex.DecodeString(digest); e != nil || len(digest) != 64 {
		http.Error(w, "invalid digest", 400)
		return
	}
	encrypted := c.VersionID == "encrypted"
	key := os.Getenv("MYCLOUD_VAULT_KEY")
	if encrypted && len(key) < 32 {
		http.Error(w, "missing key", 503)
		return
	}
	mode := "plain"
	if encrypted {
		mode = "encrypted"
	}
	mode = filepath.Join(mode, fmt.Sprintf("%x", sha256.Sum256([]byte(c.UserID))))
	upload := fmt.Sprintf("%x", sha256.Sum256([]byte(c.UploadID)))
	base, e := vaultRoot(s.storage.RootPath(), c.FileID, upload, mode)
	if e != nil {
		http.Error(w, "pool unavailable", 503)
		return
	}
	stage := filepath.Join(base, "protection", mode, "incoming", fmt.Sprint(c.ExpiresAt), upload)
	crypt := storage.NewAtRestEncryptor(key, encrypted)
	if r.Method == "PUT" {
		index, e := strconv.ParseInt(r.Header.Get("X-Chunk-Index"), 10, 64)
		if e != nil || index < 0 || index > max(0, c.MaxBytes-1)/vaultChunk {
			http.Error(w, "invalid index", 400)
			return
		}
		off := index * vaultChunk
		size := min(c.MaxBytes-off, vaultChunk)
		data, e := io.ReadAll(io.LimitReader(r.Body, size+1))
		if e != nil || int64(len(data)) != size || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
			http.Error(w, "invalid chunk", 422)
			return
		}
		s.vaultMu.Lock()
		defer s.vaultMu.Unlock()
		if os.MkdirAll(stage, 0700) != nil || writeVaultChunk(filepath.Join(stage, fmt.Sprintf("%016x", off)), data, crypt) != nil {
			http.Error(w, "write failed", 507)
			return
		}
	} else {
		s.vaultMu.Lock()
		defer s.vaultMu.Unlock()
		req := protocol.VaultRequest{Pool: c.FileID, Source: c.UserID, Encrypted: encrypted, Digest: digest, Size: c.MaxBytes, VerifyOnly: true}
		if e = s.commitMirror(r.Context(), stage, mode, base, req, crypt); e != nil {
			http.Error(w, "commit failed", 409)
			return
		}
	}
	w.Header().Set("X-Verified-SHA256", digest)
	w.WriteHeader(204)
}
func (s *Service) commitMirror(ctx context.Context, stage, mode, base string, r protocol.VaultRequest, crypt *storage.AtRestEncryptor) error {
	existing, e := vaultRoot(s.storage.RootPath(), r.Pool, r.Digest, mode)
	if e != nil {
		return e
	}
	target := filepath.Join(existing, "protection", mode, r.Digest[:2], r.Digest)
	if _, e = os.Stat(target); e == nil {
		if _, e = vaultTransfer(ctx, s.storage.RootPath(), r, nil); e != nil {
			return e
		}
		for off := int64(0); off < max(1, r.Size); off += vaultChunk {
			_ = os.Remove(filepath.Join(stage, fmt.Sprintf("%016x", off)))
		}
		_ = os.Remove(stage)
		return nil
	}
	sum := sha256.New()
	for off := int64(0); off < max(1, r.Size); off += vaultChunk {
		if e = ctx.Err(); e != nil {
			return e
		}
		data, e := os.ReadFile(filepath.Join(stage, fmt.Sprintf("%016x", off)))
		if e != nil {
			return e
		}
		expected := min(vaultChunk, r.Size-off)
		if r.Encrypted {
			if !bytes.HasPrefix(data, []byte("MYC2")) {
				return errors.New("expected encrypted staging data")
			}
			n, e := crypt.DecryptStream(sum, bytes.NewReader(data))
			if e != nil || n != expected {
				return errors.New("staged chunk invalid")
			}
		} else {
			if int64(len(data)) != expected {
				return errors.New("staged chunk invalid")
			}
			sum.Write(data)
		}
	}
	if hex.EncodeToString(sum.Sum(nil)) != r.Digest {
		return errors.New("mirror digest mismatch")
	}
	target = filepath.Join(base, "protection", mode, r.Digest[:2], r.Digest)
	if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
		return e
	}
	return os.Rename(stage, target)
}
