package ratelimit

import (
	"context"
	"io"
	"sync"
	"time"
)

// A file occupies one slot even when several chunks are uploaded concurrently.
type AccountLimits struct {
	mu    sync.Mutex
	users map[string]*account
}
type account struct {
	files  map[string]int
	bucket *Bucket
	rate   int64
	idle   *time.Timer
}

func (l *AccountLimits) Acquire(ctx context.Context, r io.Reader, user, file string, maxFiles int, rate int64) (io.Reader, func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.users == nil {
		l.users = make(map[string]*account)
	}
	a := l.users[user]
	if a == nil {
		a = &account{files: make(map[string]int)}
		l.users[user] = a
	}
	if maxFiles > 0 && a.files[file] == 0 && len(a.files) >= maxFiles {
		return nil, nil
	}
	if a.idle != nil {
		a.idle.Stop()
		a.idle = nil
	}
	if a.rate != rate {
		a.bucket = NewBucket(rate)
		a.rate = rate
	}
	a.files[file]++
	if a.bucket != nil {
		r = &Reader{ctx: ctx, r: r, bucket: a.bucket}
	}
	return r, func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		a.files[file]--
		if a.files[file] == 0 {
			delete(a.files, file)
		}
		if len(a.files) == 0 {
			var timer *time.Timer
			timer = time.AfterFunc(time.Minute, func() {
				l.mu.Lock()
				defer l.mu.Unlock()
				if a.idle == timer {
					delete(l.users, user)
				}
			})
			a.idle = timer
		}
	}
}
