package events

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBrokerCloseEndsActiveSSEStream(t *testing.T) {
	broker := NewBroker()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		broker.ServeHTTP(rec, req)
		close(done)
	}()

	// 等待 SSE 客戶端完成訂閱註冊
	deadline := time.Now().Add(2 * time.Second)
	for {
		broker.mu.RLock()
		count := len(broker.clients)
		broker.mu.RUnlock()
		if count == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("等待 SSE 客戶端註冊逾時")
		}
		time.Sleep(10 * time.Millisecond)
	}

	// 呼叫 Close 應立即結束長連線，且重複呼叫不可 panic
	broker.Close()
	broker.Close()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Broker.Close() 後 ServeHTTP 仍未結束，將導致伺服器安全關機逾時")
	}

	if !strings.Contains(rec.Body.String(), "event: connected") {
		t.Fatalf("預期收到初始 connected 事件，實際內容: %q", rec.Body.String())
	}

	// 關閉後再發起的新 SSE 連線也應立即返回
	afterRec := httptest.NewRecorder()
	afterDone := make(chan struct{})
	go func() {
		broker.ServeHTTP(afterRec, httptest.NewRequest(http.MethodGet, "/api/v1/events", nil))
		close(afterDone)
	}()
	select {
	case <-afterDone:
	case <-time.After(1 * time.Second):
		t.Fatal("已關閉的 Broker 仍阻塞新的 SSE 連線")
	}
}
