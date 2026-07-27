package agenthooks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"

	"github.com/hellolib/agent-notify/internal/config"
	"github.com/hellolib/agent-notify/internal/notify"
	"github.com/hellolib/agent-notify/internal/state"
)

var startFlushProcessFn = startFlushProcess
var enqueueAndTriggerFn = EnqueueAndTrigger

func EnqueueAndTriggerAsync(ctx context.Context, cfg config.Config, statePath, logPath string, msg notify.Message) error {
	return enqueueAndTriggerFn(ctx, cfg, statePath, logPath, msg)
}

type queueRecord struct {
	Message   notify.Message `json:"message"`
	StatePath string         `json:"state_path"`
	LogPath   string         `json:"log_path"`
}

func QueuePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".agent-notify", "queue.jsonl"), nil
}

func EnqueueAndTrigger(ctx context.Context, cfg config.Config, statePath, logPath string, msg notify.Message) error {
	queuePath, err := QueuePath()
	if err != nil {
		return err
	}
	record := queueRecord{
		Message:   msg,
		StatePath: statePath,
		LogPath:   logPath,
	}
	if err := appendQueueRecord(queuePath, record); err != nil {
		return state.AppendLog(logPath, fmt.Sprintf("enqueue error event=%s session=%s err=%v", msg.Event, msg.SessionID, err))
	}

	exePath, err := os.Executable()
	if err != nil {
		return state.AppendLog(logPath, fmt.Sprintf("resolve executable error event=%s session=%s err=%v", msg.Event, msg.SessionID, err))
	}
	if err := startFlushProcessFn(ctx, exePath); err != nil {
		return state.AppendLog(logPath, fmt.Sprintf("start flush error event=%s session=%s err=%v", msg.Event, msg.SessionID, err))
	}
	return nil
}

func FlushQueue(ctx context.Context, cfg config.Config, queuePath string) error {
	records, err := readAndClearQueue(queuePath)
	if err != nil {
		return err
	}
	for _, record := range records {
		if err := Dispatch(ctx, cfg, record.StatePath, record.LogPath, record.Message); err != nil {
			_ = state.AppendLog(record.LogPath, fmt.Sprintf("async dispatch error event=%s session=%s err=%v", record.Message.Event, record.Message.SessionID, err))
		}
	}
	return nil
}

func appendQueueRecord(path string, record queueRecord) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(data, '\n'))
	return err
}

func readAndClearQueue(path string) ([]queueRecord, error) {
	lines, err := state.ReadAndTruncateLines(path)
	if err != nil {
		return nil, err
	}
	records := make([]queueRecord, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		var record queueRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			continue
		}
		records = append(records, record)
	}
	return records, nil
}

func startFlushProcess(ctx context.Context, exePath string) error {
	cmd := exec.CommandContext(ctx, exePath, "flush-notify-queue")
	if runtime.GOOS == "windows" {
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	}
	devNull, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err == nil {
		defer devNull.Close()
		cmd.Stdin = devNull
		cmd.Stdout = devNull
		cmd.Stderr = devNull
	}
	return cmd.Start()
}
