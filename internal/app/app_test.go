package app

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mycloud/mycloud/internal/panel/events"
)

func TestServeHTTPGracefulShutdownWithActiveSSE(t *testing.T) {
	// 取得一個可用本機埠號，避免與現有服務衝突
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("分配測試埠號失敗: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	broker := events.NewBroker()
	mux := http.NewServeMux()
	mux.Handle("/api/v1/events", broker)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	srvErrCh := make(chan error, 1)
	go func() {
		srvErrCh <- serveHTTP(ctx, addr, mux, logger, broker.Close)
	}()

	// 建立真實 SSE 長連線（模擬瀏覽器開著 Web UI）
	var resp *http.Response
	client := &http.Client{}
	connectDeadline := time.Now().Add(3 * time.Second)
	for {
		resp, err = client.Get("http://" + addr + "/api/v1/events")
		if err == nil {
			break
		}
		if time.Now().After(connectDeadline) {
			t.Fatalf("連線測試伺服器失敗: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	defer resp.Body.Close()

	reader := bufio.NewReader(resp.Body)
	firstLine, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(firstLine, "event: connected") {
		t.Fatalf("未收到 SSE connected 事件: line=%q err=%v", firstLine, err)
	}

	// 模擬收到 SIGINT/SIGTERM 停止訊號，驗證不會卡住 10 秒並回傳 context deadline exceeded
	start := time.Now()
	cancel()

	select {
	case err := <-srvErrCh:
		if err != nil {
			t.Fatalf("預期安全關閉成功，實際回傳錯誤: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("伺服器安全關閉逾時，SSE 長連線未被正確釋放")
	}

	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("安全關閉耗時過長: %v", elapsed)
	}
}
