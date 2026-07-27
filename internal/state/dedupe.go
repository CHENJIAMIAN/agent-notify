package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Store struct {
	path         string
	mu           sync.Mutex
	reservations map[string]time.Time
}

type fileState struct {
	LastSent map[string]time.Time `json:"last_sent"`
}

func NewStore(path string) *Store {
	return &Store{path: path, reservations: map[string]time.Time{}}
}

func (s *Store) ShouldSend(key string, window time.Duration, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.load()
	if err != nil {
		return false, err
	}

	last, ok := st.LastSent[key]
	if ok && now.Sub(last) < window {
		return false, nil
	}

	return true, nil
}

func (s *Store) ReserveSend(key string, window time.Duration, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.load()
	if err != nil {
		return false, err
	}

	last, ok := st.LastSent[key]
	if ok && now.Sub(last) < window {
		return false, nil
	}
	if reservedAt, ok := s.reservations[key]; ok && now.Sub(reservedAt) < window {
		return false, nil
	}

	s.reservations[key] = now
	return true, nil
}

func (s *Store) MarkSent(key string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.load()
	if err != nil {
		return err
	}

	st.LastSent[key] = now
	delete(s.reservations, key)
	return s.save(st)
}

func (s *Store) ClearReservation(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.reservations, key)
	return nil
}

// LatestSent returns the most recent successful delivery for an agent/channel pair.
// Existing state files store these details in the dedupe key, so this remains
// backward compatible with notification history written before heartbeat support.
func (s *Store) LatestSent(agent, sender string) (time.Time, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.load()
	if err != nil {
		return time.Time{}, false, err
	}

	prefix := agent + ":"
	suffix := ":" + sender
	var latest time.Time
	found := false
	for key, sentAt := range st.LastSent {
		if !strings.HasPrefix(key, prefix) || !strings.HasSuffix(key, suffix) {
			continue
		}
		if !found || sentAt.After(latest) {
			latest = sentAt
			found = true
		}
	}

	return latest, found, nil
}

func (s *Store) load() (fileState, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return fileState{LastSent: map[string]time.Time{}}, nil
	}
	if err != nil {
		return fileState{}, err
	}

	var st fileState
	if err := json.Unmarshal(data, &st); err != nil {
		return fileState{}, err
	}
	if st.LastSent == nil {
		st.LastSent = map[string]time.Time{}
	}
	return st, nil
}

func (s *Store) save(st fileState) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(s.path, data, 0o644)
}
