package events

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Event 代表透過 SSE 推送給前端的即時事件。
type Event struct {
	Type      string `json:"type"`
	Timestamp int64  `json:"timestamp"`
	Data      any    `json:"data,omitempty"`
}

const (
	sseClientBufferSize  = 32
	sseKeepAliveInterval = 25 * time.Second
)

type sseSubscriber struct {
	userID  string
	isAdmin bool
}

// Broker 管理所有線上 SSE 訂閱連線，供節點狀態與傳輸進度即時推播使用（依使用者與管理員角色隔離）。
type Broker struct {
	mu        sync.RWMutex
	clients   map[chan Event]sseSubscriber
	done      chan struct{}
	closeOnce sync.Once
}

// NewBroker 建立 SSE 事件廣播器。
func NewBroker() *Broker {
	return &Broker{
		clients: make(map[chan Event]sseSubscriber),
		done:    make(chan struct{}),
	}
}

// Close 通知所有活躍中的 SSE 訂閱連線立即結束，避免 http.Server.Shutdown 因長連線阻塞而逾時。
// 此方法具備冪等性，可安全重複呼叫。
func (b *Broker) Close() {
	b.closeOnce.Do(func() {
		close(b.done)
	})
}

// Publish 廣播事件給所有訂閱者（非阻塞，避免單一慢速客戶端拖慢整個系統）。
func (b *Broker) Publish(eventType string, data any) {
	b.publishFiltered(eventType, data, func(sseSubscriber) bool { return true })
}

// PublishToAdmins 僅將節點狀態等系統基礎設施事件推送給管理員訂閱者，避免跨角色資訊洩漏。
func (b *Broker) PublishToAdmins(eventType string, data any) {
	b.publishFiltered(eventType, data, func(sub sseSubscriber) bool { return sub.isAdmin })
}

// PublishToUser 僅將個人上傳進度等事件推送給指定使用者（或管理員）。
func (b *Broker) PublishToUser(userID, eventType string, data any) {
	b.publishFiltered(eventType, data, func(sub sseSubscriber) bool {
		return sub.isAdmin || (userID != "" && sub.userID == userID)
	})
}

func (b *Broker) publishFiltered(eventType string, data any, match func(sseSubscriber) bool) {
	ev := Event{
		Type:      eventType,
		Timestamp: time.Now().UTC().Unix(),
		Data:      data,
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch, sub := range b.clients {
		if !match(sub) {
			continue
		}
		select {
		case ch <- ev:
		default:
		}
	}
}

// ServeHTTP 處理 GET /api/v1/events SSE 長連線（未綁定身分時預設為匿名／唯系統測試使用）。
func (b *Broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b.ServeUserHTTP(w, r, "", false)
}

// ServeUserHTTP 處理已驗證使用者的 SSE 訂閱連線，綁定使用者 ID 與管理員角色以隔離事件推送。
func (b *Broker) ServeUserHTTP(w http.ResponseWriter, r *http.Request, userID string, isAdmin bool) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "伺服器不支援串流回應", http.StatusInternalServerError)
		return
	}

	// 若伺服器已進入關機流程，拒絕建立新的 SSE 長連線
	select {
	case <-b.done:
		return
	default:
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := make(chan Event, sseClientBufferSize)
	b.mu.Lock()
	b.clients[ch] = sseSubscriber{userID: userID, isAdmin: isAdmin}
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		delete(b.clients, ch)
		b.mu.Unlock()
		close(ch)
	}()

	// 送出初始連線確認事件
	_, _ = fmt.Fprintf(w, "event: connected\ndata: {\"status\":\"ok\"}\n\n")
	flusher.Flush()

	keepAlive := time.NewTicker(sseKeepAliveInterval)
	defer keepAlive.Stop()

	for {
		select {
		case <-b.done:
			// 伺服器安全關機時主動結束串流，讓 http.Server.Shutdown 能即時完成
			return
		case <-r.Context().Done():
			return
		case <-keepAlive.C:
			_, _ = fmt.Fprintf(w, ": ping %d\n\n", time.Now().UTC().Unix())
			flusher.Flush()
		case ev := <-ch:
			raw, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, string(raw))
			flusher.Flush()
		}
	}
}
