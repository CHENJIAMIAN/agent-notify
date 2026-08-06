package notify

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type stubFeishuConfigProvider struct {
	cfg FeishuCLIConfig
	err error
}

func (p stubFeishuConfigProvider) Parse() (FeishuCLIConfig, error) {
	if p.err != nil {
		return FeishuCLIConfig{}, p.err
	}
	return p.cfg, nil
}

type stubFeishuMessenger struct {
	creatorAppID  string
	creatorOpenID string
	sentReceiveID string
	sentText      string
	creatorErr    error
	sendErr       error
}

func (m *stubFeishuMessenger) CreatorOpenID(ctx context.Context, appID string) (string, error) {
	m.creatorAppID = appID
	if m.creatorErr != nil {
		return "", m.creatorErr
	}
	return m.creatorOpenID, nil
}

func (m *stubFeishuMessenger) SendText(ctx context.Context, receiveOpenID, content string) error {
	m.sentReceiveID = receiveOpenID
	m.sentText = content
	return m.sendErr
}

func TestFeishuSenderSendUsesCLIConfigAndCreator(t *testing.T) {
	provider := stubFeishuConfigProvider{
		cfg: FeishuCLIConfig{
			AppID:     "cli_app",
			AppSecret: "secret",
		},
	}
	messenger := &stubFeishuMessenger{creatorOpenID: "ou_creator"}
	sender := NewFeishuSender(provider)
	sender.newMessenger = func(appID, appSecret string) (feishuMessenger, error) {
		if appID != "cli_app" {
			t.Fatalf("appID = %q, want cli_app", appID)
		}
		if appSecret != "secret" {
			t.Fatalf("appSecret = %q, want secret", appSecret)
		}
		return messenger, nil
	}

	msg := Message{Event: "permission_required", SessionID: "session-123", Workspace: "/path/to/project", Title: "Claude Code 等待授权", Body: "项目: demo"}
	if err := sender.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send() error = %v", err)
	}

	if messenger.creatorAppID != "cli_app" {
		t.Fatalf("creator appID = %q, want cli_app", messenger.creatorAppID)
	}
	if messenger.sentReceiveID != "ou_creator" {
		t.Fatalf("receiveOpenID = %q, want ou_creator", messenger.sentReceiveID)
	}
	if messenger.sentText == "" {
		t.Fatal("sentText is empty, want text message")
	}
	if !contains(messenger.sentText, "Claude Code 等待授权") {
		t.Fatalf("sentText = %q, want title content", messenger.sentText)
	}
}

func TestFeishuSenderSendReturnsConfigError(t *testing.T) {
	sender := NewFeishuSender(stubFeishuConfigProvider{err: errors.New("missing config")})

	err := sender.Send(context.Background(), Message{Title: "t", Body: "b"})
	if err == nil {
		t.Fatal("Send() error = nil, want config error")
	}
	if err.Error() != "missing config" {
		t.Fatalf("Send() error = %v, want missing config", err)
	}
}

func TestBuildTextContainsBody(t *testing.T) {
	sender := &FeishuSender{}
	msg := Message{
		Event:     "permission_required",
		Title:     "测试标题",
		Body:      "[hooks.state] 已经写进 config.toml，说明 trust 已生效",
		Workspace: "/test/path",
	}

	content := sender.buildText(msg)
	if !contains(content, "[hooks.state] 已经写进 config.toml") {
		t.Error("text should contain message body content")
	}
}

func TestBuildTextContainsWorkspaceAndPlainContent(t *testing.T) {
	sender := &FeishuSender{}
	content := sender.buildText(Message{
		Event:     "run_completed",
		Title:     "测试标题",
		Body:      "[hooks.state] 已写入 config.toml",
		Workspace: "D:\\Desktop\\agent-notify-setup",
	})

	if !contains(content, "[hooks.state] 已写入 config.toml") {
		t.Fatalf("text = %q, want body content", content)
	}
	if !contains(content, "D:\\Desktop\\agent-notify-setup") {
		t.Fatalf("text = %q, want workspace content", content)
	}
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func TestBuildTextFooterDoesNotHardcodeClaudeCode(t *testing.T) {
	sender := &FeishuSender{}
	content := sender.buildText(Message{Event: "run_completed", Title: "Codex 运行完成", Body: "done"})
	if contains(content, "Claude Code") {
		t.Fatal("text footer should not hardcode Claude Code")
	}
}

func TestBuildTextOmitsWorkspaceForCodexNotification(t *testing.T) {
	sender := &FeishuSender{}
	content := sender.buildText(Message{Event: "run_completed", Title: "运行完成", Body: "done", Workspace: "/tmp/project", Agent: "codex"})
	if contains(content, "/tmp/project") {
		t.Fatalf("text should omit workspace for Codex notification, got %q", content)
	}
}

func TestBuildTextPrefixesCodexCompletedFinalReply(t *testing.T) {
	sender := &FeishuSender{}
	finalReply := "已经改完并生效"
	content := sender.buildText(Message{
		Agent: "codex",
		Event: "run_completed",
		Title: "Codex 运行完成",
		Body:  "AI消息:\n先检查配置\n\n工具调用: apply_patch\n\n最终回复:\n" + finalReply,
	})

	preview := "最终回复（前置）：\n" + finalReply
	previewIndex := strings.Index(content, preview)
	eventIndex := strings.Index(content, "事件类型：")
	fullReplyIndex := strings.LastIndex(content, "最终回复:\n"+finalReply)
	if previewIndex < 0 || eventIndex < 0 || fullReplyIndex < 0 {
		t.Fatalf("text = %q, want both prefixed and full final reply", content)
	}
	if !(previewIndex < eventIndex && eventIndex < fullReplyIndex) {
		t.Fatalf("final reply order mismatch: %q", content)
	}
	if strings.Count(content, finalReply) != 2 {
		t.Fatalf("final reply count = %d, want 2 in %q", strings.Count(content, finalReply), content)
	}
}
