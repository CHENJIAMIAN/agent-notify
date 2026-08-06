package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hellolib/agent-notify/internal/feishucli"
	lark "github.com/larksuite/oapi-sdk-go/v3"
	larkapplication "github.com/larksuite/oapi-sdk-go/v3/service/application/v6"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
)

type FeishuCLIConfig struct {
	AppID     string
	AppSecret string
}

type feishuConfigProvider interface {
	Parse() (FeishuCLIConfig, error)
}

type clientToolsConfigProvider struct{}

func (clientToolsConfigProvider) Parse() (FeishuCLIConfig, error) {
	cfg, err := feishucli.ParseConfig()
	if err != nil {
		return FeishuCLIConfig{}, err
	}
	return FeishuCLIConfig{
		AppID:     cfg.AppID,
		AppSecret: cfg.AppSecret,
	}, nil
}

type feishuMessenger interface {
	CreatorOpenID(ctx context.Context, appID string) (string, error)
	SendText(ctx context.Context, receiveOpenID, content string) error
}

type sdkFeishuMessenger struct {
	client *lark.Client
}

type FeishuSender struct {
	provider     feishuConfigProvider
	newMessenger func(appID, appSecret string) (feishuMessenger, error)
}

func NewFeishuSender(provider feishuConfigProvider) *FeishuSender {
	return &FeishuSender{
		provider:     provider,
		newMessenger: newSDKFeishuMessenger,
	}
}

func NewDefaultFeishuSender() *FeishuSender {
	return NewFeishuSender(clientToolsConfigProvider{})
}

func (s *FeishuSender) Name() string { return "feishu" }

func (s *FeishuSender) Send(ctx context.Context, msg Message) error {
	cfg, err := s.provider.Parse()
	if err != nil {
		return err
	}

	messenger, err := s.newMessenger(cfg.AppID, cfg.AppSecret)
	if err != nil {
		return err
	}

	creatorOpenID, err := messenger.CreatorOpenID(ctx, cfg.AppID)
	if err != nil {
		return err
	}

	content := s.buildText(msg)
	return messenger.SendText(ctx, creatorOpenID, content)
}

func (s *FeishuSender) buildText(msg Message) string {
	emoji := eventEmoji(msg.Event)
	eventName := eventDisplayName(msg.Event)
	timestamp := time.Now().Format("2006-01-02 15:04:05")
	footerText := "🤖 Agent Notify"
	if msg.Agent == "codex" {
		footerText = "🤖 Codex Agent Notify"
	}

	content := fmt.Sprintf("%s %s\n\n", emoji, msg.Title)
	if finalReply := codexCompletionPreview(msg); finalReply != "" {
		content += fmt.Sprintf("最终回复（前置）：\n%s\n\n", finalReply)
	}
	content += fmt.Sprintf("事件类型：%s\n", eventName)
	content += fmt.Sprintf("时间：%s\n\n", timestamp)
	content += fmt.Sprintf("消息内容：\n%s\n", msg.Body)
	if msg.Workspace != "" && msg.Agent != "codex" {
		content += fmt.Sprintf("\n工作目录：\n%s\n", msg.Workspace)
	}
	content += fmt.Sprintf("\n%s", footerText)
	return content
}

func codexCompletionPreview(msg Message) string {
	if msg.Agent != "codex" || msg.Event != "run_completed" {
		return ""
	}

	const finalReplyPrefix = "最终回复:\n"
	idx := strings.LastIndex(msg.Body, finalReplyPrefix)
	if idx < 0 {
		return ""
	}
	return strings.TrimSpace(msg.Body[idx+len(finalReplyPrefix):])
}

func newSDKFeishuMessenger(appID, appSecret string) (feishuMessenger, error) {
	if appID == "" || appSecret == "" {
		return nil, errors.New("feishu app_id or app_secret is empty")
	}
	return &sdkFeishuMessenger{client: lark.NewClient(appID, appSecret)}, nil
}

func (m *sdkFeishuMessenger) CreatorOpenID(ctx context.Context, appID string) (string, error) {
	req := larkapplication.NewGetApplicationReqBuilder().
		AppId(appID).
		Lang("zh_cn").
		UserIdType("open_id").
		Build()

	resp, err := m.client.Application.V6.Application.Get(ctx, req)
	if err != nil {
		return "", err
	}
	if !resp.Success() {
		return "", fmt.Errorf("feishu get application failed: code=%d msg=%s", resp.Code, resp.Msg)
	}
	if resp.Data == nil || resp.Data.App == nil || resp.Data.App.CreatorId == nil || *resp.Data.App.CreatorId == "" {
		return "", errors.New("feishu application creator open_id is empty")
	}

	return *resp.Data.App.CreatorId, nil
}

func (m *sdkFeishuMessenger) SendText(ctx context.Context, receiveOpenID, content string) error {
	payload, err := json.Marshal(map[string]string{
		"text": content,
	})
	if err != nil {
		return err
	}

	req := larkim.NewCreateMessageReqBuilder().
		ReceiveIdType("open_id").
		Body(larkim.NewCreateMessageReqBodyBuilder().
			ReceiveId(receiveOpenID).
			MsgType("text").
			Content(string(payload)).
			Uuid(uuid.NewString()).
			Build()).
		Build()

	resp, err := m.client.Im.V1.Message.Create(ctx, req)
	if err != nil {
		return err
	}
	if !resp.Success() {
		return fmt.Errorf("feishu send message failed: code=%d msg=%s", resp.Code, resp.Msg)
	}

	return nil
}
