package storage

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ObjectBackend 抽象 Node 實體物件的底層存取介面，支援本機檔案系統與外部 S3/R2/B2 無縫切換。
type ObjectBackend interface {
	Put(ctx context.Context, objectID string, r io.Reader, size int64) error
	Get(ctx context.Context, objectID string) (io.ReadCloser, error)
	Delete(ctx context.Context, objectID string) error
	Exists(ctx context.Context, objectID string) (bool, error)
}

// LocalFSBackend 實作預設本機磁碟物件後端。
type LocalFSBackend struct {
	mgr *Manager
}

func NewLocalFSBackend(mgr *Manager) *LocalFSBackend {
	return &LocalFSBackend{mgr: mgr}
}

func (b *LocalFSBackend) Put(_ context.Context, objectID string, r io.Reader, _ int64) error {
	dst := b.mgr.ObjectPath(objectID)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func (b *LocalFSBackend) Get(_ context.Context, objectID string) (io.ReadCloser, error) {
	return os.Open(b.mgr.ObjectPath(objectID))
}

func (b *LocalFSBackend) Delete(_ context.Context, objectID string) error {
	return b.mgr.DeleteObjectFile(objectID)
}

func (b *LocalFSBackend) Exists(_ context.Context, objectID string) (bool, error) {
	_, err := os.Stat(b.mgr.ObjectPath(objectID))
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

// ExternalS3Config 描述外部 S3 / Cloudflare R2 / Backblaze B2 連線設定。
type ExternalS3Config struct {
	Endpoint  string
	Bucket    string
	Region    string
	AccessKey string
	SecretKey string
}

// ExternalS3Backend 以純 Go AWS SigV4 實作外部 S3/R2 物件儲存後端（零外部 SDK 依賴）。
type ExternalS3Backend struct {
	cfg    ExternalS3Config
	client *http.Client
}

func NewExternalS3Backend(cfg ExternalS3Config) (*ExternalS3Backend, error) {
	if strings.TrimSpace(cfg.Endpoint) == "" || strings.TrimSpace(cfg.Bucket) == "" {
		return nil, errors.New("外部 S3/R2 後端必須提供 Endpoint 與 Bucket")
	}
	if cfg.Region == "" {
		cfg.Region = "auto"
	}
	return &ExternalS3Backend{
		cfg:    cfg,
		client: &http.Client{Timeout: 60 * time.Second},
	}, nil
}

func (b *ExternalS3Backend) objectURL(objectID string) string {
	return fmt.Sprintf("%s/%s/objects/%s", strings.TrimRight(b.cfg.Endpoint, "/"), b.cfg.Bucket, objectID)
}

func (b *ExternalS3Backend) Put(ctx context.Context, objectID string, r io.Reader, _ int64) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(data)
	payloadHash := hex.EncodeToString(sum[:])
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, b.objectURL(objectID), bytes.NewReader(data))
	if err != nil {
		return err
	}
	b.signRequest(req, payloadHash)
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("外部 S3 PUT 回傳 HTTP %d", resp.StatusCode)
	}
	return nil
}

func (b *ExternalS3Backend) Get(ctx context.Context, objectID string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.objectURL(objectID), nil)
	if err != nil {
		return nil, err
	}
	b.signRequest(req, "UNSIGNED-PAYLOAD")
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("外部 S3 GET 回傳 HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (b *ExternalS3Backend) Delete(ctx context.Context, objectID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, b.objectURL(objectID), nil)
	if err != nil {
		return err
	}
	b.signRequest(req, "UNSIGNED-PAYLOAD")
	resp, err := b.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("外部 S3 DELETE 回傳 HTTP %d", resp.StatusCode)
	}
	return nil
}

func (b *ExternalS3Backend) Exists(ctx context.Context, objectID string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, b.objectURL(objectID), nil)
	if err != nil {
		return false, err
	}
	b.signRequest(req, "UNSIGNED-PAYLOAD")
	resp, err := b.client.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	return resp.StatusCode >= 200 && resp.StatusCode < 300, nil
}

func (b *ExternalS3Backend) signRequest(req *http.Request, payloadHash string) {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", req.URL.Host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalReq := strings.Join([]string{req.Method, req.URL.EscapedPath(), "", canonicalHeaders, signedHeaders, payloadHash}, "\n")
	sum := sha256.Sum256([]byte(canonicalReq))
	scope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, b.cfg.Region)
	stringToSign := strings.Join([]string{"AWS4-HMAC-SHA256", amzDate, scope, hex.EncodeToString(sum[:])}, "\n")

	hmacSum := func(key []byte, data string) []byte {
		m := hmac.New(sha256.New, key)
		m.Write([]byte(data))
		return m.Sum(nil)
	}
	kDate := hmacSum([]byte("AWS4"+b.cfg.SecretKey), dateStamp)
	kRegion := hmacSum(kDate, b.cfg.Region)
	kService := hmacSum(kRegion, "s3")
	kSigning := hmacSum(kService, "aws4_request")
	sig := hex.EncodeToString(hmacSum(kSigning, stringToSign))

	req.Header.Set("Authorization", fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		b.cfg.AccessKey, scope, signedHeaders, sig))
}
