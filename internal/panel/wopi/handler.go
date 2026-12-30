package wopi

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"sync"

	"strconv"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/panel/domain"
	"github.com/mycloud/mycloud/internal/panel/features"
)

// Handler 實作標準 WOPI Host 端點，讓外接 OnlyOffice / Collabora Online 可線上預覽 Office 文件。
type Handler struct {
	Open      func(context.Context, *domain.Drive, *domain.FileNode) (io.ReadCloser, error)
	Save      func(context.Context, *domain.Drive, *domain.FileNode, string, []byte) error
	PublicURL string
	mu        sync.Mutex
	locks     map[string]lock

	store         domain.FullStore
	featMgr       *features.Manager
	signingSecret string
}

// NewHandler 建立 WOPI Host 處理器。
func NewHandler(store domain.FullStore, featMgr *features.Manager, signingSecret string) *Handler {
	return &Handler{
		store: store, locks: map[string]lock{},
		featMgr:       featMgr,
		signingSecret: signingSecret,
	}
}

// SignAccessToken 為指定檔案與使用者簽發短效 WOPI access_token（預設 1 小時）。
func (h *Handler) SignAccessToken(fileID, userID string, ttl time.Duration) string {
	if ttl <= 0 {
		ttl = time.Hour
	}
	exp := time.Now().UTC().Add(ttl).Unix()
	payload := fmt.Sprintf("%s:%s:%d", fileID, userID, exp)
	mac := hmac.New(sha256.New, []byte(h.signingSecret+":wopi"))
	mac.Write([]byte(payload))
	return payload + ":" + hex.EncodeToString(mac.Sum(nil))
}

func (h *Handler) verifyToken(tok, expectedFileID string) (string, bool) {
	parts := strings.Split(tok, ":")
	if len(parts) != 4 || parts[0] != expectedFileID {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil || time.Now().UTC().Unix() > exp {
		return "", false
	}
	payload := strings.Join(parts[:3], ":")
	mac := hmac.New(sha256.New, []byte(h.signingSecret+":wopi"))
	mac.Write([]byte(payload))
	expectedSig := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(expectedSig), []byte(parts[3])) {
		return "", false
	}
	return parts[1], true
}
