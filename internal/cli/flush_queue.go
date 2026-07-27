package cli

import (
	"context"

	"github.com/hellolib/agent-notify/internal/agenthooks"
	"github.com/hellolib/agent-notify/internal/config"
	"github.com/spf13/cobra"
)

func newFlushNotifyQueueCmd(ctx context.Context, streams Streams) *cobra.Command {
	return &cobra.Command{
		Use:    "flush-notify-queue",
		Short:  "Internal background queue flusher",
		Hidden: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfgPath, err := config.DefaultPath()
			if err != nil {
				return err
			}
			cfg, err := config.Load(cfgPath)
			if err != nil {
				return err
			}
			queuePath, err := agenthooks.QueuePath()
			if err != nil {
				return err
			}
			return agenthooks.FlushQueue(ctx, cfg, queuePath)
		},
	}
}
