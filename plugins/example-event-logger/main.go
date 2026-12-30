package main

import (
	"fmt"
	"sync"

	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
	"github.com/mycloud/mycloud/pkg/pluginsdk"
)

// 官方示範插件：使用 pkg/pluginsdk 僅約 50 行即可完整訂閱事件、讀寫隔離 KV、回應自訂動作與設定熱更新。
func main() {
	app := pluginsdk.New("1.0.0")

	var (
		mu         sync.Mutex
		eventCount int64
		lastTopic  string
	)

	app.OnEvent(func(ev pluginrpc.EventParams) error {
		mu.Lock()
		eventCount++
		count := eventCount
		lastTopic = ev.Topic
		mu.Unlock()

		prefix := app.ConfigString("log_prefix", "[ExampleLogger]")
		_ = app.KVSet("event_count", count)
		_ = app.Log("info", fmt.Sprintf("%s 收到事件 %s（累計 %d 筆）", prefix, ev.Topic, count), map[string]any{
			"resource_id": ev.ResourceID,
		})
		return nil
	})

	app.OnAction("stats", func(_ pluginrpc.ActionInvokeParams) (pluginrpc.ActionInvokeResult, error) {
		mu.Lock()
		count := eventCount
		topic := lastTopic
		mu.Unlock()

		prefix := app.ConfigString("log_prefix", "[ExampleLogger]")
		return pluginrpc.ActionInvokeResult{
			OK:      true,
			Message: fmt.Sprintf("%s 目前累計事件 %d 筆", prefix, count),
			Data: map[string]any{
				"event_count": count,
				"last_topic":  topic,
				"log_prefix":  prefix,
			},
		}, nil
	})

	_ = app.Run()
}
