package codexhooks

import (
	"context"
	"fmt"
	"io"
	"time"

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
	store := state.NewStore(statePath)
	if msg.Event == "turn_started" {
		if err := store.StartActiveTurn(msg.Agent, msg.SessionID, msg.TurnID, time.Now()); err != nil {
			return state.AppendLog(logPath, fmt.Sprintf("track active turn error session=%s turn=%s err=%v", msg.SessionID, msg.TurnID, err))
		}
		return nil
	}

	if msg.Event == "run_completed" {
		if err := store.FinishActiveTurn(msg.Agent, msg.SessionID, msg.TurnID); err != nil {
			_ = state.AppendLog(logPath, fmt.Sprintf("finish active turn error session=%s turn=%s err=%v", msg.SessionID, msg.TurnID, err))
		}
		body, err := BuildRunCompletedBody(msg)
		if err != nil {
			return state.AppendLog(logPath, fmt.Sprintf("build run_completed body error session=%s turn=%s err=%v", msg.SessionID, msg.TurnID, err))
		}
		msg.Body = body
	}

	return enqueueAndTrigger(ctx, cfg, statePath, logPath, msg)
}
