package cli

import (
	"context"
	"fmt"
	"time"

	"github.com/hellolib/agent-notify/internal/config"
	"github.com/hellolib/agent-notify/internal/heartbeat"
	"github.com/hellolib/agent-notify/internal/notify"
	"github.com/hellolib/agent-notify/internal/state"
	"github.com/spf13/cobra"
)

func newUsageHeartbeatCmd(ctx context.Context, streams Streams) *cobra.Command {
	var dryRun bool
	var interval time.Duration

	cmd := &cobra.Command{
		Use:   "usage-heartbeat",
		Short: "Send Codex Feishu updates for long-running or idle sessions",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfgPath, err := config.DefaultPath()
			if err != nil {
				return err
			}
			cfg, err := config.Load(cfgPath)
			if err != nil {
				return err
			}
			if !cfg.Agent.Codex.Enabled {
				_, _ = fmt.Fprintln(streams.Stdout, "已跳过：Codex 通知未启用。")
				return nil
			}
			if !cfg.Notify.Codex.Channels.Feishu.Enabled {
				_, _ = fmt.Fprintln(streams.Stdout, "已跳过：Codex 飞书通知未启用。")
				return nil
			}

			statePath, err := config.StatePath()
			if err != nil {
				return err
			}
			logPath, err := config.LogPath()
			if err != nil {
				return err
			}

			service := heartbeat.NewService(
				state.NewStore(statePath),
				notify.NewDefaultFeishuSender(),
				interval,
			).WithActivityChecker(heartbeat.NewCodexTranscriptActivityChecker())
			sendCtx, cancel := context.WithTimeout(ctx, time.Duration(cfg.Behavior.SendTimeoutSeconds)*time.Second)
			defer cancel()
			result, err := service.Run(sendCtx, dryRun)
			if err != nil {
				_ = state.AppendLog(logPath, fmt.Sprintf("usage heartbeat error: %v", err))
				return err
			}
			if result.Status == heartbeat.StatusSent {
				_ = state.AppendLog(logPath, fmt.Sprintf("usage heartbeat sent previous_heartbeat=%s", result.LastSentAt.Format(time.RFC3339)))
			}
			if result.Status == heartbeat.StatusTaskSent {
				_ = state.AppendLog(logPath, fmt.Sprintf("task progress heartbeat sent active_turns=%d", result.ActiveTurnCount))
			}

			// 定时任务和 GUI 子系统可能没有有效的 stdout；状态提示写失败
			// 不能掩盖已经成功完成的心跳检查或消息发送。
			_, _ = fmt.Fprintln(streams.Stdout, formatUsageHeartbeatResult(result))
			return nil
		},
	}

	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Only report whether a usage heartbeat is due")
	cmd.Flags().DurationVar(&interval, "interval", heartbeat.DefaultInterval, "Minimum quiet interval before sending")
	return cmd
}

func formatUsageHeartbeatResult(result heartbeat.Result) string {
	lastSentAt := "尚未发送"
	if !result.LastSentAt.IsZero() {
		lastSentAt = result.LastSentAt.Local().Format("2006-01-02 15:04:05")
	}
	switch result.Status {
	case heartbeat.StatusNoHistory:
		return "已跳过：尚无 Codex 会话文件历史。"
	case heartbeat.StatusRecent:
		return fmt.Sprintf("已跳过：上一次使用率消息时间为 %s。", lastSentAt)
	case heartbeat.StatusQuietHours:
		return "已跳过：当前处于使用率消息静默时段（01:00-08:00）。"
	case heartbeat.StatusAgentActive:
		return "已跳过：最近 30 分钟内检测到 Codex 会话文件更新，或无法确认会话文件状态。"
	case heartbeat.StatusActivityUnknown:
		return "已跳过：无法确认 Codex 会话文件在最近 30 分钟内是否更新。"
	case heartbeat.StatusTaskActive:
		return fmt.Sprintf("已跳过：有 %d 个 Codex 任务仍在运行，尚未到 10 分钟进度报告时间。", result.ActiveTurnCount)
	case heartbeat.StatusTaskWouldSend:
		return fmt.Sprintf("将发送长任务进度：%d 个 Codex 任务仍在运行。", result.ActiveTurnCount)
	case heartbeat.StatusTaskSent:
		return fmt.Sprintf("已发送长任务进度：%d 个 Codex 任务仍在运行。", result.ActiveTurnCount)
	case heartbeat.StatusWouldSend:
		return fmt.Sprintf("将发送使用率消息：上一次使用率消息时间为 %s。", lastSentAt)
	case heartbeat.StatusSent:
		return fmt.Sprintf("已发送使用率消息：上一次使用率消息时间为 %s。", lastSentAt)
	default:
		return "已跳过：无法确定 Codex 飞书通知状态。"
	}
}
