package eventbus

import (
	"context"
	"sync/atomic"
	"testing"
	"time"
)

func TestBusPublishAndUnsubscribe(t *testing.T) {
	bus := New(nil)
	defer bus.Close()

	var exactCount atomic.Int32
	var wildCount atomic.Int32

	unsubExact := bus.Subscribe(TopicFileUploaded, func(_ context.Context, ev Event) {
		if ev.Topic == TopicFileUploaded {
			exactCount.Add(1)
		}
	})
	bus.Subscribe(TopicWildcard, func(_ context.Context, _ Event) {
		wildCount.Add(1)
	})

	bus.PublishAsync(Event{Topic: TopicFileUploaded, ResourceID: "f1"})
	bus.PublishAsync(Event{Topic: TopicFileDeleted, ResourceID: "f2"})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if exactCount.Load() == 1 && wildCount.Load() == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if exactCount.Load() != 1 || wildCount.Load() != 2 {
		t.Fatalf("預期 exact=1, wild=2，實際 exact=%d, wild=%d", exactCount.Load(), wildCount.Load())
	}

	unsubExact()
	bus.PublishAsync(Event{Topic: TopicFileUploaded, ResourceID: "f3"})
	time.Sleep(50 * time.Millisecond)
	if exactCount.Load() != 1 {
		t.Fatalf("取消訂閱後不應再收到事件，實際 exact=%d", exactCount.Load())
	}
}

func TestBusIsolatesSubscriberPanic(t *testing.T) {
	bus := New(nil)
	defer bus.Close()

	var okCount atomic.Int32
	bus.Subscribe(TopicUserLoggedIn, func(_ context.Context, _ Event) {
		panic("simulated subscriber crash")
	})
	bus.Subscribe(TopicUserLoggedIn, func(_ context.Context, _ Event) {
		okCount.Add(1)
	})

	bus.PublishAsync(Event{Topic: TopicUserLoggedIn, ActorID: "u1"})
	bus.Close()

	if okCount.Load() != 1 {
		t.Fatalf("單一訂閱者 panic 不應影響其他訂閱者，實際 okCount=%d", okCount.Load())
	}
}
