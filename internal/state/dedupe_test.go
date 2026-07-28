package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreShouldSendBlocksRecentlyMarkedKeys(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	key := "codex:run_completed:sess-1:feishu"

	if err := store.MarkSent(key, 60*time.Second, now); err != nil {
		t.Fatalf("MarkSent() error = %v, want nil", err)
	}
	if allow, err := store.ShouldSend(key, 60*time.Second, now.Add(30*time.Second)); err != nil || allow {
		t.Fatalf("ShouldSend() within window = (%v, %v), want (false, nil)", allow, err)
	}
	if allow, err := store.ShouldSend(key, 60*time.Second, now.Add(61*time.Second)); err != nil || !allow {
		t.Fatalf("ShouldSend() after window = (%v, %v), want (true, nil)", allow, err)
	}
}

func TestStoreReserveSendPersistsAcrossStoreInstances(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	key := "codex:run_completed:sess-1:feishu"

	allow, err := NewStore(path).ReserveSend(key, 60*time.Second, now)
	if err != nil || !allow {
		t.Fatalf("first ReserveSend() = (%v, %v), want (true, nil)", allow, err)
	}
	allow, err = NewStore(path).ReserveSend(key, 60*time.Second, now.Add(time.Second))
	if err != nil || allow {
		t.Fatalf("second ReserveSend() = (%v, %v), want (false, nil)", allow, err)
	}
	if err := NewStore(path).ClearReservation(key); err != nil {
		t.Fatalf("ClearReservation() error = %v", err)
	}
	allow, err = NewStore(path).ReserveSend(key, 60*time.Second, now.Add(2*time.Second))
	if err != nil || !allow {
		t.Fatalf("third ReserveSend() = (%v, %v), want (true, nil)", allow, err)
	}
}

func TestStoreSelfHealsFromCorruptedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"last_sent":{"broken":"torn`), 0o644); err != nil {
		t.Fatal(err)
	}
	store := NewStore(path)
	now := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	if allow, err := store.ReserveSend("codex:run_completed:sess:feishu", time.Minute, now); err != nil || !allow {
		t.Fatalf("ReserveSend() = (%v, %v), want (true, nil)", allow, err)
	}
	if err := store.MarkSent("codex:run_completed:sess:feishu", time.Minute, now); err != nil {
		t.Fatalf("MarkSent() error = %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var repaired fileState
	if err := json.Unmarshal(data, &repaired); err != nil {
		t.Fatalf("repaired state is invalid JSON: %v", err)
	}
}

func TestStoreLatestSentFiltersByAgentAndSender(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	window := 24 * time.Hour

	entries := map[string]time.Time{
		"claude_code:run_completed:claude-session:feishu": now.Add(3 * time.Minute),
		"codex:run_completed:codex-session:bark":          now.Add(4 * time.Minute),
		"codex:run_completed:codex-session:feishu":        now.Add(2 * time.Minute),
		"codex:usage_heartbeat:heartbeat:feishu":          now.Add(5 * time.Minute),
	}
	for key, sentAt := range entries {
		if err := store.MarkSent(key, window, sentAt); err != nil {
			t.Fatalf("MarkSent(%q) error = %v", key, err)
		}
	}

	got, found, err := store.LatestSent("codex", "feishu")
	if err != nil {
		t.Fatalf("LatestSent() error = %v", err)
	}
	if !found {
		t.Fatal("LatestSent() found = false, want true")
	}
	want := now.Add(5 * time.Minute)
	if !got.Equal(want) {
		t.Fatalf("LatestSent() = %v, want %v", got, want)
	}
}

func TestStoreLatestSentDoesNotRegressForOutOfOrderDelivery(t *testing.T) {
	store := NewStore(filepath.Join(t.TempDir(), "state.json"))
	now := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	window := 24 * time.Hour

	if err := store.MarkSent("codex:usage_heartbeat:heartbeat:feishu", window, now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkSent("codex:run_completed:codex-session:feishu", window, now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	got, found, err := store.LatestSent("codex", "feishu")
	if err != nil {
		t.Fatal(err)
	}
	want := now.Add(5 * time.Minute)
	if !found || !got.Equal(want) {
		t.Fatalf("LatestSent() = (%v, %v), want (%v, true)", got, found, want)
	}
}

func TestStoreLatestSentReadsLegacyHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := time.Date(2026, 4, 5, 12, 0, 0, 0, time.UTC)
	legacy := map[string]any{
		"last_sent": map[string]time.Time{
			"codex:run_completed:session:feishu": now,
		},
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}

	got, found, err := NewStore(path).LatestSent("codex", "feishu")
	if err != nil || !found || !got.Equal(now) {
		t.Fatalf("LatestSent() = (%v, %v, %v), want (%v, true, nil)", got, found, err, now)
	}
}
