package codexhooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParsePermissionRequest(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "codex-hooks", "permission_request.json"))
	if err != nil {
		t.Fatal(err)
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("ParseMessage() error = %v", err)
	}
	if msg.Agent != "codex" {
		t.Fatalf("Agent = %q, want codex", msg.Agent)
	}
	if msg.Event != "permission_required" {
		t.Fatalf("Event = %q, want permission_required", msg.Event)
	}
	if !strings.Contains(msg.Body, "Bash") {
		t.Fatalf("Body = %q, want tool name Bash", msg.Body)
	}
	if msg.Workspace != "/tmp/demo" {
		t.Fatalf("Workspace = %q, want /tmp/demo", msg.Workspace)
	}
}

func TestParseStop(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "codex-hooks", "stop.json"))
	if err != nil {
		t.Fatal(err)
	}

	msg, err := ParseMessage(data)
	if err != nil {
		t.Fatalf("ParseMessage() error = %v", err)
	}
	if msg.Agent != "codex" {
		t.Fatalf("Agent = %q, want codex", msg.Agent)
	}
	if msg.Event != "run_completed" {
		t.Fatalf("Event = %q, want run_completed", msg.Event)
	}
	// last_assistant_message 非空时应作为 Body
	if !strings.Contains(msg.Body, "cargo build") {
		t.Fatalf("Body = %q, want last_assistant_message content", msg.Body)
	}
}

func TestParseStopKeepsLongAssistantMessage(t *testing.T) {
	longMessage := strings.Repeat("0123456789", 30)
	raw := []byte(`{"hook_event_name":"Stop","session_id":"s","cwd":"/tmp","last_assistant_message":"` + longMessage + `"}`)

	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatalf("ParseMessage() error = %v", err)
	}
	if msg.Body != longMessage {
		t.Fatalf("Body length = %d, want %d without truncation", len(msg.Body), len(longMessage))
	}
}

func TestParseStopFallsBackToDefaultBody(t *testing.T) {
	raw := []byte(`{"hook_event_name":"Stop","session_id":"s","cwd":"/tmp","last_assistant_message":""}`)

	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatalf("ParseMessage() error = %v", err)
	}
	if msg.Body == "" {
		t.Fatal("Body should fall back to default when last_assistant_message empty")
	}
}

func TestParseUserPromptSubmit(t *testing.T) {
	raw := []byte(`{"hook_event_name":"UserPromptSubmit","session_id":"s","cwd":"/tmp","prompt":"请继续处理"}`)

	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatalf("ParseMessage() error = %v", err)
	}
	if msg.Event != "turn_started" {
		t.Fatalf("Event = %q, want turn_started", msg.Event)
	}
	if strings.Contains(msg.Body, "请继续处理") {
		t.Fatalf("Body = %q, should not contain submitted prompt", msg.Body)
	}
}

func TestParseToolUseEvents(t *testing.T) {
	raw := []byte(`{"hook_event_name":"PostToolUse","session_id":"s","cwd":"/tmp","tool_name":"Bash","tool_input":{"command":"pwd","timeout_ms":1000}}`)
	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatalf("ParseMessage() error = %v", err)
	}
	if msg.Event != "tool_use" {
		t.Fatalf("Event = %q, want tool_use", msg.Event)
	}
	if !strings.Contains(msg.Body, "工具调用已完成") || !strings.Contains(msg.Body, "Bash") {
		t.Fatalf("Body = %q, want tool name and completed state", msg.Body)
	}
	if !strings.Contains(msg.Body, `"command": "pwd"`) || !strings.Contains(msg.Body, `"timeout_ms": 1000`) {
		t.Fatalf("Body = %q, want formatted tool_input", msg.Body)
	}
}

func TestParsePostToolUseFailure(t *testing.T) {
	raw := []byte(`{"hook_event_name":"PostToolUseFailure","session_id":"s","cwd":"/tmp","tool_name":"Bash","message":"命令执行失败"}`)

	msg, err := ParseMessage(raw)
	if err != nil {
		t.Fatalf("ParseMessage() error = %v", err)
	}
	if msg.Event != "run_failed" {
		t.Fatalf("Event = %q, want run_failed", msg.Event)
	}
	if !strings.Contains(msg.Body, "命令执行失败") {
		t.Fatalf("Body = %q, want failure message", msg.Body)
	}
}

func TestParseUnsupportedEvent(t *testing.T) {
	raw := []byte(`{"hook_event_name":"Notification","session_id":"s","cwd":"/tmp"}`)

	_, err := ParseMessage(raw)
	if err == nil {
		t.Fatal("ParseMessage() expected error for unsupported event")
	}
}
