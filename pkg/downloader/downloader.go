package downloader

import (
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
	"strings"
	"time"
)

const (
	// DefaultSegmentSize 預設每次 HTTP Range 分段大小（8 MiB），兼顧吞吐與 Cloudflare 免費隧道 100 MiB / 100 秒限制。
	DefaultSegmentSize int64 = 8 * 1024 * 1024
	// MinSegmentSize 最小分段大小（256 KiB）。
	MinSegmentSize int64 = 256 * 1024
	// MaxSegmentSize 最大分段大小（64 MiB，保守低於 Cloudflare 免費方案 100 MiB 紅線）。
	MaxSegmentSize int64 = 64 * 1024 * 1024
	// DefaultMaxRetries 單一進度點連續失敗重試上限。
	DefaultMaxRetries = 5
	// DefaultBaseRetryDelay 指數退避初始等待時間。
	DefaultBaseRetryDelay = 1 * time.Second
	// DefaultMaxRetryDelay 指數退避最大等待時間。
	DefaultMaxRetryDelay = 15 * time.Second
	// DefaultSegmentTimeout 單一 Range 分段逾時（60 秒，安全低於 Cloudflare 100 秒 524 逾時）。
	DefaultSegmentTimeout = 60 * time.Second
	// PartFileSuffix 未完成續傳暫存檔副檔名。
	PartFileSuffix = ".mycloudpart"
	// copyBufferSize 串流寫入緩衝大小（32 KiB）。
	copyBufferSize = 32 * 1024
)

// Ticket 描述一次下載憑證結果（可於憑證過期時由 TicketProvider 重新申請）。
type Ticket struct {
	URL       string
	TotalSize int64  // 若未知可填 -1 或 0
	SHA256    string // 選填，若提供則於下載完成後自動校驗完整性
}

// TicketProvider 負責取得或續簽短效下載 Signed URL。
type TicketProvider func(ctx context.Context) (Ticket, error)

// ProgressFunc 回報即時下載進度與累計自動重試次數。
type ProgressFunc func(downloaded, total int64, retries int)

// Options 設定自動 Range 分段續傳下載器行為。
type Options struct {
	HTTPClient     *http.Client
	SegmentSize    int64
	MaxRetries     int
	BaseRetryDelay time.Duration
	MaxRetryDelay  time.Duration
	SegmentTimeout time.Duration
	ExpectedSize   int64
	ExpectedSHA256 string
	OnProgress     ProgressFunc
	// SleepFunc 允許單元測試注入無延遲等待函式。
	SleepFunc func(ctx context.Context, d time.Duration) error
}

// Result 回報本次分段續傳下載的統計資訊。
type Result struct {
	BytesWritten   int64
	ResumedFrom    int64
	TotalRetries   int
	TicketRenewals int
	SHA256         string
}

func (o *Options) normalize() {
	if o.HTTPClient == nil {
		o.HTTPClient = &http.Client{}
	}
	if o.SegmentSize <= 0 {
		o.SegmentSize = DefaultSegmentSize
	}
	if o.SegmentSize < MinSegmentSize {
		o.SegmentSize = MinSegmentSize
	}
	if o.SegmentSize > MaxSegmentSize {
		o.SegmentSize = MaxSegmentSize
	}
	if o.MaxRetries <= 0 {
		o.MaxRetries = DefaultMaxRetries
	}
	if o.BaseRetryDelay <= 0 {
		o.BaseRetryDelay = DefaultBaseRetryDelay
	}
	if o.MaxRetryDelay <= 0 {
		o.MaxRetryDelay = DefaultMaxRetryDelay
	}
	if o.SegmentTimeout <= 0 {
		o.SegmentTimeout = DefaultSegmentTimeout
	}
	if o.SleepFunc == nil {
		o.SleepFunc = sleepWithContext
	}
}

// Download 以自動 HTTP Range 分段、斷線無感重試與短效票券自動續簽機制下載檔案至 destPath。
func Download(ctx context.Context, destPath string, provider TicketProvider, opts Options) (*Result, error) {
	if provider == nil {
		return nil, errors.New("缺少下載票券提供函式")
	}
	opts.normalize()

	if err := os.MkdirAll(filepath.Dir(destPath), 0o750); err != nil {
		return nil, fmt.Errorf("建立目標目錄失敗: %w", err)
	}

	ticket, err := provider(ctx)
	if err != nil {
		return nil, fmt.Errorf("取得下載票券失敗: %w", err)
	}
	if strings.TrimSpace(ticket.URL) == "" {
		return nil, errors.New("下載票券位址為空")
	}

	totalSize := ticket.TotalSize
	if totalSize <= 0 && opts.ExpectedSize > 0 {
		totalSize = opts.ExpectedSize
	}
	expectedSHA := strings.ToLower(strings.TrimSpace(opts.ExpectedSHA256))
	if expectedSHA == "" {
		expectedSHA = strings.ToLower(strings.TrimSpace(ticket.SHA256))
	}

	partPath := destPath + PartFileSuffix
	var offset int64
	if st, statErr := os.Stat(partPath); statErr == nil && !st.IsDir() {
		offset = st.Size()
		if totalSize > 0 && offset > totalSize {
			// 既有暫存檔大於目標檔案，視為過期殘留並重來
			offset = 0
		}
	}

	res := &Result{ResumedFrom: offset}

	// 若已知為 0 位元組檔案，直接建立空檔並完成
	if totalSize == 0 && opts.ExpectedSize == 0 && ticket.TotalSize == 0 {
		// 僅當 Ticket 明確告知總長度為 0 且無須額外探測時
		if expectedSHA == "" || expectedSHA == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855" {
			f, cErr := os.OpenFile(partPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
			if cErr != nil {
				return nil, cErr
			}
			_ = f.Close()
			if err := atomicReplace(partPath, destPath); err != nil {
				return nil, err
			}
			if opts.OnProgress != nil {
				opts.OnProgress(0, 0, 0)
			}
			res.SHA256 = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
			return res, nil
		}
	}

	openFlag := os.O_CREATE | os.O_WRONLY
	if offset == 0 {
		openFlag |= os.O_TRUNC
	}
	outFile, err := os.OpenFile(partPath, openFlag, 0o640)
	if err != nil {
		return nil, fmt.Errorf("開啟下載暫存檔失敗: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = outFile.Close()
		}
	}()

	if offset > 0 {
		if _, err := outFile.Seek(offset, io.SeekStart); err != nil {
			return nil, fmt.Errorf("定位下載暫存檔失敗: %w", err)
		}
		if opts.OnProgress != nil {
			opts.OnProgress(offset, totalSize, res.TotalRetries)
		}
	}

	buf := make([]byte, copyBufferSize)
	consecutiveErrors := 0
	reset416Done := false

	for totalSize <= 0 || offset < totalSize {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		segEnd := offset + opts.SegmentSize - 1
		if totalSize > 0 && segEnd >= totalSize {
			segEnd = totalSize - 1
		}

		segCtx, cancelSeg := context.WithTimeout(ctx, opts.SegmentTimeout)
		req, reqErr := http.NewRequestWithContext(segCtx, http.MethodGet, ticket.URL, nil)
		if reqErr != nil {
			cancelSeg()
			return nil, reqErr
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", offset, segEnd))

		resp, doErr := opts.HTTPClient.Do(req)
		if doErr != nil {
			cancelSeg()
			consecutiveErrors++
			res.TotalRetries++
			if consecutiveErrors > opts.MaxRetries {
				return nil, fmt.Errorf("分段下載連續失敗（已重試 %d 次，斷點 %d bytes）: %w", opts.MaxRetries, offset, doErr)
			}
			// 連續失敗 2 次以上主動續簽票券，排除憑證過期或節點端點切換
			if consecutiveErrors >= 2 {
				if renewed, rErr := provider(ctx); rErr == nil && strings.TrimSpace(renewed.URL) != "" {
					ticket = renewed
					res.TicketRenewals++
				}
			}
			if sErr := opts.SleepFunc(ctx, backoffDelay(opts.BaseRetryDelay, opts.MaxRetryDelay, consecutiveErrors)); sErr != nil {
				return nil, sErr
			}
			continue
		}

		// 處理 HTTP 狀態碼
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			cancelSeg()
			consecutiveErrors++
			res.TotalRetries++
			if consecutiveErrors > opts.MaxRetries {
				return nil, fmt.Errorf("下載票券續簽後仍遭拒絕 (HTTP %d)", resp.StatusCode)
			}
			renewed, rErr := provider(ctx)
			if rErr != nil {
				return nil, fmt.Errorf("續簽下載票券失敗: %w", rErr)
			}
			ticket = renewed
			res.TicketRenewals++
			if sErr := opts.SleepFunc(ctx, backoffDelay(opts.BaseRetryDelay, opts.MaxRetryDelay, consecutiveErrors)); sErr != nil {
				return nil, sErr
			}
			continue
		}

		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			cancelSeg()
			if offset > 0 && !reset416Done {
				reset416Done = true
				offset = 0
				if err := outFile.Truncate(0); err != nil {
					return nil, err
				}
				if _, err := outFile.Seek(0, io.SeekStart); err != nil {
					return nil, err
				}
				continue
			}
			return nil, fmt.Errorf("伺服器回傳 Range 無效 (HTTP 416)")
		}

		if isRetryableStatus(resp.StatusCode) {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			cancelSeg()
			consecutiveErrors++
			res.TotalRetries++
			if consecutiveErrors > opts.MaxRetries {
				return nil, fmt.Errorf("下載分段連續收到暫時性錯誤 (HTTP %d)", resp.StatusCode)
			}
			if sErr := opts.SleepFunc(ctx, backoffDelay(opts.BaseRetryDelay, opts.MaxRetryDelay, consecutiveErrors)); sErr != nil {
				return nil, sErr
			}
			continue
		}

		if resp.StatusCode != http.StatusPartialContent && resp.StatusCode != http.StatusOK {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			_ = resp.Body.Close()
			cancelSeg()
			return nil, fmt.Errorf("下載檔案失敗 (HTTP %d): %s", resp.StatusCode, strings.TrimSpace(string(errBody)))
		}

		isFullFallback := resp.StatusCode == http.StatusOK
		if isFullFallback {
			// 伺服器不支援 Range，回退整檔寫入
			if offset > 0 {
				if err := outFile.Truncate(0); err != nil {
					_ = resp.Body.Close()
					cancelSeg()
					return nil, err
				}
				if _, err := outFile.Seek(0, io.SeekStart); err != nil {
					_ = resp.Body.Close()
					cancelSeg()
					return nil, err
				}
				offset = 0
			}
			if resp.ContentLength >= 0 {
				totalSize = resp.ContentLength
			}
		} else {
			// 206 Partial Content：驗證 Content-Range 起點與總長度
			crStart, crTotal, ok := parseContentRange(resp.Header.Get("Content-Range"))
			if ok {
				if crStart != offset {
					_ = resp.Body.Close()
					cancelSeg()
					return nil, fmt.Errorf("伺服器回傳的 Content-Range 起點 (%d) 與預期 (%d) 不符", crStart, offset)
				}
				if crTotal > 0 {
					totalSize = crTotal
				}
			}
		}

		written, streamErr := copySegmentWithProgress(resp.Body, outFile, buf, &offset, totalSize, res.TotalRetries, opts.OnProgress)
		_ = resp.Body.Close()
		cancelSeg()

		if streamErr != nil {
			// 若本次中斷前已有實際進度，重置連續無進度錯誤計數，讓 CF 斷線續傳能平滑跑完大檔
			if written > 0 {
				consecutiveErrors = 1
			} else {
				consecutiveErrors++
			}
			res.TotalRetries++
			if consecutiveErrors > opts.MaxRetries {
				return nil, fmt.Errorf("下載串流中斷且重試超過上限（已完成 %d bytes）: %w", offset, streamErr)
			}
			if sErr := opts.SleepFunc(ctx, backoffDelay(opts.BaseRetryDelay, opts.MaxRetryDelay, consecutiveErrors)); sErr != nil {
				return nil, sErr
			}
			continue
		}

		consecutiveErrors = 0
		if isFullFallback {
			break
		}
		if written == 0 {
			break
		}
		if totalSize <= 0 && written < opts.SegmentSize {
			totalSize = offset
			break
		}
	}

	if err := outFile.Sync(); err != nil {
		return nil, err
	}
	if err := outFile.Close(); err != nil {
		return nil, err
	}
	closed = true

	if totalSize > 0 && offset != totalSize {
		return nil, fmt.Errorf("下載檔案大小不符（預期 %d bytes，實際 %d bytes）", totalSize, offset)
	}

	if expectedSHA != "" {
		actualSHA, shaErr := computeFileSHA256(partPath)
		if shaErr != nil {
			return nil, fmt.Errorf("計算下載檔 SHA-256 失敗: %w", shaErr)
		}
		if !strings.EqualFold(actualSHA, expectedSHA) {
			_ = os.Remove(partPath)
			return nil, fmt.Errorf("下載檔案 SHA-256 校驗失敗（預期 %s，實際 %s）", expectedSHA, actualSHA)
		}
		res.SHA256 = actualSHA
	}

	if err := atomicReplace(partPath, destPath); err != nil {
		return nil, fmt.Errorf("寫入目標檔案失敗: %w", err)
	}
	res.BytesWritten = offset
	if opts.OnProgress != nil {
		opts.OnProgress(offset, offset, res.TotalRetries)
	}
	return res, nil
}

func copySegmentWithProgress(
	src io.Reader,
	dst io.Writer,
	buf []byte,
	offset *int64,
	total int64,
	retries int,
	onProgress ProgressFunc,
) (int64, error) {
	var written int64
	lastReport := time.Now()
	for {
		n, rErr := src.Read(buf)
		if n > 0 {
			nw, wErr := dst.Write(buf[:n])
			written += int64(nw)
			*offset += int64(nw)
			if wErr != nil {
				return written, wErr
			}
			if nw != n {
				return written, io.ErrShortWrite
			}
			if onProgress != nil && time.Since(lastReport) >= 120*time.Millisecond {
				onProgress(*offset, total, retries)
				lastReport = time.Now()
			}
		}
		if rErr == io.EOF {
			if onProgress != nil {
				onProgress(*offset, total, retries)
			}
			return written, nil
		}
		if rErr != nil {
			return written, rErr
		}
	}
}

// isRetryableStatus 判斷是否為 Cloudflare 隧道常見的暫時性錯誤碼（含 520/522/524）。
func isRetryableStatus(code int) bool {
	switch code {
	case http.StatusRequestTimeout,
		http.StatusTooManyRequests,
		http.StatusInternalServerError,
		http.StatusBadGateway,
		http.StatusServiceUnavailable,
		http.StatusGatewayTimeout,
		520, 521, 522, 523, 524, 525, 526:
		return true
	default:
		return false
	}
}

// parseContentRange 解析 HTTP Content-Range（例如 "bytes 0-1023/4096"）。
func parseContentRange(header string) (start, total int64, ok bool) {
	header = strings.TrimSpace(header)
	if !strings.HasPrefix(strings.ToLower(header), "bytes ") {
		return 0, 0, false
	}
	body := strings.TrimSpace(header[6:])
	slash := strings.IndexByte(body, '/')
	if slash < 0 {
		return 0, 0, false
	}
	rangePart := strings.TrimSpace(body[:slash])
	totalPart := strings.TrimSpace(body[slash+1:])
	dash := strings.IndexByte(rangePart, '-')
	if dash < 0 {
		return 0, 0, false
	}
	s, err := strconv.ParseInt(strings.TrimSpace(rangePart[:dash]), 10, 64)
	if err != nil || s < 0 {
		return 0, 0, false
	}
	var t int64 = -1
	if totalPart != "*" {
		parsedTotal, err := strconv.ParseInt(totalPart, 10, 64)
		if err != nil || parsedTotal < 0 {
			return 0, 0, false
		}
		t = parsedTotal
	}
	return s, t, true
}

func backoffDelay(base, max time.Duration, attempt int) time.Duration {
	if attempt <= 1 {
		return base
	}
	d := base << (attempt - 1)
	if d <= 0 || d > max {
		return max
	}
	return d
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func computeFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func atomicReplace(src, dst string) error {
	if err := os.Rename(src, dst); err != nil {
		// Windows 上目標檔案已存在時 os.Rename 可能失敗，先移除舊檔再重試
		_ = os.Remove(dst)
		return os.Rename(src, dst)
	}
	return nil
}
