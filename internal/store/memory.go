package store

import (
	"context"
	"sort"
	"sync"
	"time"
)

// Memory is an in-memory Store for local development and tests.
type Memory struct {
	mu                   sync.RWMutex
	states               map[string]RingState // key: app + "\x00" + ring
	history              []HistoryEntry
	groups               map[string]Group
	missions             map[string]MissionRecord
	topologyEdges        map[string]TopologyEdge
	topologySuppressions map[string]TopologyEdge
	windows              map[string]MaintenanceWindow // key: id
	signoffs             map[string]Signoff           // key: app + "\x00" + ring + "\x00" + version
	qaReports            map[string]QAReport          // key: app + "\x00" + ring
	testKits             map[string]TestKit           // key: app + "\x00" + ring + "\x00" + version
	pending              map[int64]PendingOp
	securityScans        map[string]SecurityScan   // key: app, version, kind, scanner
	securityWaivers      map[string]SecurityWaiver // key: id
	audit                []AuditEvent
	nextID               int64
	nextOpID             int64
	nextAuditID          int64
	now                  func() time.Time

	lockMu sync.Mutex
	locks  map[string]*sync.Mutex
}

// NewMemory returns an empty in-memory store.
func NewMemory() *Memory {
	return NewMemoryWithClock(time.Now)
}

// NewMemoryWithClock returns an empty in-memory store that reads the current
// time from clock. Tests that drive the promoter with a fake clock should build
// their store this way, so the two agree on "now" — a store left on time.Now
// prunes or expires records against the real date and turns such a test into a
// time bomb (a window created around a fixed fake date is pruned for good once
// the real date passes it by pruneWindowAfter).
func NewMemoryWithClock(clock func() time.Time) *Memory {
	return &Memory{
		states:               make(map[string]RingState),
		groups:               make(map[string]Group),
		missions:             make(map[string]MissionRecord),
		topologyEdges:        make(map[string]TopologyEdge),
		topologySuppressions: make(map[string]TopologyEdge),
		windows:              make(map[string]MaintenanceWindow),
		signoffs:             make(map[string]Signoff),
		qaReports:            make(map[string]QAReport),
		testKits:             make(map[string]TestKit),
		pending:              make(map[int64]PendingOp),
		securityScans:        make(map[string]SecurityScan),
		securityWaivers:      make(map[string]SecurityWaiver),
		nextID:               1,
		nextOpID:             1,
		nextAuditID:          1,
		now:                  clock,
		locks:                make(map[string]*sync.Mutex),
	}
}

// Lock implements Store with a per-key in-process mutex. This is only correct
// within a single process; production multi-replica correctness comes from the
// Postgres implementation's advisory locks.
func (m *Memory) Lock(_ context.Context, key string) (func(), error) {
	m.lockMu.Lock()
	l, ok := m.locks[key]
	if !ok {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	m.lockMu.Unlock()

	l.Lock()
	return l.Unlock, nil
}

func stateKey(app, ring string) string { return app + "\x00" + ring }

// GetRingState implements Store.
func (m *Memory) GetRingState(_ context.Context, app, ring string) (RingState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.states[stateKey(app, ring)]
	if !ok {
		return RingState{}, ErrNotFound
	}
	return s, nil
}

// UpsertRingState implements Store. The AutoPromote setting is preserved from
// any existing row — it changes only via SetAutoPromote.
func (m *Memory) UpsertRingState(_ context.Context, state RingState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state.UpdatedAt = m.now().UTC()
	if prev, ok := m.states[stateKey(state.App, state.Ring)]; ok {
		state.AutoPromote = prev.AutoPromote
	}
	m.states[stateKey(state.App, state.Ring)] = state
	return nil
}

// SetAutoPromote implements Store.
func (m *Memory) SetAutoPromote(_ context.Context, app, ring string, enabled bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.states[stateKey(app, ring)]
	if !ok {
		s = RingState{App: app, Ring: ring, UpdatedAt: m.now().UTC()}
	}
	s.AutoPromote = enabled
	m.states[stateKey(app, ring)] = s
	return nil
}

// AddHistory implements Store.
func (m *Memory) AddHistory(_ context.Context, entry HistoryEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry.ID = m.nextID
	m.nextID++
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = m.now().UTC()
	}
	m.history = append(m.history, entry)
	if entry.Logs != "" {
		m.trimFailureLogsLocked(entry.App)
	}
	return nil
}

// trimFailureLogsLocked keeps detailed logs on only the newest KeepFailureLogs
// entries of an app, clearing older ones. Callers must hold m.mu.
func (m *Memory) trimFailureLogsLocked(app string) {
	kept := 0
	for i := len(m.history) - 1; i >= 0; i-- {
		e := &m.history[i]
		if e.App != app || e.Logs == "" {
			continue
		}
		kept++
		if kept > KeepFailureLogs {
			e.Logs = ""
		}
	}
}

// ListHistory implements Store, newest first. Logs are omitted.
func (m *Memory) ListHistory(_ context.Context, app string) ([]HistoryEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []HistoryEntry
	for _, e := range m.history {
		if e.App == app {
			e.Logs = ""
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

// GetHistoryEntry implements Store.
func (m *Memory) GetHistoryEntry(_ context.Context, app string, id int64) (HistoryEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, e := range m.history {
		if e.ID == id && e.App == app {
			return e, nil
		}
	}
	return HistoryEntry{}, ErrNotFound
}

// SetHistoryDiagnosis implements Store.
func (m *Memory) SetHistoryDiagnosis(_ context.Context, id int64, diagnosis string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.history {
		if m.history[i].ID == id {
			m.history[i].Diagnosis = diagnosis
			return nil
		}
	}
	return ErrNotFound
}

// ListGroups implements Store, ordered by name (then ID for stability).
func (m *Memory) ListGroups(_ context.Context) ([]Group, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Group, 0, len(m.groups))
	for _, g := range m.groups {
		g.Apps = append([]string(nil), g.Apps...)
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// CreateGroup implements Store.
func (m *Memory) CreateGroup(_ context.Context, g Group) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	g.Apps = append([]string(nil), g.Apps...)
	g.UpdatedAt = m.now().UTC()
	m.groups[g.ID] = g
	return nil
}

// UpdateGroup implements Store.
func (m *Memory) UpdateGroup(_ context.Context, g Group) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.groups[g.ID]; !ok {
		return ErrNotFound
	}
	g.Apps = append([]string(nil), g.Apps...)
	g.UpdatedAt = m.now().UTC()
	m.groups[g.ID] = g
	return nil
}

// DeleteGroup implements Store.
func (m *Memory) DeleteGroup(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.groups[id]; !ok {
		return ErrNotFound
	}
	delete(m.groups, id)
	return nil
}

func topologyKey(from, to string) string { return from + "\x00" + to }

// ListTopologyEdges implements Store.
func (m *Memory) ListTopologyEdges(_ context.Context) ([]TopologyEdge, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return topologyEdgesSorted(m.topologyEdges), nil
}

// AddTopologyEdge implements Store.
func (m *Memory) AddTopologyEdge(_ context.Context, from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.topologyEdges[topologyKey(from, to)] = TopologyEdge{From: from, To: to}
	return nil
}

// DeleteTopologyEdge implements Store.
func (m *Memory) DeleteTopologyEdge(_ context.Context, from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.topologyEdges, topologyKey(from, to))
	return nil
}

// ListTopologySuppressions implements Store.
func (m *Memory) ListTopologySuppressions(_ context.Context) ([]TopologyEdge, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return topologyEdgesSorted(m.topologySuppressions), nil
}

// AddTopologySuppression implements Store.
func (m *Memory) AddTopologySuppression(_ context.Context, from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.topologySuppressions[topologyKey(from, to)] = TopologyEdge{From: from, To: to}
	return nil
}

// DeleteTopologySuppression implements Store.
func (m *Memory) DeleteTopologySuppression(_ context.Context, from, to string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.topologySuppressions, topologyKey(from, to))
	return nil
}

func topologyEdgesSorted(edges map[string]TopologyEdge) []TopologyEdge {
	out := make([]TopologyEdge, 0, len(edges))
	for _, edge := range edges {
		out = append(out, edge)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		return out[i].To < out[j].To
	})
	return out
}

// pruneWindow is how long an ended maintenance window is retained before a
// later create prunes it.
const pruneWindowAfter = 7 * 24 * time.Hour

// CreateMaintenanceWindow implements Store. It also prunes windows that ended
// more than pruneWindowAfter ago so the map does not grow without bound.
func (m *Memory) CreateMaintenanceWindow(_ context.Context, w MaintenanceWindow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w.CreatedAt.IsZero() {
		w.CreatedAt = m.now().UTC()
	}
	m.windows[w.ID] = w
	cutoff := m.now().Add(-pruneWindowAfter)
	for id, existing := range m.windows {
		if existing.EndsAt.Before(cutoff) {
			delete(m.windows, id)
		}
	}
	return nil
}

// ListMaintenanceWindows implements Store, newest first (by StartsAt then ID).
func (m *Memory) ListMaintenanceWindows(_ context.Context, app string) ([]MaintenanceWindow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []MaintenanceWindow
	for _, w := range m.windows {
		if w.App == app {
			out = append(out, w)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartsAt.Equal(out[j].StartsAt) {
			return out[i].StartsAt.After(out[j].StartsAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

// DeleteMaintenanceWindow implements Store (scoped to the owning app).
func (m *Memory) DeleteMaintenanceWindow(_ context.Context, app, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.windows[id]
	if !ok || w.App != app {
		return ErrNotFound
	}
	delete(m.windows, id)
	return nil
}

func signoffKey(app, ring, version string) string {
	return app + "\x00" + ring + "\x00" + version
}

// UpsertSignoff implements Store.
func (m *Memory) UpsertSignoff(_ context.Context, s Signoff) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.UpdatedAt = m.now().UTC()
	m.signoffs[signoffKey(s.App, s.Ring, s.Version)] = s
	return nil
}

// GetSignoff implements Store.
func (m *Memory) GetSignoff(_ context.Context, app, ring, version string) (Signoff, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.signoffs[signoffKey(app, ring, version)]
	if !ok {
		return Signoff{}, ErrNotFound
	}
	return s, nil
}

// ListSignoffs implements Store, newest first.
func (m *Memory) ListSignoffs(_ context.Context, app string) ([]Signoff, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Signoff
	for _, s := range m.signoffs {
		if s.App == app {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func qaReportKey(app, ring string) string {
	return app + "\x00" + ring
}

// UpsertQAReport implements Store.
func (m *Memory) UpsertQAReport(_ context.Context, r QAReport) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.UpdatedAt = m.now().UTC()
	if r.CheckedAt.IsZero() {
		r.CheckedAt = r.UpdatedAt
	}
	m.qaReports[qaReportKey(r.App, r.Ring)] = r
	return nil
}

// ListQAReports implements Store, newest first. Empty app lists every report.
func (m *Memory) ListQAReports(_ context.Context, app string) ([]QAReport, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []QAReport
	for _, r := range m.qaReports {
		if app == "" || r.App == app {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// CreatePendingOp implements Store.
func (m *Memory) CreatePendingOp(_ context.Context, op PendingOp) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	op.ID = m.nextOpID
	m.nextOpID++
	if op.StartedAt.IsZero() {
		op.StartedAt = m.now().UTC()
	}
	m.pending[op.ID] = op
	return op.ID, nil
}

// GetPendingOp implements Store.
func (m *Memory) GetPendingOp(_ context.Context, id int64) (PendingOp, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	op, ok := m.pending[id]
	if !ok {
		return PendingOp{}, ErrNotFound
	}
	return op, nil
}

// DeletePendingOp implements Store (idempotent).
func (m *Memory) DeletePendingOp(_ context.Context, id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.pending, id)
	return nil
}

// ListPendingOps implements Store, oldest first.
func (m *Memory) ListPendingOps(_ context.Context) ([]PendingOp, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]PendingOp, 0, len(m.pending))
	for _, op := range m.pending {
		out = append(out, op)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// AppendAudit implements Store.
func (m *Memory) AppendAudit(_ context.Context, e AuditEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.ID = m.nextAuditID
	m.nextAuditID++
	if e.OccurredAt.IsZero() {
		e.OccurredAt = m.now().UTC()
	}
	m.audit = append(m.audit, e)
	return nil
}

// ListAudit implements Store, newest first.
func (m *Memory) ListAudit(_ context.Context, f AuditFilter) ([]AuditEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	limit := clampAuditLimit(f.Limit)
	out := make([]AuditEvent, 0, limit)
	for i := len(m.audit) - 1; i >= 0 && len(out) < limit; i-- {
		e := m.audit[i]
		if f.BeforeID > 0 && e.ID >= f.BeforeID {
			continue
		}
		if (f.App != "" && e.App != f.App) ||
			(f.Ring != "" && e.Ring != f.Ring) ||
			(f.Category != "" && e.Category != f.Category) ||
			(f.Actor != "" && e.Actor != f.Actor) {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// Close implements Store.
func (m *Memory) Close() error { return nil }

// SaveTestKit implements Store.
func (m *Memory) SaveTestKit(_ context.Context, k TestKit) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k.CreatedAt = m.now().UTC()
	k.Plan = nil
	k.Links = append([]TestLink(nil), k.Links...)
	m.testKits[signoffKey(k.App, k.Ring, k.Version)] = k

	// Trim the ring to its newest KeepTestKits kits.
	var ring []TestKit
	for _, o := range m.testKits {
		if o.App == k.App && o.Ring == k.Ring {
			ring = append(ring, o)
		}
	}
	if len(ring) > KeepTestKits {
		sort.Slice(ring, func(i, j int) bool { return ring[i].CreatedAt.After(ring[j].CreatedAt) })
		for _, o := range ring[KeepTestKits:] {
			delete(m.testKits, signoffKey(o.App, o.Ring, o.Version))
		}
	}
	return nil
}

// GetTestKit implements Store.
func (m *Memory) GetTestKit(_ context.Context, app, ring, version string) (TestKit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	k, ok := m.testKits[signoffKey(app, ring, version)]
	if !ok {
		return TestKit{}, ErrNotFound
	}
	k.Links = append([]TestLink(nil), k.Links...)
	if k.Plan != nil {
		p := *k.Plan
		k.Plan = &p
	}
	return k, nil
}

// SetTestPlan implements Store.
func (m *Memory) SetTestPlan(_ context.Context, app, ring, version string, plan TestPlan) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := signoffKey(app, ring, version)
	k, ok := m.testKits[key]
	if !ok {
		return ErrNotFound
	}
	k.Plan = &plan
	m.testKits[key] = k
	return nil
}
