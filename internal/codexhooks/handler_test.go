package codexhooks

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/hellolib/agent-notify/internal/config"
	"github.com/hellolib/agent-notify/internal/notify"
)

func TestHandleBuildsRunCompletedBodyFromTranscriptInOrder(t *testing.T) {
	dir := t.TempDir()
	statePath := dir + "\\state.json"
	logPath := dir + "\\agent-notify.log"
	transcriptPath := dir + "\\transcript.jsonl"
	transcript := strings.Join([]string{
		`{"type":"response_item","payload":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"先检查仓库状态"}],"internal_chat_message_metadata_passthrough":{"turn_id":"turn-1"}}}`,
		`{"type":"response_item","payload":{"type":"function_call","name":"shell_command","arguments":"{\"command\":\"git status --short\",\"timeout_ms\":10000}","internal_chat_message_metadata_passthrough":{"turn_id":"turn-1"}}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"准备修改配置"}],"internal_chat_message_metadata_passthrough":{"turn_id":"turn-1"}}}`,
		`{"type":"response_item","payload":{"type":"custom_tool_call","name":"apply_patch","input":"*** Begin Patch\n*** End Patch\n","internal_chat_message_metadata_passthrough":{"turn_id":"turn-1"}}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","phase":"final","content":[{"type":"output_text","text":"已经改完并生效"}],"internal_chat_message_metadata_passthrough":{"turn_id":"turn-1"}}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(transcriptPath, []byte(transcript), 0o644); err != nil {
		t.Fatalf("WriteFile(transcript) error = %v", err)
	}

	var sent []notify.Message
	oldEnqueue := enqueueAndTrigger
	enqueueAndTrigger = func(ctx context.Context, cfg config.Config, statePath, logPath string, msg notify.Message) error {
		sent = append(sent, msg)
		return nil
	}
	t.Cleanup(func() {
		enqueueAndTrigger = oldEnqueue
	})

	cfg := config.Default()
	stopPayload := `{"hook_event_name":"Stop","session_id":"s1","turn_id":"turn-1","transcript_path":"` + strings.ReplaceAll(transcriptPath, `\`, `\\`) + `","cwd":"/tmp","last_assistant_message":"已经改完并生效"}`
	if err := Handle(context.Background(), cfg, statePath, logPath, strings.NewReader(stopPayload)); err != nil {
		t.Fatalf("Handle(stop) error = %v", err)
	}
	if len(sent) != 1 {
		t.Fatalf("sent count = %d, want 1 final message", len(sent))
	}

	body := sent[0].Body
	for _, want := range []string{
		"AI消息:\n先检查仓库状态",
		"工具调用: shell_command",
		`"command": "git status --short"`,
		"AI消息:\n准备修改配置",
		"工具调用: apply_patch",
		"*** Begin Patch",
		"最终回复:\n已经改完并生效",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("final body = %q, want substring %q", body, want)
		}
	}
	if !(strings.Index(body, "先检查仓库状态") < strings.Index(body, "git status --short") &&
		strings.Index(body, "git status --short") < strings.Index(body, "准备修改配置") &&
		strings.Index(body, "准备修改配置") < strings.Index(body, "*** Begin Patch") &&
		strings.Index(body, "*** Begin Patch") < strings.Index(body, "已经改完并生效")) {
		t.Fatalf("final body order mismatch: %q", body)
	}
}
