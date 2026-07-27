package codexhooks

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hellolib/agent-notify/internal/common"
	"github.com/hellolib/agent-notify/internal/notify"
)

// payload 描述 Codex hooks 通过 stdin 投递的事件 JSON。
// 字段与 Codex 官方 hook schema 对齐，未使用的字段也保留以便排查。
type payload struct {
	HookEventName        string          `json:"hook_event_name"`
	SessionID            string          `json:"session_id"`
	TranscriptPath       string          `json:"transcript_path"`
	CWD                  string          `json:"cwd"`
	Model                string          `json:"model"`
	PermissionMode       string          `json:"permission_mode"`
	TurnID               string          `json:"turn_id"`
	ToolName             string          `json:"tool_name"`
	ToolInput            json.RawMessage `json:"tool_input"`
	StopHookActive       json.RawMessage `json:"stop_hook_active"`
	LastAssistantMessage string          `json:"last_assistant_message"`
	Message              string          `json:"message"`
}

func ParseMessage(data []byte) (notify.Message, error) {
	var p payload
	if err := json.Unmarshal(data, &p); err != nil {
		return notify.Message{}, err
	}

	switch p.HookEventName {
	case "SessionStart":
		return notify.Message{
			Agent:          "codex",
			Event:          "session_start",
			SessionID:      p.SessionID,
			TurnID:         p.TurnID,
			Workspace:      p.CWD,
			TranscriptPath: p.TranscriptPath,
			Title:          notify.FormatTitle("codex", "session_start"),
			Body:           notify.DefaultBody("session_start"),
		}, nil
	case "UserPromptSubmit":
		body := strings.TrimSpace(p.Message)
		if body == "" {
			body = "用户提交了新的提示词"
		}
		return notify.Message{
			Agent:          "codex",
			Event:          "input_required",
			SessionID:      p.SessionID,
			TurnID:         p.TurnID,
			Workspace:      p.CWD,
			TranscriptPath: p.TranscriptPath,
			Title:          notify.FormatTitle("codex", "input_required"),
			Body:           body,
		}, nil
	case "PreToolUse", "PostToolUse":
		body := fmt.Sprintf("工具: %s", fallbackToolName(p.ToolName))
		if toolInput := formatToolInput(p.ToolInput); toolInput != "" {
			body += "\n参数:\n" + toolInput
		}
		if p.HookEventName == "PostToolUse" {
			body += "\n工具调用已完成"
		} else {
			body += "\n准备调用工具"
		}
		return notify.Message{
			Agent:          "codex",
			Event:          "tool_use",
			SessionID:      p.SessionID,
			TurnID:         p.TurnID,
			Workspace:      p.CWD,
			TranscriptPath: p.TranscriptPath,
			Title:          notify.FormatTitle("codex", "tool_use"),
			Body:           body,
		}, nil
	case "PermissionRequest":
		return notify.Message{
			Agent:          "codex",
			Event:          "permission_required",
			SessionID:      p.SessionID,
			TurnID:         p.TurnID,
			Workspace:      p.CWD,
			TranscriptPath: p.TranscriptPath,
			Title:          notify.FormatTitle("codex", "permission_required"),
			Body:           fmt.Sprintf("工具: %s\n操作需要您的授权许可", fallbackToolName(p.ToolName)),
		}, nil
	case "PostToolUseFailure":
		body := strings.TrimSpace(p.Message)
		if body == "" {
			body = fmt.Sprintf("工具: %s\n工具调用失败", fallbackToolName(p.ToolName))
		}
		body = common.TruncateRunes(body, 2_000)
		return notify.Message{
			Agent:          "codex",
			Event:          "run_failed",
			SessionID:      p.SessionID,
			TurnID:         p.TurnID,
			Workspace:      p.CWD,
			TranscriptPath: p.TranscriptPath,
			Title:          notify.FormatTitle("codex", "run_failed"),
			Body:           body,
		}, nil
	case "Stop":
		body := notify.DefaultBody("run_completed")
		if hint := strings.TrimSpace(p.LastAssistantMessage); hint != "" {
			body = hint
		}
		return notify.Message{
			Agent:          "codex",
			Event:          "run_completed",
			SessionID:      p.SessionID,
			TurnID:         p.TurnID,
			Workspace:      p.CWD,
			TranscriptPath: p.TranscriptPath,
			Title:          notify.FormatTitle("codex", "run_completed"),
			Body:           body,
		}, nil
	default:
		return notify.Message{}, fmt.Errorf("unsupported hook event: %s", p.HookEventName)
	}
}

func fallbackToolName(name string) string {
	if name == "" {
		return "未知工具"
	}
	return name
}

func formatToolInput(raw json.RawMessage) string {
	input := common.LenientObject(raw)
	if len(input) == 0 {
		return ""
	}
	data, err := json.MarshalIndent(input, "", "  ")
	if err != nil {
		return ""
	}
	return string(data)
}
