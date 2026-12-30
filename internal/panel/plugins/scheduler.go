package plugins

import (
	"context"
	"strings"
	"time"

	"github.com/mycloud/mycloud/internal/shared/pluginrpc"
)

const (
	pluginSchedulerTick        = 10 * time.Second
	minPluginScheduleInterval  = 10 * time.Second
)

// runSchedulerLoop 定期檢查執行中插件所宣告的排程任務（支援 "@every 5m" 與每日 "HH:MM"）。
func (m *Manager) runSchedulerLoop(ctx context.Context) {
	ticker := time.NewTicker(pluginSchedulerTick)
	defer ticker.Stop()

	lastRun := make(map[string]time.Time)
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			m.tickSchedules(ctx, now.UTC(), lastRun)
		}
	}
}

func (m *Manager) tickSchedules(ctx context.Context, now time.Time, lastRun map[string]time.Time) {
	type dueJob struct {
		pluginID   string
		scheduleID string
		rt         Runtime
	}

	m.mu.RLock()
	var due []dueJob
	for _, mp := range m.plugins {
		if mp.status != StatusRunning || mp.manifest == nil || mp.rt == nil || !mp.rt.Alive() {
			continue
		}
		for _, sc := range mp.manifest.Extensions.Schedules {
			if strings.TrimSpace(sc.ID) == "" || strings.TrimSpace(sc.Schedule) == "" {
				continue
			}
			key := mp.id + "::" + sc.ID
			if shouldFireSchedule(sc.Schedule, now, lastRun[key]) {
				lastRun[key] = now
				due = append(due, dueJob{
					pluginID:   mp.id,
					scheduleID: sc.ID,
					rt:         mp.rt,
				})
			}
		}
	}
	m.mu.RUnlock()

	for _, job := range due {
		j := job
		go func() {
			callCtx, cancel := context.WithTimeout(ctx, m.callTimeout())
			defer cancel()
			if err := j.rt.Call(callCtx, pluginrpc.MethodScheduleTrigger, pluginrpc.ScheduleTriggerParams{
				ScheduleID:  j.scheduleID,
				TriggeredAt: now.Unix(),
			}, nil); err != nil {
				m.recordPluginError(j.pluginID)
				m.appendLog(j.pluginID, "warn", "lifecycle", "排程任務執行失敗 ("+j.scheduleID+"): "+err.Error(), nil)
			}
		}()
	}
}

// shouldFireSchedule 判斷排程表達式是否到期（支援 "@every <duration>" 與每日 UTC/本地 "HH:MM"）。
func shouldFireSchedule(expr string, now, last time.Time) bool {
	expr = strings.TrimSpace(expr)
	if strings.HasPrefix(expr, "@every ") {
		dur, err := time.ParseDuration(strings.TrimSpace(strings.TrimPrefix(expr, "@every ")))
		if err != nil || dur <= 0 {
			return false
		}
		if dur < minPluginScheduleInterval {
			dur = minPluginScheduleInterval
		}
		return last.IsZero() || now.Sub(last) >= dur
	}
	// 每日固定時間格式 "HH:MM"（依伺服器本地時區比對，同一分鐘僅觸發一次）
	if len(expr) == 5 && expr[2] == ':' {
		localNow := now.Local()
		if localNow.Format("15:04") == expr {
			if last.IsZero() || last.Local().Format("2006-01-02 15:04") != localNow.Format("2006-01-02 15:04") {
				return true
			}
		}
	}
	return false
}
