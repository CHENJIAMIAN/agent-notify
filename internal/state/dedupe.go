package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/hellolib/agent-notify/internal/common"
)

const (
	lockTimeout          = 2 * time.Second
	reservationMaxAge    = 24 * time.Hour
	deliveryKeySeparator = "\x00"
)

// Store is a file-backed deduplication store. Hook handlers run in separate
// processes, so reservations and updates are protected by an OS file lock.
type Store struct {
	path string
	mu   sync.Mutex
}

type fileState struct {
	LastSent     map[string]time.Time  `json:"last_sent"`
	Reservations map[string]time.Time  `json:"reservations,omitempty"`
	LastActivity map[string]time.Time  `json:"last_activity,omitempty"`
	ActiveTurns  map[string]ActiveTurn `json:"active_turns,omitempty"`
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

func (s *Store) lockPath() string {
	return s.path + ".lock"
}

func (s *Store) acquireLock() *common.FileLock {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return nil
	}
	return common.AcquireFileLock(s.lockPath(), lockTimeout)
}

func (s *Store) ShouldSend(key string, window time.Duration, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.load()
	if err != nil {
		return true, err
	}
	if last, ok := st.LastSent[key]; ok && now.Sub(last) < window {
		return false, nil
	}
	return true, nil
}

// ReserveSend persists an in-flight reservation so independent hook processes
// cannot emit the same notification concurrently. If the lock cannot be
// acquired within the short timeout, delivery intentionally fails open.
func (s *Store) ReserveSend(key string, window time.Duration, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	lock := s.acquireLock()
	if lock == nil {
		return true, nil
	}
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return true, err
	}
	cleanupReservations(&st, now)

	if last, ok := st.LastSent[key]; ok && now.Sub(last) < window {
		return false, nil
	}
	if reservedAt, ok := st.Reservations[key]; ok && now.Sub(reservedAt) < window {
		return false, nil
	}

	st.Reservations[key] = now
	if err := s.save(st); err != nil {
		return true, err
	}
	return true, nil
}

// MarkSent records a successful delivery, updates the durable activity index
// used by the heartbeat, and prunes only the short-lived dedupe entries.
func (s *Store) MarkSent(key string, window time.Duration, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	lock := s.acquireLock()
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return err
	}
	if window > 0 {
		for sentKey, sentAt := range st.LastSent {
			if now.After(sentAt) && now.Sub(sentAt) > window {
				delete(st.LastSent, sentKey)
			}
		}
	}
	cleanupReservations(&st, now)

	st.LastSent[key] = now
	delete(st.Reservations, key)
	if activityKey := deliveryKeyFromDedupeKey(key); activityKey != "" {
		// 独立 hook 进程可能乱序完成；只保留最新成功发送时间，避免心跳活动时钟回退。
		if previous, found := st.LastActivity[activityKey]; !found || now.After(previous) {
			st.LastActivity[activityKey] = now
		}
	}
	return s.save(st)
}

func (s *Store) ClearReservation(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	lock := s.acquireLock()
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return err
	}
	if _, ok := st.Reservations[key]; !ok {
		return nil
	}
	delete(st.Reservations, key)
	return s.save(st)
}

// LatestSent returns the most recent successful delivery for an agent/channel
// pair. Existing state files have no activity index, so the legacy dedupe map
// remains a backward-compatible fallback until the next successful delivery.
func (s *Store) LatestSent(agent, sender string) (time.Time, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	lock := common.AcquireFileLock(s.lockPath(), lockTimeout)
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return time.Time{}, false, err
	}
	want := deliveryKey(agent, sender)
	if sentAt, ok := st.LastActivity[want]; ok {
		return sentAt, true, nil
	}

	var latest time.Time
	found := false
	for key, sentAt := range st.LastSent {
		if deliveryKeyFromDedupeKey(key) != want {
			continue
		}
		if !found || sentAt.After(latest) {
			latest = sentAt
			found = true
		}
	}
	return latest, found, nil
}

// LatestSentForKey returns the latest successful delivery for one exact
// dedupe key. It is used for per-message cooldowns that must not be affected
// by deliveries for other Codex events.
func (s *Store) LatestSentForKey(key string) (time.Time, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	lock := common.AcquireFileLock(s.lockPath(), lockTimeout)
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return time.Time{}, false, err
	}
	sentAt, found := st.LastSent[key]
	return sentAt, found, nil
}

func (s *Store) load() (fileState, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return newFileState(), nil
	}
	if err != nil {
		return fileState{}, err
	}

	st := newFileState()
	if err := json.Unmarshal(data, &st); err != nil {
		// A torn write from an older version must not permanently silence hooks.
		return newFileState(), nil
	}
	ensureStateMaps(&st)
	return st, nil
}

func (s *Store) save(st fileState) error {
	ensureStateMaps(&st)
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return common.WriteFileAtomic(s.path, data, 0o644)
}

func newFileState() fileState {
	return fileState{
		LastSent:     map[string]time.Time{},
		Reservations: map[string]time.Time{},
		LastActivity: map[string]time.Time{},
		ActiveTurns:  map[string]ActiveTurn{},
	}
}

func ensureStateMaps(st *fileState) {
	if st.LastSent == nil {
		st.LastSent = map[string]time.Time{}
	}
	if st.Reservations == nil {
		st.Reservations = map[string]time.Time{}
	}
	if st.LastActivity == nil {
		st.LastActivity = map[string]time.Time{}
	}
	if st.ActiveTurns == nil {
		st.ActiveTurns = map[string]ActiveTurn{}
	}
}

func cleanupReservations(st *fileState, now time.Time) {
	for key, reservedAt := range st.Reservations {
		if now.After(reservedAt) && now.Sub(reservedAt) > reservationMaxAge {
			delete(st.Reservations, key)
		}
	}
}

func deliveryKey(agent, sender string) string {
	return agent + deliveryKeySeparator + sender
}

func deliveryKeyFromDedupeKey(key string) string {
	if parts := strings.Split(key, deliveryKeySeparator); len(parts) >= 2 {
		return deliveryKey(parts[0], parts[len(parts)-1])
	}

	first := strings.Index(key, ":")
	last := strings.LastIndex(key, ":")
	if first <= 0 || last <= first || last == len(key)-1 {
		return ""
	}
	return deliveryKey(key[:first], key[last+1:])
}
