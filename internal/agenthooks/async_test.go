package agenthooks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hellolib/agent-notify/internal/config"
	"github.com/hellolib/agent-notify/internal/notify"
)

func TestQueuePathUsesAgentNotifyHome(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)

	path, err := QueuePath()
	if err != nil {
		t.Fatalf("QueuePath() error = %v", err)
	}
	if !strings.Contains(path, filepath.Join(".agent-notify", "queue.jsonl")) {
		t.Fatalf("QueuePath() = %q", path)
	}
}

func TestEnqueueAndTriggerWritesQueueRecord(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	oldStart := startFlushProcessFn
	startFlushProcessFn = func(context.Context, string) error { return nil }
	t.Cleanup(func() {
		startFlushProcessFn = oldStart
	})

	cfg := config.Default()
	statePath := filepath.Join(dir, "state.json")
	logPath := filepath.Join(dir, "agent-notify.log")
	msg := notify.Message{Agent: "codex", Event: "tool_use", SessionID: "s1", Title: "t", Body: "b"}

	if err := EnqueueAndTrigger(context.Background(), cfg, statePath, logPath, msg); err != nil {
		t.Fatalf("EnqueueAndTrigger() error = %v", err)
	}

	queuePath, err := QueuePath()
	if err != nil {
		t.Fatalf("QueuePath() error = %v", err)
	}
	data, err := os.ReadFile(queuePath)
	if err != nil {
		t.Fatalf("ReadFile(queue) error = %v", err)
	}
	if !strings.Contains(string(data), `"Event":"tool_use"`) {
		t.Fatalf("queue = %q, want tool_use record", string(data))
	}
}
