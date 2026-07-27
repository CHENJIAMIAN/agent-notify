package codexhooks

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/hellolib/agent-notify/internal/notify"
)

type transcriptEnvelope struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

type transcriptMeta struct {
	TurnID string `json:"turn_id"`
}

type transcriptContentItem struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type transcriptResponseItem struct {
	Type      string                  `json:"type"`
	Role      string                  `json:"role"`
	Phase     string                  `json:"phase"`
	Name      string                  `json:"name"`
	Arguments string                  `json:"arguments"`
	Input     any                     `json:"input"`
	Content   []transcriptContentItem `json:"content"`
	Meta      transcriptMeta          `json:"internal_chat_message_metadata_passthrough"`
}

type transcriptItem struct {
	Kind string
	Name string
	Body string
}

const (
	transcriptAssistantCommentary = "assistant_commentary"
	transcriptAssistantReply      = "assistant_reply"
	transcriptToolCall            = "tool_call"
)

func BuildRunCompletedBody(msg notify.Message) (string, error) {
	items, err := readTurnTranscriptItems(msg)
	if err != nil {
		return "", err
	}
	body := formatTranscriptItems(items, msg.Body)
	if strings.TrimSpace(body) == "" {
		return notify.DefaultBody("run_completed"), nil
	}
	return body, nil
}

func readTurnTranscriptItems(msg notify.Message) ([]transcriptItem, error) {
	path, err := resolveTranscriptPath(msg)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	var items []transcriptItem
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var envelope transcriptEnvelope
		if err := json.Unmarshal([]byte(line), &envelope); err != nil {
			continue
		}
		if envelope.Type != "response_item" {
			continue
		}

		var item transcriptResponseItem
		if err := json.Unmarshal(envelope.Payload, &item); err != nil {
			continue
		}
		if msg.TurnID != "" && item.Meta.TurnID != msg.TurnID {
			continue
		}

		switch item.Type {
		case "message":
			if item.Role != "assistant" {
				continue
			}
			text := collectTranscriptText(item.Content)
			if text == "" {
				continue
			}
			kind := transcriptAssistantReply
			if item.Phase == "commentary" {
				kind = transcriptAssistantCommentary
			}
			items = append(items, transcriptItem{Kind: kind, Body: text})
		case "function_call":
			items = append(items, transcriptItem{
				Kind: transcriptToolCall,
				Name: item.Name,
				Body: normalizeToolInput(item.Arguments),
			})
		case "custom_tool_call":
			items = append(items, transcriptItem{
				Kind: transcriptToolCall,
				Name: item.Name,
				Body: normalizeAnyToolInput(item.Input),
			})
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

func resolveTranscriptPath(msg notify.Message) (string, error) {
	if path := strings.TrimSpace(msg.TranscriptPath); path != "" {
		return path, nil
	}
	if strings.TrimSpace(msg.SessionID) == "" {
		return "", errors.New("missing session_id and transcript_path")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	roots := []string{
		filepath.Join(home, ".codex", "sessions"),
		filepath.Join(home, ".codex", "archived_sessions"),
	}

	var bestPath string
	var bestModTime int64
	for _, root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".jsonl") || !strings.Contains(name, msg.SessionID) {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			modTime := info.ModTime().UnixNano()
			if bestPath == "" || modTime > bestModTime {
				bestPath = path
				bestModTime = modTime
			}
			return nil
		})
	}
	if bestPath == "" {
		return "", fmt.Errorf("transcript not found for session %s", msg.SessionID)
	}
	return bestPath, nil
}

func collectTranscriptText(content []transcriptContentItem) string {
	parts := make([]string, 0, len(content))
	for _, item := range content {
		switch item.Type {
		case "output_text", "text":
			text := strings.TrimSpace(item.Text)
			if text != "" {
				parts = append(parts, text)
			}
		}
	}
	return strings.TrimSpace(strings.Join(parts, "\n"))
}

func normalizeToolInput(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !json.Valid([]byte(raw)) {
		return raw
	}
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(raw), "", "  "); err != nil {
		return raw
	}
	return out.String()
}

func normalizeAnyToolInput(raw any) string {
	switch v := raw.(type) {
	case nil:
		return ""
	case string:
		return normalizeToolInput(v)
	default:
		data, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(data)
	}
}

func formatTranscriptItems(items []transcriptItem, finalFallback string) string {
	blocks := make([]string, 0, len(items)+1)
	lastReplyIdx := -1
	for idx, item := range items {
		if item.Kind == transcriptAssistantReply {
			lastReplyIdx = idx
		}
	}

	finalFallback = strings.TrimSpace(finalFallback)
	for idx, item := range items {
		switch item.Kind {
		case transcriptAssistantCommentary:
			blocks = append(blocks, "AI消息:\n"+item.Body)
		case transcriptAssistantReply:
			label := "AI回复"
			if idx == lastReplyIdx {
				label = "最终回复"
			}
			blocks = append(blocks, label+":\n"+item.Body)
		case transcriptToolCall:
			body := "工具调用: " + fallbackToolName(item.Name)
			if strings.TrimSpace(item.Body) != "" {
				body += "\n参数:\n" + item.Body
			}
			blocks = append(blocks, body)
		}
	}

	if finalFallback != "" && !hasMatchingFinalReply(items, finalFallback) {
		blocks = append(blocks, "最终回复:\n"+finalFallback)
	}
	return strings.TrimSpace(strings.Join(blocks, "\n\n"))
}

func hasMatchingFinalReply(items []transcriptItem, finalFallback string) bool {
	normalizedFallback := strings.TrimSpace(finalFallback)
	if normalizedFallback == "" {
		return false
	}
	for _, item := range items {
		if item.Kind != transcriptAssistantReply {
			continue
		}
		if strings.TrimSpace(item.Body) == normalizedFallback {
			return true
		}
	}
	return false
}
