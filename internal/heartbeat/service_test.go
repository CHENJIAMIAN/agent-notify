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

func TestRunSkipsWithoutCodexFeishuHistory(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	if err := store.MarkSent("claude_code:run_completed:session:feishu", 30*time.Minute, time.Now().Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute)

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusNoHistory {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusNoHistory)
	}
	if sender.calls != 0 {
		t.Fatalf("sender.calls = %d, want 0", sender.calls)
	}
}

func TestRunSkipsRecentCodexFeishuDelivery(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 27, 12, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-29 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute)
	service.now = func() time.Time { return now }

	result, err := service.Run(context.Background(), false)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Status != StatusRecent {
		t.Fatalf("Run() status = %q, want %q", result.Status, StatusRecent)
	}
	if sender.calls != 0 {
		t.Fatalf("sender.calls = %d, want 0", sender.calls)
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
	service := NewService(store, sender, 30*time.Minute)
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
	service := NewService(store, sender, 30*time.Minute)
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

func TestRunSendsAfterThirtyMinutesAndRecordsHeartbeat(t *testing.T) {
	store := state.NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 7, 27, 12, 0, 0, 0, time.Local)
	lastSentAt := now.Add(-30 * time.Minute)
	if err := store.MarkSent("codex:run_completed:session:feishu", 30*time.Minute, lastSentAt); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	service := NewService(store, sender, 30*time.Minute)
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
	if !strings.Contains(sender.msg.Body, "上一次发送时间：2026-07-27 11:30:00") {
		t.Fatalf("message body = %q, want previous send time", sender.msg.Body)
	}

	got, found, err := store.LatestSent("codex", "feishu")
	if err != nil {
		t.Fatalf("LatestSent() error = %v", err)
	}
	if !found || !got.Equal(now) {
		t.Fatalf("LatestSent() = (%v, %v), want (%v, true)", got, found, now)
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
	service := NewService(store, sender, 30*time.Minute)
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
	service := NewService(store, sender, 30*time.Minute)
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
