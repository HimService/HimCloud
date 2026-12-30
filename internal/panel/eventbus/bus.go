package eventbus

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

const defaultAsyncHandlerTimeout = 15 * time.Second

// Handler 為事件訂閱處理函式。
type Handler func(ctx context.Context, ev Event)

type subscription struct {
	id      uint64
	topic   string
	handler Handler
}

// Bus 為 Panel 內部統一的領域事件匯流排，負責將業務事件非同步派發給訂閱者（包含插件系統）。
// 設計上與現有 SSE Broker（前端即時推播）職責分離，避免慢速訂閱者拖慢主請求。
type Bus struct {
	mu      sync.RWMutex
	subs    map[string][]subscription
	nextID  atomic.Uint64
	closed  atomic.Bool
	timeout time.Duration
	logger  *slog.Logger
	wg      sync.WaitGroup
}

// New 建立新的領域事件匯流排。
func New(logger *slog.Logger) *Bus {
	if logger == nil {
		logger = slog.Default()
	}
	return &Bus{
		subs:    make(map[string][]subscription),
		timeout: defaultAsyncHandlerTimeout,
		logger:  logger,
	}
}

// Subscribe 訂閱指定事件主題（支援 "*" 萬用訂閱），回傳取消訂閱函式。
func (b *Bus) Subscribe(topic string, handler Handler) func() {
	if topic == "" || handler == nil {
		return func() {}
	}
	id := b.nextID.Add(1)
	b.mu.Lock()
	b.subs[topic] = append(b.subs[topic], subscription{
		id:      id,
		topic:   topic,
		handler: handler,
	})
	b.mu.Unlock()

	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		list := b.subs[topic]
		for i, item := range list {
			if item.id == id {
				b.subs[topic] = append(list[:i], list[i+1:]...)
				break
			}
		}
		if len(b.subs[topic]) == 0 {
			delete(b.subs, topic)
		}
	}
}

// PublishAsync 以非阻塞方式將事件派發給所有符合的訂閱者。
// 每個訂閱者皆在獨立 goroutine 與逾時保護下執行，並攔截 panic 防止影響主服務。
func (b *Bus) PublishAsync(ev Event) {
	if b.closed.Load() || ev.Topic == "" {
		return
	}
	if ev.ID == "" {
		ev.ID = uuid.NewString()
	}
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}

	handlers := b.matchHandlers(ev.Topic)
	if len(handlers) == 0 {
		return
	}

	for _, h := range handlers {
		handler := h
		b.wg.Add(1)
		go func() {
			defer b.wg.Done()
			defer func() {
				if r := recover(); r != nil {
					b.logger.Error("事件訂閱者發生 panic，已隔離攔截",
						"topic", ev.Topic,
						"event_id", ev.ID,
						"panic", r,
					)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), b.timeout)
			defer cancel()
			handler(ctx, ev)
		}()
	}
}

func (b *Bus) matchHandlers(topic string) []Handler {
	b.mu.RLock()
	defer b.mu.RUnlock()

	exact := b.subs[topic]
	wild := b.subs[TopicWildcard]
	if len(exact) == 0 && len(wild) == 0 {
		return nil
	}
	out := make([]Handler, 0, len(exact)+len(wild))
	for _, s := range exact {
		out = append(out, s.handler)
	}
	if topic != TopicWildcard {
		for _, s := range wild {
			out = append(out, s.handler)
		}
	}
	return out
}

// Close 停止接收新事件並等待所有進行中的非同步派發完成。
func (b *Bus) Close() {
	b.closed.Store(true)
	b.wg.Wait()
}
