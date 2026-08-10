package heartbeat

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hellolib/agent-notify/internal/notify"
	"github.com/hellolib/agent-notify/internal/state"
)

type fakeSender struct {
	calls int
	msg   notify.Message
	err   error
}

func (s *fakeSender) Name() string { return "feishu" }

func (s *fakeSender) Send(_ context.Context, msg notify.Message) error {
	s.calls++
	s.msg = msg
	return s.err
}

func quietActivityChecker() ActivityChecker {
	return ActivityCheckerFunc(func(time.Time, time.Duration) bool { return false })
}

func TestRunSendsWhenSessionFilesAreQuietWithoutPriorHeartbeat(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusSent {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusSent)
	}
	if sender.calls != 1 || !strings.Contains(sender.msg.Body, "尚未发送") {
		t.Fatalf("sender = calls:%d msg:%#v", sender.calls, sender.msg)
	}
}

func TestRunIgnoresRecentCodexFeishuDeliveryWhenSessionFilesAreQuiet(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 27, 12, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-29 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusSent {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusSent)
	}
	if sender.calls != 1 {
		t.Fatalf("sender.calls = %d, want 1", sender.calls)
	}
}

func TestRunSkipsDuringQuietHoursWithoutSendingOrRecording(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 28, 1, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-2 * time.Hour)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusQuietHours {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusQuietHours)
	}
	if sender.calls != 0 {
		t.Fatalf("sender.calls = %d, want 0", sender.calls)
	}
	got, found, err := store.LatestSent("codex", "feishu")
	if err != nil {
		t.Fatal(err)
	}
	if !found || !got.Equal(lastSentAt) {
		t.Fatalf("LatestSent() = (%v, %v), want (%v, true)", got, found, lastSentAt)
	}
}

func TestRunResumesAtQuietHoursEnd(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 28, 8, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-31 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusSent {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusSent)
	}
	if sender.calls != 1 {
		t.Fatalf("sender.calls = %d, want 1", sender.calls)
	}
}

func TestRunSkipsWhileCodexTranscriptIsActive(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 28, 12, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-31 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(ActivityCheckerFunc(func(gotNow time.Time, window time.Duration) bool {
		return gotNow.Equal(now) && window == 30*time.Minute
	}))
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusAgentActive {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusAgentActive)
	}
	if sender.calls != 0 {
		t.Fatalf("sender.calls = %d, want 0", sender.calls)
	}
}

func TestRunSendsTaskProgressAfterTenMinutesWithoutPriorDelivery(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 8, 6, 12, 10, 0, 0, time.Local)
	if err := store.StartActiveTurn("codex", "session-a", "turn-a", now.Add(-TaskProgressInterval)); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, DefaultInterval)
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusTaskSent || result.ActiveTurnCount != 1 {
		t.Fatalf("Run() result = %#v, want one sent task progress", result)
	}
	if sender.calls != 1 || sender.msg.Event != "task_progress" {
		t.Fatalf("sender = calls:%d msg:%#v", sender.calls, sender.msg)
	}
	if !strings.Contains(sender.msg.Body, "session-a") || !strings.Contains(sender.msg.Body, "10 分钟") {
		t.Fatalf("task progress body = %q", sender.msg.Body)
	}
}

func TestRunSendsTaskProgressDuringQuietHours(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 8, 7, 1, 10, 0, 0, time.Local)
	if err := store.StartActiveTurn("codex", "session-a", "turn-a", now.Add(-TaskProgressInterval)); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, DefaultInterval)
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusTaskSent || sender.calls != 1 {
		t.Fatalf("Run() result=%#v calls=%d, want one task progress update", result, sender.calls)
	}
}

func TestRunTaskProgressRepeatsEveryTenMinutes(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	startedAt := time.Date(2026, 8, 6, 12, 0, 0, 0, time.Local)
	if err := store.StartActiveTurn("codex", "session-a", "turn-a", startedAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, DefaultInterval)

	now := startedAt.Add(9*time.Minute + 59*time.Second)
	service.now = func() time.Time { return now }
	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusTaskActive || sender.calls != 0 {
		t.Fatalf("before interval result=%#v calls=%d", result, sender.calls)
	}

	now = startedAt.Add(TaskProgressInterval)
	result, err = service.Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusTaskSent || sender.calls != 1 {
		t.Fatalf("first progress result=%#v calls=%d", result, sender.calls)
	}

	now = now.Add(9*time.Minute + 59*time.Second)
	result, err = service.Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusTaskActive || sender.calls != 1 {
		t.Fatalf("within repeat interval result=%#v calls=%d", result, sender.calls)
	}

	now = now.Add(time.Second)
	result, err = service.Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusTaskSent || sender.calls != 2 {
		t.Fatalf("second progress result=%#v calls=%d", result, sender.calls)
	}
}

func TestRunAggregatesDueTaskProgressAndSuppressesUsageHeartbeat(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 8, 6, 12, 20, 0, 0, time.Local)
	if err := store.MarkSent("codex:run_completed:old:feishu", DefaultInterval, now.Add(-DefaultInterval-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.StartActiveTurn("codex", "session-a", "turn-a", now.Add(-TaskProgressInterval)); err != nil {
		t.Fatal(err)
	}
	if err := store.StartActiveTurn("codex", "session-b", "turn-b", now.Add(-2*TaskProgressInterval)); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, DefaultInterval)
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusTaskSent || result.ActiveTurnCount != 2 || sender.calls != 1 {
		t.Fatalf("Run() result=%#v calls=%d", result, sender.calls)
	}
	if !strings.Contains(sender.msg.Title, "2 个任务") || !strings.Contains(sender.msg.Body, "session-a") || !strings.Contains(sender.msg.Body, "session-b") {
		t.Fatalf("aggregated task message = %#v", sender.msg)
	}
}

func TestRunRetriesTaskProgressAfterSendFailure(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 8, 6, 12, 10, 0, 0, time.Local)
	if err := store.StartActiveTurn("codex", "session-a", "turn-a", now.Add(-TaskProgressInterval)); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{err: errors.New("network unavailable")}
	service := NewService(store, sender, DefaultInterval)
	service.now = func() time.Time { return now }

	if _, err := service.Run(context.Background(), false); err == nil {
		t.Fatal("Run() error = nil, want send error")
	}
	sender.err = nil
	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusTaskSent || sender.calls != 2 {
		t.Fatalf("retry result=%#v calls=%d", result, sender.calls)
	}
}

func TestHasRecentTranscriptActivity(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
	oldPath := filepath.Join(root, "old.jsonl")
	if err := os.WriteFile(oldPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := now.Add(-31 * time.Minute)
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	if hasRecentTranscriptActivity(root, now.Add(-30*time.Minute)) {
		t.Fatal("old transcript was treated as recent")
	}

	recentPath := filepath.Join(root, "recent.jsonl")
	if err := os.WriteFile(recentPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	recentTime := now.Add(-29 * time.Minute)
	if err := os.Chtimes(recentPath, recentTime, recentTime); err != nil {
		t.Fatal(err)
	}
	if !hasRecentTranscriptActivity(root, now.Add(-30*time.Minute)) {
		t.Fatal("recent transcript was not detected")
	}
}

func TestHasRecentTranscriptActivityFailsClosedWithoutSessionFiles(t *testing.T) {
	now := time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)
	if !hasRecentTranscriptActivity(filepath.Join(t.TempDir(), "missing"), now.Add(-30*time.Minute)) {
		t.Fatal("missing session root was treated as quiet")
	}
	if !hasRecentTranscriptActivity(t.TempDir(), now.Add(-30*time.Minute)) {
		t.Fatal("empty session root was treated as quiet")
	}
}

func TestRunSendsAfterThirtyMinutesAndRecordsHeartbeat(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 27, 12, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-30 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusSent {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusSent)
	}
	if sender.calls != 1 {
		t.Fatalf("sender.calls = %d, want 1", sender.calls)
	}
	if sender.msg.Event != "usage_heartbeat" {
		t.Fatalf("message event = %q, want usage_heartbeat", sender.msg.Event)
	}
	if !strings.Contains(sender.msg.Body, "过去 30 分钟没有 Codex 会话文件更新") {
		t.Fatalf("message body = %q, want quiet session-file summary", sender.msg.Body)
	}

	got, found, err := store.LatestSentForKey(heartbeatKey)
	if err != nil {
		t.Fatalf("LatestSentForKey() error = %v", err)
	}
	if !found || !got.Equal(now) {
		t.Fatalf("LatestSentForKey() = (%v, %v), want (%v, true)", got, found, now)
	}
}

func TestRunDryRunDoesNotSendOrRecord(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 27, 12, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-31 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), true)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusWouldSend {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusWouldSend)
	}
	if sender.calls != 0 {
		t.Fatalf("sender.calls = %d, want 0", sender.calls)
	}
	got, found, err := store.LatestSent("codex", "feishu")
	if err != nil {
		t.Fatalf("LatestSent() error = %v", err)
	}
	if !found || !got.Equal(lastSentAt) {
		t.Fatalf("LatestSent() = (%v, %v), want (%v, true)", got, found, lastSentAt)
	}
}

func TestRunClearsReservationAfterSendFailure(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 27, 12, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-31 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{err: errors.New("network unavailable")}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())
	service.now = func() time.Time { return now }

	if _, err := service.Run(context.Background(), false); err == nil {
		t.Fatal("Run() error = nil, want send error")
	}

	sender.err = nil
	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("second Run() error = %v", err)
	}
	if result.Status != StatusSent || sender.calls != 2 {
		t.Fatalf("second Run() = (%q, calls=%d), want (sent, 2)", result.Status, sender.calls)
	}
}

func TestRunSkipsWhenUsageHeartbeatWasSentRecently(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 8, 10, 14, 0, 0, 0, time.Local)
	if err := store.MarkSent(heartbeatKey, 30*time.Minute, now.Add(-29*time.Minute)); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute).WithActivityChecker(quietActivityChecker())
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusRecent || sender.calls != 0 {
		t.Fatalf("Run() result=%#v calls=%d, want recent/no send", result, sender.calls)
	}
}

func TestRunRequiresActivityCheckerForUsageHeartbeat(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	result, err := NewService(store, &fakeSender{}, 30*time.Minute).Run(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != StatusActivityUnknown {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusActivityUnknown)
	}
}
