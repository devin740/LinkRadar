package web

import (
	"time"

	"github.com/devin740/LinkRadar/internal/metrics"
)

type sourceProgress struct {
	Level, Text string
	Next        *time.Time
}

// Configuration and scheduling are live. The dashboard's health snapshot
// can be missing on first load or predate a pause, restart or cooldown.
func (s SourceRow) Progress(paused bool, health metrics.SourceHealth) sourceProgress {
	p := sourceProgress{Level: metrics.Idle}
	if !s.Enabled {
		p.Text = "已停用"
		return p
	}
	if paused {
		p.Text = "采集已暂停"
		return p
	}
	now := time.Now()
	if s.NextRun.After(now) {
		p.Next = &s.NextRun
	}
	switch {
	case s.CooldownUntil != nil && s.CooldownUntil.After(now):
		p.Level, p.Text = metrics.Warning, "冷却中"
		if p.Next == nil || s.CooldownUntil.After(*p.Next) {
			p.Next = s.CooldownUntil
		}
	case s.Status == "error":
		p.Level, p.Text = metrics.Serious, "异常"
	case s.Status == "degraded":
		p.Level, p.Text = metrics.Warning, "部分降级"
	case s.LastRun == nil:
		p.Text = "等待首次运行"
	case health.Enabled && health.LevelText != "":
		p.Level, p.Text = health.Level, health.LevelText
	default:
		p.Text = "已启用"
	}
	return p
}
