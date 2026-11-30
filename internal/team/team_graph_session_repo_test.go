package team

import (
	"context"

	"aranea-agents/internal/biz"
)

type memSessionRepo struct {
	sessions map[string]biz.TeamGraphSession
}

func newMemSessionRepo() *memSessionRepo {
	return &memSessionRepo{sessions: make(map[string]biz.TeamGraphSession)}
}

func (m *memSessionRepo) SaveSession(_ context.Context, s biz.TeamGraphSession) error {
	m.sessions[s.ExecID] = s
	return nil
}
func (m *memSessionRepo) UpdateSessionStatus(_ context.Context, execID, status string) error {
	if s, ok := m.sessions[execID]; ok {
		s.Status = status
		m.sessions[execID] = s
	}
	return nil
}
func (m *memSessionRepo) GetSession(_ context.Context, execID string) (biz.TeamGraphSession, error) {
	if s, ok := m.sessions[execID]; ok {
		return s, nil
	}
	return biz.TeamGraphSession{}, biz.ErrNotFound
}
func (m *memSessionRepo) ListActiveSessions(_ context.Context) ([]biz.TeamGraphSession, error) {
	var out []biz.TeamGraphSession
	for _, s := range m.sessions {
		if s.Status == biz.TeamRunStatusRunning || s.Status == biz.TeamRunStatusWaitingHuman {
			out = append(out, s)
		}
	}
	return out, nil
}
func (m *memSessionRepo) DeleteSession(_ context.Context, execID string) error {
	delete(m.sessions, execID)
	return nil
}
func (m *memSessionRepo) MarkOrphanedSessionsTerminal(_ context.Context, execIDs []string) (int, error) {
	n := 0
	for _, id := range execIDs {
		s, ok := m.sessions[id]
		if ok && s.Status == biz.TeamRunStatusRunning {
			s.Status = biz.TeamRunStatusCancelled
			m.sessions[id] = s
			n++
		}
	}
	return n, nil
}
