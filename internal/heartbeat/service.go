// Package heartbeat 为 Codex 提供空闲使用率和长任务进度的低频飞书提醒。
package heartbeat

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hellolib/agent-notify/internal/notify"
	"github.com/hellolib/agent-notify/internal/state"
)

const (
	DefaultInterval      = 30 * time.Minute
	TaskProgressInterval = 10 * time.Minute
	quietStartHour       = 1
	quietEndHour         = 8
	heartbeatKey         = "codex:usage_heartbeat:usage-heartbeat:feishu"
)

type Status string

const (
	StatusNoHistory       Status = "no_history"
	StatusRecent          Status = "recent"
	StatusQuietHours      Status = "quiet_hours"
	StatusAgentActive     Status = "agent_active"
	StatusActivityUnknown Status = "activity_unknown"
	StatusTaskActive      Status = "task_active"
	StatusTaskWouldSend   Status = "task_would_send"
	StatusTaskSent        Status = "task_sent"
	StatusWouldSend       Status = "would_send"
	StatusSent            Status = "sent"
)

type Result struct {
	Status          Status
	LastSentAt      time.Time
	ActiveTurnCount int
}

type Service struct {
	store           *state.Store
	sender          notify.Sender
	interval        time.Duration
	now             func() time.Time
	activityChecker ActivityChecker
}

// WithActivityChecker 为服务附加 Codex 活动检查；它仅抑制空闲使用率消息。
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
	activeTurns, err := s.store.ActiveTurns("codex", now)
	if err != nil {
		return Result{}, err
	}
	if len(activeTurns) > 0 {
		return s.runTaskProgress(ctx, activeTurns, now, dryRun)
	}
	if isQuietHours(now) {
		return Result{Status: StatusQuietHours}, nil
	}
	return s.runUsageHeartbeat(ctx, now, dryRun)
}

func (s *Service) runUsageHeartbeat(ctx context.Context, now time.Time, dryRun bool) (Result, error) {
	if s.activityChecker == nil {
		return Result{Status: StatusActivityUnknown}, nil
	}
	if s.activityChecker.HasRecentActivity(now, s.interval) {
		return Result{Status: StatusAgentActive}, nil
	}

	lastSentAt, found, err := s.store.LatestSentForKey(heartbeatKey)
	if err != nil {
		return Result{}, err
	}
	if found && (now.Before(lastSentAt) || now.Sub(lastSentAt) < s.interval) {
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

	// Re-check the authoritative signal after reserving. A session file that
	// changed during this short race means the 30-minute quiet condition no
	// longer holds, so the heartbeat must not be sent.
	if s.activityChecker.HasRecentActivity(now, s.interval) {
		_ = s.store.ClearReservation(heartbeatKey)
		return Result{Status: StatusAgentActive}, nil
	}

	// Re-read the heartbeat's own cooldown after reserving. Normal Codex
	// notifications deliberately do not affect the idle-file criterion.
	lastSentAt, found, err = s.store.LatestSentForKey(heartbeatKey)
	if err != nil {
		_ = s.store.ClearReservation(heartbeatKey)
		return Result{}, err
	}
	if found && (now.Before(lastSentAt) || now.Sub(lastSentAt) < s.interval) {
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

func (s *Service) runTaskProgress(ctx context.Context, turns []state.ActiveTurn, now time.Time, dryRun bool) (Result, error) {
	candidates := make([]state.ActiveTurn, 0, len(turns))
	for _, turn := range turns {
		if taskProgressDue(turn, now) {
			candidates = append(candidates, turn)
		}
	}
	if len(candidates) == 0 {
		return Result{Status: StatusTaskActive, ActiveTurnCount: len(turns)}, nil
	}

	if dryRun {
		due := 0
		for _, turn := range candidates {
			allowed, err := s.store.ShouldSend(taskProgressKey(turn.SessionID), TaskProgressInterval, now)
			if err != nil {
				return Result{}, err
			}
			if allowed {
				due++
			}
		}
		if due == 0 {
			return Result{Status: StatusTaskActive, ActiveTurnCount: len(turns)}, nil
		}
		return Result{Status: StatusTaskWouldSend, ActiveTurnCount: due}, nil
	}

	reserved := make([]state.ActiveTurn, 0, len(candidates))
	for _, turn := range candidates {
		allowed, err := s.store.ReserveSend(taskProgressKey(turn.SessionID), TaskProgressInterval, now)
		if err != nil {
			for _, pending := range reserved {
				_ = s.store.ClearReservation(taskProgressKey(pending.SessionID))
			}
			return Result{Status: StatusTaskWouldSend, ActiveTurnCount: len(reserved)}, err
		}
		if allowed {
			reserved = append(reserved, turn)
		}
	}
	if len(reserved) == 0 {
		return Result{Status: StatusTaskActive, ActiveTurnCount: len(turns)}, nil
	}

	activeNow, err := s.store.ActiveTurns("codex", now)
	if err != nil {
		for _, pending := range reserved {
			_ = s.store.ClearReservation(taskProgressKey(pending.SessionID))
		}
		return Result{}, err
	}
	latestBySession := make(map[string]state.ActiveTurn, len(activeNow))
	for _, turn := range activeNow {
		latestBySession[turn.SessionID] = turn
	}
	valid := reserved[:0]
	for _, turn := range reserved {
		latest, found := latestBySession[turn.SessionID]
		if found && latest.StartedAt.Equal(turn.StartedAt) {
			valid = append(valid, turn)
			continue
		}
		_ = s.store.ClearReservation(taskProgressKey(turn.SessionID))
	}
	reserved = valid
	if len(reserved) == 0 {
		return Result{Status: StatusTaskActive, ActiveTurnCount: len(activeNow)}, nil
	}

	if err := s.sender.Send(ctx, taskProgressMessage(reserved, now)); err != nil {
		for _, pending := range reserved {
			_ = s.store.ClearReservation(taskProgressKey(pending.SessionID))
		}
		return Result{Status: StatusTaskWouldSend, ActiveTurnCount: len(reserved)}, err
	}
	for _, turn := range reserved {
		if err := s.store.MarkSent(taskProgressKey(turn.SessionID), TaskProgressInterval, now); err != nil {
			_ = s.store.ClearReservation(taskProgressKey(turn.SessionID))
			return Result{Status: StatusTaskSent, ActiveTurnCount: len(reserved)}, err
		}
	}
	return Result{Status: StatusTaskSent, ActiveTurnCount: len(reserved)}, nil
}

func isQuietHours(now time.Time) bool {
	hour := now.Local().Hour()
	return hour >= quietStartHour && hour < quietEndHour
}

func usageMessage(lastSentAt time.Time, interval time.Duration) notify.Message {
	minutes := int(interval.Round(time.Minute).Minutes())
	previous := "尚未发送"
	if !lastSentAt.IsZero() {
		previous = lastSentAt.Local().Format("2006-01-02 15:04:05")
	}
	return notify.Message{
		Agent:     "codex",
		Event:     "usage_heartbeat",
		SessionID: "usage-heartbeat",
		Title:     "Codex 使用率消息",
		Body: fmt.Sprintf(
			"过去 %d 分钟没有 Codex 会话文件更新。\n上一次使用率消息发送时间：%s\n\n这是使用率消息。",
			minutes,
			previous,
		),
	}
}

func taskProgressDue(turn state.ActiveTurn, now time.Time) bool {
	return !turn.StartedAt.IsZero() && !now.Before(turn.StartedAt.Add(TaskProgressInterval))
}

func taskProgressKey(sessionID string) string {
	return "codex:task_progress:" + sessionID + ":feishu"
}

func taskProgressMessage(turns []state.ActiveTurn, now time.Time) notify.Message {
	title := "Codex 任务仍在处理"
	lines := []string{"任务仍在运行，尚未收到本轮完成通知。"}
	if len(turns) > 1 {
		title = fmt.Sprintf("Codex 有 %d 个任务仍在处理", len(turns))
		lines = append(lines, "")
	}
	for index, turn := range turns {
		if len(turns) > 1 {
			lines = append(lines, fmt.Sprintf("%d. 会话：%s", index+1, shortSessionID(turn.SessionID)))
		} else {
			lines = append(lines, "会话："+shortSessionID(turn.SessionID))
		}
		lines = append(lines, "已运行："+elapsedTurn(turn.StartedAt, now))
	}
	return notify.Message{
		Agent:     "codex",
		Event:     "task_progress",
		SessionID: "task-progress",
		Title:     title,
		Body:      strings.Join(lines, "\n"),
	}
}

func elapsedTurn(startedAt, now time.Time) string {
	duration := now.Sub(startedAt)
	if duration < 0 {
		duration = 0
	}
	duration = duration.Truncate(time.Minute)
	if duration >= time.Hour {
		return fmt.Sprintf("%d 小时 %d 分钟", int(duration.Hours()), int(duration.Minutes())%60)
	}
	return fmt.Sprintf("%d 分钟", int(duration.Minutes()))
}

func shortSessionID(sessionID string) string {
	sessionID = strings.TrimSpace(sessionID)
	if len(sessionID) <= 12 {
		return sessionID
	}
	return sessionID[:12] + "..."
}
