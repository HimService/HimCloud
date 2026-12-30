package ratelimit

import (
	"context"
	"io"
	"sync"
	"time"
)

// Bucket 為輕量純 Go Token Bucket 限速器，用於控制單一上下載串流的 MB/s 速率。
type Bucket struct {
	mu         sync.Mutex
	rateBps    int64
	tokens     int64
	burst      int64
	lastRefill time.Time
}

// NewBucket 建立指定位元組/秒上限的限速器（rateBps <= 0 代表不限速）。
func NewBucket(rateBps int64) *Bucket {
	if rateBps <= 0 {
		return nil
	}
	burst := rateBps
	if burst < 64*1024 {
		burst = 64 * 1024
	}
	return &Bucket{
		rateBps:    rateBps,
		tokens:     burst,
		burst:      burst,
		lastRefill: time.Now(),
	}
}

// Wait 阻塞直到取得足夠的位元組配額或 ctx 被取消。
func (b *Bucket) Wait(ctx context.Context, n int64) error {
	if b == nil || n <= 0 {
		return nil
	}
	for {
		b.mu.Lock()
		now := time.Now()
		elapsed := now.Sub(b.lastRefill).Seconds()
		if elapsed > 0 {
			added := int64(elapsed * float64(b.rateBps))
			if added > 0 {
				b.tokens += added
				if b.tokens > b.burst {
					b.tokens = b.burst
				}
				b.lastRefill = now
			}
		}

		if b.tokens >= n {
			b.tokens -= n
			b.mu.Unlock()
			return nil
		}

		deficit := n - b.tokens
		waitDur := time.Duration(float64(deficit)/float64(b.rateBps)*float64(time.Second)) + time.Millisecond
		b.mu.Unlock()

		timer := time.NewTimer(waitDur)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Reader 包裝 io.Reader 以限制讀取速度。
type Reader struct {
	ctx    context.Context
	r      io.Reader
	bucket *Bucket
}

// NewReader 建立限速讀取器。
func NewReader(ctx context.Context, r io.Reader, rateBps int64) io.Reader {
	if rateBps <= 0 {
		return r
	}
	return &Reader{ctx: ctx, r: r, bucket: NewBucket(rateBps)}
}

func (r *Reader) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		if wErr := r.bucket.Wait(r.ctx, int64(n)); wErr != nil {
			return n, wErr
		}
	}
	return n, err
}
