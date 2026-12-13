package store

import (
	"context"
	"fmt"
	"sort"
)

func missionKey(app, id string) string { return app + "\x00" + id }

// ListMissions implements Store.
func (m *Memory) ListMissions(_ context.Context) ([]MissionRecord, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]MissionRecord, 0, len(m.missions))
	for _, r := range m.missions {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return missionKey(out[i].App, out[i].ID) < missionKey(out[j].App, out[j].ID)
	})
	return out, nil
}

// SaveMission implements Store.
func (m *Memory) SaveMission(_ context.Context, r MissionRecord) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := missionKey(r.App, r.ID)
	if old, ok := m.missions[k]; ok {
		r.CreatedAt = old.CreatedAt
	} else if r.CreatedAt.IsZero() {
		r.CreatedAt = m.now().UTC()
	}
	m.missions[k] = r
	return nil
}

// DeleteMission implements Store.
func (m *Memory) DeleteMission(_ context.Context, app, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := missionKey(app, id)
	if _, ok := m.missions[k]; !ok {
		return ErrNotFound
	}
	delete(m.missions, k)
	return nil
}

// ListMissions implements Store.
func (p *Postgres) ListMissions(ctx context.Context) ([]MissionRecord, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT app, id, spec, created_at FROM mission ORDER BY created_at, app, id`)
	if err != nil {
		return nil, fmt.Errorf("list missions: %w", err)
	}
	defer rows.Close()
	out := []MissionRecord{}
	for rows.Next() {
		var r MissionRecord
		if err := rows.Scan(&r.App, &r.ID, &r.Spec, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan mission: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveMission implements Store.
func (p *Postgres) SaveMission(ctx context.Context, r MissionRecord) error {
	const q = `INSERT INTO mission (app, id, spec) VALUES ($1, $2, $3)
ON CONFLICT (app, id) DO UPDATE SET spec = EXCLUDED.spec`
	if _, err := p.db.ExecContext(ctx, q, r.App, r.ID, r.Spec); err != nil {
		return fmt.Errorf("save mission: %w", err)
	}
	return nil
}

// DeleteMission implements Store.
func (p *Postgres) DeleteMission(ctx context.Context, app, id string) error {
	res, err := p.db.ExecContext(ctx, `DELETE FROM mission WHERE app = $1 AND id = $2`, app, id)
	if err != nil {
		return fmt.Errorf("delete mission: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}
