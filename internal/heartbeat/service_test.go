package heartbeat

import (
	"context"
	"errors"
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
