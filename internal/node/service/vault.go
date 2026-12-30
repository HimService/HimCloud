package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/mycloud/mycloud/internal/node/storage"
	"github.com/mycloud/mycloud/internal/shared/protocol"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const vaultChunk int64 = 4 << 20

var vaultHTTP = &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s *Service) Vault(ctx context.Context, r protocol.VaultRequest) (int64, error) {
	s.vaultMu.Lock()
	defer s.vaultMu.Unlock()
	return vaultTransfer(ctx, s.storage.RootPath(), r, vaultHTTP)
}
func vaultTransfer(ctx context.Context, root string, r protocol.VaultRequest, client *http.Client) (int64, error) {
	return vaultStream(ctx, root, r, client, nil)
}
func vaultStream(ctx context.Context, root string, r protocol.VaultRequest, client *http.Client, out io.Writer) (int64, error) {
	if _, e := hex.DecodeString(r.Digest); e != nil || len(r.Digest) != 64 || r.Size < 0 || r.Mbps < 0 {
		return 0, errors.New("invalid vault object")
	}
	secret := os.Getenv("MYCLOUD_VAULT_KEY")
	mode := "plain"
	if r.Encrypted {
		if len(secret) < 32 {
			return 0, errors.New("MYCLOUD_VAULT_KEY must contain at least 32 bytes")
		}
		mode = "encrypted"
	}
	if r.Source != "" {
		mode = filepath.Join(mode, fmt.Sprintf("%x", sha256.Sum256([]byte(r.Source))))
	}
	crypt := storage.NewAtRestEncryptor(secret, r.Encrypted)
	base, e := vaultRoot(root, r.Pool, r.Digest, mode)
	if e != nil {
		return 0, e
	}
	dir := filepath.Join(base, "protection", mode, r.Digest[:2], r.Digest)
	if r.Prune {
		if r.Source == "" || !r.VerifyOnly {
			return 0, errors.New("missing protection namespace")
		}
		entries, e := os.ReadDir(dir)
		if os.IsNotExist(e) {
			return 0, nil
		}
		if e != nil {
			return 0, e
		}
		for _, item := range entries {
			if len(item.Name()) != 16 || !item.Type().IsRegular() {
				continue
			}
			if _, e := strconv.ParseUint(item.Name(), 16, 64); e != nil {
				continue
			}
			if e = os.Remove(filepath.Join(dir, item.Name())); e != nil {
				return 0, e
			}
		}
		return 0, nil
	}
	if !r.VerifyOnly {
		if e := os.MkdirAll(dir, 0700); e != nil {
			return 0, e
		}
	}
	sum := sha256.New()
	var total int64
	var dst io.Writer = sum
	if out != nil {
		dst = io.MultiWriter(sum, out)
	}
	if r.RestoreTest {
		tmp, e := os.CreateTemp(root, "restore-test-*")
		if e != nil {
			return 0, e
		}
		defer os.Remove(tmp.Name())
		defer tmp.Close()
		dst = io.MultiWriter(dst, tmp)
	}
	start := time.Now()
	for off := int64(0); off < r.Size; {
		if e := ctx.Err(); e != nil {
			return total, e
		}
		size := min(vaultChunk, r.Size-off)
		path := filepath.Join(dir, fmt.Sprintf("%016x", off))
		b, e := os.ReadFile(path)
		var data bytes.Buffer
		if e == nil {
			if r.Encrypted {
				if !bytes.HasPrefix(b, []byte("MYC2")) {
					return total, errors.New("vault encryption header missing")
				}
				if _, e = crypt.DecryptStream(&data, bytes.NewReader(b)); e != nil {
					return total, e
				}
			} else {
				data.Write(b)
			}
		} else if os.IsNotExist(e) && !r.VerifyOnly {
			req, e := http.NewRequestWithContext(ctx, "GET", r.URL, nil)
			if e != nil || req.URL.Scheme != "https" || req.URL.Host == "" || req.URL.User != nil {
				return total, errors.New("HTTPS source required")
			}
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+size-1))
			req.Header.Set("Accept-Encoding", "identity")
			resp, e := client.Do(req)
			if e != nil {
				return total, errors.New("source unreachable")
			}
			if resp.StatusCode != 206 || resp.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", off, off+size-1, r.Size) {
				resp.Body.Close()
				return total, fmt.Errorf("invalid source range (HTTP %d)", resp.StatusCode)
			}
			n, e := io.Copy(&data, io.LimitReader(resp.Body, size+1))
			resp.Body.Close()
			if e != nil || n != size {
				return total, errors.New("incomplete source chunk")
			}
			total += n
			if r.Mbps > 0 {
				delay := time.Duration(float64(total)*8000/float64(r.Mbps)) - time.Since(start)
				if delay > 0 {
					select {
					case <-ctx.Done():
						return total, ctx.Err()
					case <-time.After(delay):
					}
				}
			}
			if e = writeVaultChunk(path, data.Bytes(), crypt); e != nil {
				return total, e
			}
		} else {
			return total, errors.New("vault chunk missing or unreadable")
		}
		if int64(data.Len()) != size {
			return total, errors.New("vault chunk size mismatch")
		}
		if _, e = dst.Write(data.Bytes()); e != nil {
			return total, e
		}
		off += size
	}
	if !strings.EqualFold(hex.EncodeToString(sum.Sum(nil)), r.Digest) {
		return total, errors.New("vault SHA-256 mismatch")
	}
	return total, nil
}
func writeVaultChunk(path string, b []byte, crypt *storage.AtRestEncryptor) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".partial-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = crypt.EncryptStream(f, bytes.NewReader(b))
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (s *Service) serveVault(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	signer, id := s.signer, s.nodeID
	s.mu.RUnlock()
	if signer == nil {
		http.Error(w, "unavailable", 503)
		return
	}
	c, e := signer.Verify(r.URL.Query().Get("token"), id, "vault.restore")
	if e != nil || len(c.FileID) != 64 || c.MaxBytes < 0 {
		http.Error(w, "denied", 403)
		return
	}
	req := protocol.VaultRequest{Source: c.UserID, Pool: c.UploadID, Size: c.MaxBytes, Digest: c.FileID, Encrypted: c.VersionID == "encrypted", VerifyOnly: true}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Content-Length", strconv.FormatInt(req.Size, 10))
	if _, e = vaultStream(r.Context(), s.storage.RootPath(), req, nil, w); e != nil {
		panic(http.ErrAbortHandler)
	}
}

// Pool identifiers are local numeric slots. A remote command never supplies a disk path.
func vaultRoot(root, pool, digest, mode string) (string, error) {
	roots := []string{root}
	for _, p := range filepath.SplitList(os.Getenv("MYCLOUD_VAULT_PATHS")) {
		if !filepath.IsAbs(p) {
			return "", errors.New("vault paths must be absolute")
		}
		roots = append(roots, p)
	}
	if pool != "" && pool != "auto" {
		i, e := strconv.Atoi(pool)
		if e != nil || i < 0 || i >= len(roots) {
			return "", errors.New("unknown storage pool")
		}
		roots = []string{roots[i]}
	}
	for _, p := range roots {
		info, e := os.Stat(p)
		if e != nil || !info.IsDir() {
			return "", errors.New("storage pool offline")
		}
		if _, e = os.Stat(filepath.Join(p, "protection", mode, digest[:2], digest)); e == nil {
			return p, nil
		} else if !os.IsNotExist(e) {
			return "", e
		}
	}
	v, _ := strconv.ParseUint(digest[:8], 16, 32)
	return roots[v%uint64(len(roots))], nil
}
