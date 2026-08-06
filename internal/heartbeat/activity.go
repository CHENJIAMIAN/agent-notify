package heartbeat

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ActivityChecker 判断 Codex 是否仍有近期会话活动，用于抑制空闲使用率消息。
type ActivityChecker interface {
	HasRecentActivity(now time.Time, window time.Duration) bool
}

// ActivityCheckerFunc 让普通函数可作为活动检查器使用。
type ActivityCheckerFunc func(now time.Time, window time.Duration) bool

func (f ActivityCheckerFunc) HasRecentActivity(now time.Time, window time.Duration) bool {
	return f(now, window)
}

// NewCodexTranscriptActivityChecker 通过 Codex 会话转录的最近修改时间判断活动状态。
// 转录目录不可读取时按无活动处理，避免诊断能力影响心跳本身。
func NewCodexTranscriptActivityChecker() ActivityChecker {
	return ActivityCheckerFunc(hasRecentCodexTranscriptActivity)
}

func hasRecentCodexTranscriptActivity(now time.Time, window time.Duration) bool {
	home, err := os.UserHomeDir()
	if err != nil || window <= 0 {
		return false
	}
	root := filepath.Join(home, ".codex", "sessions")
	return hasRecentTranscriptActivity(root, now.Add(-window))
}

func hasRecentTranscriptActivity(root string, cutoff time.Time) bool {
	found := false
	_ = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry == nil || entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".jsonl") {
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.ModTime().Before(cutoff) {
			return nil
		}
		found = true
		return fs.SkipAll
	})
	return found
}
