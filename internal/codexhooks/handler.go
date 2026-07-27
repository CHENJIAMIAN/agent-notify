package codexhooks

import (
	"context"
	"fmt"
	"io"

	"github.com/hellolib/agent-notify/internal/agenthooks"
	"github.com/hellolib/agent-notify/internal/config"
	"github.com/hellolib/agent-notify/internal/state"
)

var enqueueAndTrigger = agenthooks.EnqueueAndTriggerAsync

func Handle(ctx context.Context, cfg config.Config, statePath, logPath string, stdin io.Reader) error {
	data, err := io.ReadAll(stdin)
	if err != nil {
		return state.AppendLog(logPath, fmt.Sprintf("read stdin error: %v", err))
	}

	msg, err := ParseMessage(data)
	if err != nil {
		return state.AppendLog(logPath, fmt.Sprintf("skip event: %v", err))
	}

	if msg.Event == "run_completed" {
		body, err := BuildRunCompletedBody(msg)
		if err != nil {
			return state.AppendLog(logPath, fmt.Sprintf("build run_completed body error session=%s turn=%s err=%v", msg.SessionID, msg.TurnID, err))
		}
		msg.Body = body
	}

	return enqueueAndTrigger(ctx, cfg, statePath, logPath, msg)
}
