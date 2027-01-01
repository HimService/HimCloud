package downloader

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func noSleep(_ context.Context, _ time.Duration) error { return nil }

func TestDownload_RangeSegmentsWithCFDisconnectAndTicketRenewal(t *testing.T) {
	payload := make([]byte, 900*1024) // 900 KiB -> 切成多段 256 KiB Range 請求
	if _, err := rand.Read(payload); err != nil {
		t.Fatalf("產生測試資料失敗: %v", err)
	}
	sum := sha256.Sum256(payload)
	expectedSHA := hex.EncodeToString(sum[:])

	var reqCount atomic.Int32
	var ticketVersion atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reqCount.Add(1)
		tok := r.URL.Query().Get("tok")

		// 第 2 次請求模擬 Cloudflare 524 逾時
		if n == 2 {
			w.WriteHeader(524)
			return
		}
		// 第 3 次請求模擬短效 Signed URL 過期（要求續簽為 tok-2）
		if n == 3 && tok == "tok-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}

		rangeHdr := r.Header.Get("Range")
		if !strings.HasPrefix(rangeHdr, "bytes=") {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(payload)
			return
		}
		parts := strings.Split(strings.TrimPrefix(rangeHdr, "bytes="), "-")
		start, _ := strconv.Atoi(parts[0])
		end, _ := strconv.Atoi(parts[1])
		if end >= len(payload) {
			end = len(payload) - 1
		}
		chunk := payload[start : end+1]

		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", strconv.Itoa(len(chunk)))
		w.WriteHeader(http.StatusPartialContent)

		// 第 4 次請求模擬 Cloudflare 邊緣節點傳到一半斷線（僅送出一半位元組後強制中斷連線）
		if n == 4 {
			half := len(chunk) / 2
			_, _ = w.Write(chunk[:half])
			if fl, ok := w.(http.Flusher); ok {
				fl.Flush()
			}
			hj, ok := w.(http.Hijacker)
			if ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
			}
			return
		}

		_, _ = w.Write(chunk)
	}))
	defer srv.Close()

	provider := func(_ context.Context) (Ticket, error) {
		v := ticketVersion.Add(1)
		return Ticket{
			URL:       fmt.Sprintf("%s/file?tok=tok-%d", srv.URL, v),
			TotalSize: int64(len(payload)),
			SHA256:    expectedSHA,
		}, nil
	}

	dest := filepath.Join(t.TempDir(), "nested", "large.bin")
	res, err := Download(context.Background(), dest, provider, Options{
		HTTPClient:  srv.Client(),
		SegmentSize: MinSegmentSize, // 256 KiB
		SleepFunc:   noSleep,
	})
	if err != nil {
		t.Fatalf("預期分段續傳成功，實際錯誤: %v", err)
	}
	if res.BytesWritten != int64(len(payload)) {
		t.Fatalf("下載長度不符：預期 %d，實際 %d", len(payload), res.BytesWritten)
	}
	if res.TicketRenewals < 1 {
		t.Fatalf("預期觸發至少 1 次票券自動續簽，實際=%d", res.TicketRenewals)
	}
	if res.TotalRetries < 3 {
		t.Fatalf("預期累計重試至少 3 次（524 + 401 + 斷線），實際=%d", res.TotalRetries)
	}

	gotBytes, err := os.ReadFile(dest)
	if err != nil {
		t.Fatalf("讀取目標檔失敗: %v", err)
	}
	if !bytes.Equal(gotBytes, payload) {
		t.Fatalf("下載完成內容與原始資料不一致")
	}
}

func TestDownload_ResumeExistingPartFile(t *testing.T) {
	payload := bytes.Repeat([]byte("MyCloudRangeResume!"), 30000)
	sum := sha256.Sum256(payload)
	expectedSHA := hex.EncodeToString(sum[:])

	var sawOffset int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.Header.Get("Range"), "bytes="), "-")
		start, _ := strconv.Atoi(parts[0])
		end, _ := strconv.Atoi(parts[1])
		if sawOffset == 0 {
			sawOffset = start
		}
		if end >= len(payload) {
			end = len(payload) - 1
		}
		chunk := payload[start : end+1]
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(payload)))
		w.Header().Set("Content-Length", strconv.Itoa(len(chunk)))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(chunk)
	}))
	defer srv.Close()

	dest := filepath.Join(t.TempDir(), "resumed.dat")
	prefixLen := 123456
	if err := os.WriteFile(dest+PartFileSuffix, payload[:prefixLen], 0o640); err != nil {
		t.Fatalf("預寫暫存檔失敗: %v", err)
	}

	res, err := Download(context.Background(), dest, func(_ context.Context) (Ticket, error) {
		return Ticket{URL: srv.URL, TotalSize: int64(len(payload)), SHA256: expectedSHA}, nil
	}, Options{
		HTTPClient:  srv.Client(),
		SegmentSize: MinSegmentSize,
		SleepFunc:   noSleep,
	})
	if err != nil {
		t.Fatalf("斷點續傳失敗: %v", err)
	}
	if res.ResumedFrom != int64(prefixLen) || sawOffset != prefixLen {
		t.Fatalf("預期從 %d 續傳，實際 ResumedFrom=%d, sawOffset=%d", prefixLen, res.ResumedFrom, sawOffset)
	}
}
