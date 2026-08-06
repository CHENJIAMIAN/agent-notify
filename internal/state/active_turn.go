package state

import (
	"errors"
	"sort"
	"strings"
	"time"
)

const activeTurnMaxAge = 24 * time.Hour

// ActiveTurn 只保存发送长任务进度所需的最小元数据。
type ActiveTurn struct {
	Agent     string    `json:"agent"`
	SessionID string    `json:"session_id"`
	TurnID    string    `json:"turn_id,omitempty"`
	StartedAt time.Time `json:"started_at"`
}

// StartActiveTurn 记录会话最新提交的任务轮次。
func (s *Store) StartActiveTurn(agent, sessionID, turnID string, startedAt time.Time) error {
	agent = strings.TrimSpace(agent)
	sessionID = strings.TrimSpace(sessionID)
	if agent == "" || sessionID == "" {
		return nil
	}
	if startedAt.IsZero() {
		startedAt = time.Now()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	lock := s.acquireLock()
	if lock == nil {
		return errors.New("active turn state lock is unavailable")
	}
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return err
	}
	cleanupActiveTurns(&st, startedAt)
	st.ActiveTurns[activeTurnKey(agent, sessionID)] = ActiveTurn{
		Agent:     agent,
		SessionID: sessionID,
		TurnID:    strings.TrimSpace(turnID),
		StartedAt: startedAt,
	}
	return s.save(st)
}

// FinishActiveTurn 清理已完成的轮次，但不会误删同一会话中更新的轮次。
func (s *Store) FinishActiveTurn(agent, sessionID, turnID string) error {
	agent = strings.TrimSpace(agent)
	sessionID = strings.TrimSpace(sessionID)
	if agent == "" || sessionID == "" {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	lock := s.acquireLock()
	if lock == nil {
		return errors.New("active turn state lock is unavailable")
	}
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return err
	}
	key := activeTurnKey(agent, sessionID)
	turn, found := st.ActiveTurns[key]
	if !found {
		return nil
	}
	if expectedTurnID := strings.TrimSpace(turnID); expectedTurnID != "" && turn.TurnID != "" && expectedTurnID != turn.TurnID {
		return nil
	}
	delete(st.ActiveTurns, key)
	return s.save(st)
}

// ActiveTurns 按稳定顺序返回某个 Agent 尚未过期的活动轮次。
func (s *Store) ActiveTurns(agent string, now time.Time) ([]ActiveTurn, error) {
	agent = strings.TrimSpace(agent)
	if agent == "" {
		return nil, nil
	}
	if now.IsZero() {
		now = time.Now()
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	lock := s.acquireLock()
	if lock == nil {
		return nil, errors.New("active turn state lock is unavailable")
	}
	defer lock.Release()

	st, err := s.load()
	if err != nil {
		return nil, err
	}
	before := len(st.ActiveTurns)
	cleanupActiveTurns(&st, now)
	if len(st.ActiveTurns) != before {
		if err := s.save(st); err != nil {
			return nil, err
		}
	}

	turns := make([]ActiveTurn, 0, len(st.ActiveTurns))
	for _, turn := range st.ActiveTurns {
		if turn.Agent == agent {
			turns = append(turns, turn)
		}
	}
	sort.Slice(turns, func(left, right int) bool {
		if turns[left].StartedAt.Equal(turns[right].StartedAt) {
			return turns[left].SessionID < turns[right].SessionID
		}
		return turns[left].StartedAt.Before(turns[right].StartedAt)
	})
	return turns, nil
}

func activeTurnKey(agent, sessionID string) string {
	return agent + deliveryKeySeparator + sessionID
}

func cleanupActiveTurns(st *fileState, now time.Time) {
	for key, turn := range st.ActiveTurns {
		if turn.StartedAt.IsZero() || (now.After(turn.StartedAt) && now.Sub(turn.StartedAt) > activeTurnMaxAge) {
			delete(st.ActiveTurns, key)
		}
	}
}
