package interop

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/shared/protocol"
)

// --- AWS Signature V4 核心計算與驗證（純 Go 零依賴） ---

// ParseSigV4Header 解析 AWS4-HMAC-SHA256 Authorization 標頭。
type SigV4Params struct {
	AccessKey     string
	Date          string
	Region        string
	Service       string
	SignedHeaders []string
	Signature     string
}

func ParseSigV4Header(header string) (*SigV4Params, error) {
	header = strings.TrimSpace(header)
	if !strings.HasPrefix(header, "AWS4-HMAC-SHA256 ") {
		return nil, errors.New("非 AWS4-HMAC-SHA256 授權標頭")
	}
	body := strings.TrimPrefix(header, "AWS4-HMAC-SHA256 ")
	parts := strings.Split(body, ",")
	p := &SigV4Params{}
	for _, raw := range parts {
		kv := strings.SplitN(strings.TrimSpace(raw), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "Credential":
			cred := strings.Split(kv[1], "/")
			if len(cred) != 5 || cred[4] != "aws4_request" {
				return nil, errors.New("無效的 SigV4 Credential 格式")
			}
			p.AccessKey, p.Date, p.Region, p.Service = cred[0], cred[1], cred[2], cred[3]
		case "SignedHeaders":
			if kv[1] != "" {
				p.SignedHeaders = strings.Split(kv[1], ";")
			}
		case "Signature":
			p.Signature = strings.ToLower(strings.TrimSpace(kv[1]))
		}
	}
	if p.AccessKey == "" || p.Signature == "" || len(p.SignedHeaders) == 0 {
		return nil, errors.New("SigV4 標頭缺少必要欄位")
	}
	return p, nil
}

// ComputeSigV4Signature 依照 AWS Signature Version 4 規範計算請求簽章。
func ComputeSigV4Signature(r *http.Request, secretKey string, p *SigV4Params) string {
	amzDate := r.Header.Get("X-Amz-Date")
	payloadHash := r.Header.Get("X-Amz-Content-Sha256")
	if payloadHash == "" {
		payloadHash = "UNSIGNED-PAYLOAD"
	}

	canonicalURI := r.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalQuery := canonicalQueryString(r.URL.Query())

	var canonicalHeaders strings.Builder
	for _, h := range p.SignedHeaders {
		lh := strings.ToLower(strings.TrimSpace(h))
		var val string
		if lh == "host" {
			val = r.Host
		} else {
			val = strings.TrimSpace(strings.Join(r.Header.Values(lh), ","))
		}
		canonicalHeaders.WriteString(lh)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(val)
		canonicalHeaders.WriteByte('\n')
	}
	signedHeadersStr := strings.Join(p.SignedHeaders, ";")
	canonicalReq := strings.Join([]string{
		r.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders.String(),
		signedHeadersStr,
		payloadHash,
	}, "\n")

	sum := sha256.Sum256([]byte(canonicalReq))
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", p.Date, p.Region, p.Service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(sum[:]),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), p.Date)
	kRegion := hmacSHA256(kDate, p.Region)
	kService := hmacSHA256(kRegion, p.Service)
	kSigning := hmacSHA256(kService, "aws4_request")
	return hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
}

// VerifySigV4Request 以常數時間比對驗證 AWS SigV4 請求簽章。
func VerifySigV4Request(r *http.Request, secretKey string, p *SigV4Params) bool {
	expected := ComputeSigV4Signature(r, secretKey, p)
	return hmac.Equal([]byte(expected), []byte(p.Signature))
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func canonicalQueryString(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		vals := append([]string(nil), q[k]...)
		sort.Strings(vals)
		ek := url.QueryEscape(k)
		for _, v := range vals {
			parts = append(parts, ek+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

// --- S3 ListObjectsV2 XML 回應 ---

type s3ListBucketResult struct {
	XMLName     xml.Name     `xml:"http://s3.amazonaws.com/doc/2006-03-01/ ListBucketResult"`
	Name        string       `xml:"Name"`
	Prefix      string       `xml:"Prefix"`
	KeyCount    int          `xml:"KeyCount"`
	MaxKeys     int          `xml:"MaxKeys"`
	IsTruncated bool         `xml:"IsTruncated"`
	Contents    []s3Contents `xml:"Contents"`
}

type s3Contents struct {
	Key          string `xml:"Key"`
	LastModified string `xml:"LastModified"`
	ETag         string `xml:"ETag"`
	Size         int64  `xml:"Size"`
	StorageClass string `xml:"StorageClass"`
}

func (h *S3Handler) handleListObjectsV2(w http.ResponseWriter, r *http.Request, drive *domain.Drive) {
	prefix := strings.TrimSpace(r.URL.Query().Get("prefix"))
	maxKeys := 1000
	if mk, err := strconv.Atoi(r.URL.Query().Get("max-keys")); err == nil && mk > 0 && mk <= 1000 {
		maxKeys = mk
	}
	files, err := h.store.ListAllFilesInDrive(r.Context(), drive.ID)
	if err != nil {
		http.Error(w, "列舉物件失敗", http.StatusInternalServerError)
		return
	}
	res := s3ListBucketResult{
		Name:    drive.ID,
		Prefix:  prefix,
		MaxKeys: maxKeys,
	}
	for _, f := range files {
		if f.IsDir || f.IsTrashed {
			continue
		}
		if prefix != "" && !strings.HasPrefix(f.Name, prefix) {
			continue
		}
		if len(res.Contents) >= maxKeys {
			res.IsTruncated = true
			break
		}
		res.Contents = append(res.Contents, s3Contents{
			Key:          f.Name,
			LastModified: f.UpdatedAt.UTC().Format(time.RFC3339),
			ETag:         `"` + f.SHA256 + `"`,
			Size:         f.SizeBytes,
			StorageClass: "STANDARD",
		})
	}
	res.KeyCount = len(res.Contents)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(res)
}

// --- S3 Multipart Upload（具記憶體上限、TTL 回收與配額驗證之分段管理器） ---

const (
	// maxS3MultipartSessions 限制全域同時進行中的 Multipart 上傳數，防止記憶體耗盡。
	maxS3MultipartSessions = 128
	// maxS3MultipartSessionBytes 限制單一 Multipart 上傳於 Panel 記憶體中累積的總位元組上限（64 MiB）。
	maxS3MultipartSessionBytes = 64 * 1024 * 1024
	// maxS3MultipartGlobalBytes 限制所有 Multipart 上傳合計佔用的記憶體上限（256 MiB）。
	maxS3MultipartGlobalBytes = 256 * 1024 * 1024
	// s3MultipartSessionTTL 超過此時間未完成的分段上傳將自動回收。
	s3MultipartSessionTTL = 1 * time.Hour
)

type s3MultipartSession struct {
	UploadID   string
	DriveID    string
	Key        string
	UserID     string
	CreatedAt  time.Time
	TotalBytes int64
	Parts      map[int][]byte
}

var (
	s3MPMu          sync.Mutex
	s3MPSessions    = make(map[string]*s3MultipartSession)
	s3MPGlobalBytes int64
)

func cleanupExpiredS3MPSessionsLocked(now time.Time) {
	for id, sess := range s3MPSessions {
		if now.Sub(sess.CreatedAt) > s3MultipartSessionTTL {
			s3MPGlobalBytes -= sess.TotalBytes
			if s3MPGlobalBytes < 0 {
				s3MPGlobalBytes = 0
			}
			delete(s3MPSessions, id)
		}
	}
}

type s3InitMultipartResult struct {
	XMLName  xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ InitiateMultipartUploadResult"`
	Bucket   string   `xml:"Bucket"`
	Key      string   `xml:"Key"`
	UploadId string   `xml:"UploadId"`
}

type s3CompleteMultipartResult struct {
	XMLName xml.Name `xml:"http://s3.amazonaws.com/doc/2006-03-01/ CompleteMultipartUploadResult"`
	Bucket  string   `xml:"Bucket"`
	Key     string   `xml:"Key"`
	ETag    string   `xml:"ETag"`
}

func (h *S3Handler) handleMultipart(w http.ResponseWriter, r *http.Request, user *domain.User, drive *domain.Drive, key string) bool {
	q := r.URL.Query()
	// 1. Initiate Multipart Upload: POST /s3/{bucket}/{key}?uploads
	if r.Method == http.MethodPost && q.Has("uploads") {
		uid := uuid.NewString()
		now := time.Now().UTC()
		s3MPMu.Lock()
		cleanupExpiredS3MPSessionsLocked(now)
		if len(s3MPSessions) >= maxS3MultipartSessions {
			s3MPMu.Unlock()
			http.Error(w, "目前同時進行中的 Multipart 上傳過多，請稍後再試", http.StatusTooManyRequests)
			return true
		}
		s3MPSessions[uid] = &s3MultipartSession{
			UploadID:  uid,
			DriveID:   drive.ID,
			Key:       key,
			UserID:    user.ID,
			CreatedAt: now,
			Parts:     make(map[int][]byte),
		}
		s3MPMu.Unlock()
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write([]byte(xml.Header))
		_ = xml.NewEncoder(w).Encode(s3InitMultipartResult{Bucket: drive.ID, Key: key, UploadId: uid})
		return true
	}

	uploadID := q.Get("uploadId")
	if uploadID == "" {
		return false
	}

	// 2. Upload Part: PUT /s3/{bucket}/{key}?partNumber=N&uploadId=X
	if r.Method == http.MethodPut && q.Get("partNumber") != "" {
		partNum, err := strconv.Atoi(q.Get("partNumber"))
		if err != nil || partNum < 1 || partNum > 10000 {
			http.Error(w, "無效的 partNumber", http.StatusBadRequest)
			return true
		}
		data, err := io.ReadAll(io.LimitReader(r.Body, maxS3MultipartSessionBytes+1))
		if err != nil || int64(len(data)) > maxS3MultipartSessionBytes {
			http.Error(w, "單一分段超過 64 MiB 上限", http.StatusRequestEntityTooLarge)
			return true
		}
		s3MPMu.Lock()
		cleanupExpiredS3MPSessionsLocked(time.Now().UTC())
		sess, ok := s3MPSessions[uploadID]
		if !ok || sess.DriveID != drive.ID || sess.UserID != user.ID {
			s3MPMu.Unlock()
			http.Error(w, "找不到 Multipart 上傳工作", http.StatusNotFound)
			return true
		}
		prevLen := int64(len(sess.Parts[partNum]))
		delta := int64(len(data)) - prevLen
		if sess.TotalBytes+delta > maxS3MultipartSessionBytes {
			s3MPMu.Unlock()
			http.Error(w, "Multipart 上傳累積大小超過單檔記憶體上限（64 MiB）", http.StatusRequestEntityTooLarge)
			return true
		}
		if s3MPGlobalBytes+delta > maxS3MultipartGlobalBytes {
			s3MPMu.Unlock()
			http.Error(w, "伺服器 Multipart 暫存記憶體已滿，請稍後再試", http.StatusServiceUnavailable)
			return true
		}
		sess.Parts[partNum] = data
		sess.TotalBytes += delta
		s3MPGlobalBytes += delta
		s3MPMu.Unlock()
		sum := sha256.Sum256(data)
		w.Header().Set("ETag", `"`+hex.EncodeToString(sum[:])+`"`)
		w.WriteHeader(http.StatusOK)
		return true
	}

	// 3. Complete Multipart Upload: POST /s3/{bucket}/{key}?uploadId=X
	if r.Method == http.MethodPost {
		s3MPMu.Lock()
		cleanupExpiredS3MPSessionsLocked(time.Now().UTC())
		sess, ok := s3MPSessions[uploadID]
		if ok && sess.DriveID == drive.ID && sess.UserID == user.ID {
			s3MPGlobalBytes -= sess.TotalBytes
			if s3MPGlobalBytes < 0 {
				s3MPGlobalBytes = 0
			}
			delete(s3MPSessions, uploadID)
		} else {
			ok = false
		}
		s3MPMu.Unlock()
		if !ok {
			http.Error(w, "找不到 Multipart 上傳工作", http.StatusNotFound)
			return true
		}
		nums := make([]int, 0, len(sess.Parts))
		for n := range sess.Parts {
			nums = append(nums, n)
		}
		sort.Ints(nums)
		var buf bytes.Buffer
		for _, n := range nums {
			buf.Write(sess.Parts[n])
		}
		assembled := buf.Bytes()
		totalSize := int64(len(assembled))

		// 強制驗證方案單檔上限、月流量額度與硬碟剩餘配額，防止透過 Multipart 繞過限制
		plan, pErr := h.store.GetPlanByID(r.Context(), user.PlanID)
		if pErr != nil || plan == nil {
			http.Error(w, "方案讀取失敗", http.StatusServiceUnavailable)
			return true
		}
		if plan.MaxFileSizeGB > 0 && totalSize > plan.MaxFileSizeGB<<30 {
			http.Error(w, "檔案大小超過方案單檔上限", http.StatusRequestEntityTooLarge)
			return true
		}
		if plan.Policy.MonthlyGB > 0 {
			up, down, uErr := h.store.GetMonthlyUsage(r.Context(), user.ID, time.Now().UTC().Format("2006-01"))
			if uErr != nil || up+down+totalSize > plan.Policy.MonthlyGB<<30 {
				http.Error(w, "本月流量額度不足", http.StatusForbidden)
				return true
			}
		}
		if drive.UsedBytes+drive.ReservedBytes+drive.TrashBytes+drive.VersionBytes+totalSize > drive.QuotaBytes {
			http.Error(w, "硬碟剩餘容量不足", http.StatusInsufficientStorage)
			return true
		}

		nodeClient, err := h.nodeResolver.ClientForNode(drive.NodeID)
		if err != nil {
			http.Error(w, "目標節點離線", http.StatusServiceUnavailable)
			return true
		}
		saved, err := nodeClient.SaveInline(r.Context(), protocol.SaveInlineObjectRequest{
			DriveID: drive.ID,
			Data:    assembled,
		})
		if err != nil {
			http.Error(w, "寫入合併物件失敗", http.StatusInternalServerError)
			return true
		}
		now := time.Now().UTC()
		if err := h.store.CreateFile(r.Context(), &domain.FileNode{
			ID:        uuid.NewString(),
			DriveID:   drive.ID,
			Name:      strings.ReplaceAll(key, "/", "_"),
			MimeType:  "application/octet-stream",
			SizeBytes: totalSize,
			ObjectID:  saved.ObjectID,
			SHA256:    saved.SHA256,
			CreatedBy: user.ID,
			CreatedAt: now,
			UpdatedAt: now,
		}); err != nil {
			_ = nodeClient.DeleteObject(r.Context(), saved.ObjectID)
			http.Error(w, "建立檔案紀錄失敗", http.StatusInternalServerError)
			return true
		}
		_ = h.store.AddDailyUsage(r.Context(), user.ID, totalSize, 0)
		_ = h.store.ReconcileDriveUsage(r.Context(), drive.ID)
		w.Header().Set("Content-Type", "application/xml; charset=utf-8")
		_, _ = w.Write([]byte(xml.Header))
		_ = xml.NewEncoder(w).Encode(s3CompleteMultipartResult{
			Bucket: drive.ID,
			Key:    key,
			ETag:   `"` + saved.SHA256 + `"`,
		})
		return true
	}

	// 4. Abort Multipart Upload: DELETE /s3/{bucket}/{key}?uploadId=X
	if r.Method == http.MethodDelete {
		s3MPMu.Lock()
		if sess, ok := s3MPSessions[uploadID]; ok && sess.DriveID == drive.ID && sess.UserID == user.ID {
			s3MPGlobalBytes -= sess.TotalBytes
			if s3MPGlobalBytes < 0 {
				s3MPGlobalBytes = 0
			}
			delete(s3MPSessions, uploadID)
		} else {
			s3MPMu.Unlock()
			http.Error(w, "找不到 Multipart 上傳工作", http.StatusNotFound)
			return true
		}
		s3MPMu.Unlock()
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}
