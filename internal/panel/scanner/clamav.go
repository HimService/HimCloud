package scanner

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Result 描述一次防毒掃描結果。
type Result struct {
	Clean     bool   `json:"clean"`
	Signature string `json:"signature,omitempty"`
	RawReply  string `json:"raw_reply"`
}

// ClamAVClient 實作純 Go ClamAV clamd TCP INSTREAM 協定（零 CGO，可選外掛）。
type ClamAVClient struct {
	Addr    string
	Timeout time.Duration
}

// NewClamAVClient 建立 ClamAV clamd TCP 掃描客戶端。
func NewClamAVClient(addr string) *ClamAVClient {
	if strings.TrimSpace(addr) == "" {
		addr = "127.0.0.1:3310"
	}
	return &ClamAVClient{
		Addr:    strings.TrimSpace(addr),
		Timeout: 30 * time.Second,
	}
}

// ScanReader 以串流分塊方式將檔案內容送交 clamd INSTREAM 掃描，避免載入整檔至記憶體。
func (c *ClamAVClient) ScanReader(ctx context.Context, r io.Reader) (*Result, error) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", c.Addr)
	if err != nil {
		return nil, fmt.Errorf("無法連線至 ClamAV (%s): %w", c.Addr, err)
	}
	defer conn.Close()

	if c.Timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(c.Timeout))
	}

	// 發送 INSTREAM 指令（以 NUL 結尾）
	if _, err := conn.Write([]byte("zINSTREAM\x00")); err != nil {
		return nil, err
	}

	buf := make([]byte, 32*1024)
	var lenPrefix [4]byte
	for {
		n, readErr := r.Read(buf)
		if n > 0 {
			binary.BigEndian.PutUint32(lenPrefix[:], uint32(n))
			if _, err := conn.Write(lenPrefix[:]); err != nil {
				return nil, err
			}
			if _, err := conn.Write(buf[:n]); err != nil {
				return nil, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return nil, readErr
		}
	}
	// 送出長度 0 代表串流結束
	binary.BigEndian.PutUint32(lenPrefix[:], 0)
	if _, err := conn.Write(lenPrefix[:]); err != nil {
		return nil, err
	}

	reply, err := bufio.NewReader(conn).ReadString('\x00')
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("讀取 ClamAV 回應失敗: %w", err)
	}
	reply = strings.TrimSpace(strings.TrimRight(reply, "\x00"))
	if strings.HasSuffix(reply, "OK") {
		return &Result{Clean: true, RawReply: reply}, nil
	}
	if strings.HasSuffix(reply, "FOUND") {
		sig := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(reply, "stream:"), "FOUND"))
		return &Result{Clean: false, Signature: sig, RawReply: reply}, nil
	}
	return nil, fmt.Errorf("ClamAV 回傳未預期結果: %s", reply)
}
