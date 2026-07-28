// Package heartbeat sends a low-frequency usage message after Codex has been
// quiet on Feishu for a configured interval.
package heartbeat

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hellolib/agent-notify/internal/notify"
	"github.com/hellolib/agent-notify/internal/state"
)

const (
	DefaultInterval = 30 * time.Minute
	quietStartHour  = 1
	quietEndHour    = 8
	heartbeatKey    = "codex:usage_heartbeat:usage-heartbeat:feishu"
)

type Status string

const (
	StatusNoHistory   Status = "no_history"
	StatusRecent      Status = "recent"
	StatusQuietHours  Status = "quiet_hours"
	StatusAgentActive Status = "agent_active"
	StatusWouldSend   Status = "would_send"
	StatusSent        Status = "sent"
)

type Result struct {
	Status     Status
	LastSentAt time.Time
}

type Service struct {
	store           *state.Store
	sender          notify.Sender
	interval        time.Duration
	now             func() time.Time
	activityChecker ActivityChecker
}

// WithActivityChecker 为服务附加 Codex 活动检查；检测到近期活动时不发送心跳。
func (s *Service) WithActivityChecker(checker ActivityChecker) *Service {
	s.activityChecker = checker
	return s
}

func NewService(store *state.Store, sender notify.Sender, interval time.Duration) *Service {
	if interval <= 0 {
		interval = DefaultInterval
	}
	return &Service{
		store:    store,
		sender:   sender,
		interval: interval,
		now:      time.Now,
	}
}

func (s *Service) Run(ctx context.Context, dryRun bool) (Result, error) {
	if s.store == nil {
		return Result{}, errors.New("heartbeat state store is required")
	}
	if s.sender == nil {
		return Result{}, errors.New("heartbeat sender is required")
	}

	now := s.now()
	lastSentAt, found, err := s.store.LatestSent("codex", "feishu")
	if err != nil {
		return Result{}, err
	}
	if !found {
		return Result{Status: StatusNoHistory}, nil
	}
	if isQuietHours(now) {
		return Result{Status: StatusQuietHours, LastSentAt: lastSentAt}, nil
	}
	if s.activityChecker != nil && s.activityChecker.HasRecentActivity(now, s.interval) {
		return Result{Status: StatusAgentActive, LastSentAt: lastSentAt}, nil
	}
	if now.Before(lastSentAt) || now.Sub(lastSentAt) < s.interval {
		return Result{Status: StatusRecent, LastSentAt: lastSentAt}, nil
	}
	if dryRun {
		return Result{Status: StatusWouldSend, LastSentAt: lastSentAt}, nil
	}

	allowed, err := s.store.ReserveSend(heartbeatKey, s.interval, now)
	if err != nil {
		return Result{}, err
	}
	if !allowed {
		return Result{Status: StatusRecent, LastSentAt: lastSentAt}, nil
	}

	// Re-read after the reservation so a normal Codex notification that won the
	// race suppresses this heartbeat before it is sent.
	lastSentAt, found, err = s.store.LatestSent("codex", "feishu")
	if err != nil {
		_ = s.store.ClearReservation(heartbeatKey)
		return Result{}, err
	}
	if !found || now.Before(lastSentAt) || now.Sub(lastSentAt) < s.interval {
		_ = s.store.ClearReservation(heartbeatKey)
		return Result{Status: StatusRecent, LastSentAt: lastSentAt}, nil
	}

	msg := usageMessage(lastSentAt, s.interval)
	if err := s.sender.Send(ctx, msg); err != nil {
		_ = s.store.ClearReservation(heartbeatKey)
		return Result{Status: StatusWouldSend, LastSentAt: lastSentAt}, err
	}
	if err := s.store.MarkSent(heartbeatKey, s.interval, now); err != nil {
		return Result{Status: StatusSent, LastSentAt: lastSentAt}, err
	}

	return Result{Status: StatusSent, LastSentAt: lastSentAt}, nil
}

func isQuietHours(now time.Time) bool {
	hour := now.Local().Hour()
	return hour >= quietStartHour && hour < quietEndHour
}

func usageMessage(lastSentAt time.Time, interval time.Duration) notify.Message {
	minutes := int(interval.Round(time.Minute).Minutes())
	return notify.Message{
		Agent:     "codex",
		Event:     "usage_heartbeat",
		SessionID: "usage-heartbeat",
		Title:     "Codex 使用率消息",
		Body: fmt.Sprintf(
			"过去 %d 分钟没有新的 Codex 飞书通知。\n上一次发送时间：%s\n\n这是使用率消息。",
			minutes,
			lastSentAt.Local().Format("2006-01-02 15:04:05"),
		),
	}
}
