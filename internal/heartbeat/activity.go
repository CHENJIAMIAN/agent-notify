package heartbeat

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ActivityChecker 判断 Codex 会话文件是否存在近期活动，用于抑制空闲使用率消息。
type ActivityChecker interface {
	HasRecentActivity(now time.Time, window time.Duration) bool
}

// ActivityCheckerFunc 让普通函数可作为活动检查器使用。
type ActivityCheckerFunc func(now time.Time, window time.Duration) bool

func (f ActivityCheckerFunc) HasRecentActivity(now time.Time, window time.Duration) bool {
	return f(now, window)
}

// NewCodexTranscriptActivityChecker 通过 Codex 会话转录的最近修改时间判断活动状态。
// 只有能读取到至少一个 JSONL 且所有文件均早于窗口时才判定为空闲；不可读取、目录
// 不存在或没有会话文件都按有活动处理，避免无法验证时误发使用率消息。
func NewCodexTranscriptActivityChecker() ActivityChecker {
	return ActivityCheckerFunc(hasRecentCodexTranscriptActivity)
}

func hasRecentCodexTranscriptActivity(now time.Time, window time.Duration) bool {
	home, err := os.UserHomeDir()
	if err != nil || window <= 0 {
		return true
	}
	root := filepath.Join(home, ".codex", "sessions")
	return hasRecentTranscriptActivity(root, now.Add(-window))
}

func hasRecentTranscriptActivity(root string, cutoff time.Time) bool {
	foundSession := false
	unknown := false
	recent := false
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry == nil {
			unknown = true
			return fs.SkipAll
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), ".jsonl") {
			return nil
		}
		foundSession = true
		info, err := entry.Info()
		if err != nil {
			unknown = true
			return fs.SkipAll
		}
		if info.ModTime().Before(cutoff) {
			return nil
		}
		recent = true
		return fs.SkipAll
	})
	return err != nil || unknown || !foundSession || recent
}
