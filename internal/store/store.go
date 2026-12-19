// Package store persists per-(application, ring) state and an append-only
// promotion history. Two implementations are provided: an in-memory store for
// local development / tests and a Postgres store for production.
package store

import (
	"context"
	"errors"
	"time"
)

// Action names recorded in history.
const (
	ActionSeed     = "seed"
	ActionPromote  = "promote"
	ActionRollback = "rollback"
	// ActionRestart restarts a ring's running instances on the version they
	// already run. It never changes current/previous version.
	ActionRestart = "restart"
)

// Result values recorded in history.
const (
	ResultSuccess = "success"
	ResultFailure = "failure"
)

// Sign-off decision values for the QA / release Go-No-Go gate.
const (
	DecisionGo   = "go"
	DecisionNoGo = "no_go"
)

// QA agent workflow verdicts (align with Grafana gate states so the UI can
// reuse the same go / check / no-go vocabulary).
const (
	QAVerdictGo      = "go"
	QAVerdictCheck   = "check"
	QAVerdictNoGo    = "no_go"
	QAVerdictUnknown = "unknown"
)

// ErrNotFound is returned when a ring state does not yet exist.
var ErrNotFound = errors.New("ring state not found")

// RingState is the tracked state of one application in one ring.
type RingState struct {
	App             string `json:"app"`
	Ring            string `json:"ring"`
	CurrentVersion  string `json:"current_version"`
	PreviousVersion string `json:"previous_version"`
	Healthy         bool   `json:"healthy"`
	// AutoPromote: when a version lands healthy in this ring, it is promoted
	// onward to the next ring automatically. This is a setting, not deploy
	// state: it is changed ONLY via SetAutoPromote — UpsertRingState leaves it
	// untouched.
	AutoPromote bool      `json:"auto_promote"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Group is a user-defined collection of applications, shared by every user of
// this control plane (persisted server-side, not in the browser).
type Group struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Apps      []string  `json:"apps"`
	UpdatedAt time.Time `json:"updated_at"`
}

// MissionRecord is a mission created from the console (config missions live
// in the config file). Spec is the mission as JSON (config.MissionConfig).
type MissionRecord struct {
	App       string    `json:"app"`
	ID        string    `json:"id"`
	Spec      string    `json:"spec"`
	CreatedAt time.Time `json:"created_at"`
}

// TopologyEdge is a directed relationship between two managed applications.
type TopologyEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// HistoryEntry is one recorded seed / promote / rollback event.
type HistoryEntry struct {
	ID          int64  `json:"id"`
	App         string `json:"app"`
	Ring        string `json:"ring"`
	Action      string `json:"action"`
	FromVersion string `json:"from_version"`
	ToVersion   string `json:"to_version"`
	Result      string `json:"result"`
	Message     string `json:"message"`
	// CorrelationID ties this entry to the audit events recorded during the
	// same operation (empty on rows that predate the audit ledger).
	CorrelationID string `json:"correlation_id,omitempty"`
	// Diagnosis is the stored AI explanation of a failed entry (empty until
	// someone asks for one). Persisted so every user sees the same answer and
	// it survives restarts.
	Diagnosis string `json:"diagnosis,omitempty"`
	// Logs holds the step-by-step logs captured when this entry failed, so AI
	// diagnosis has real evidence even after the in-memory job is gone. Kept
	// only for the newest KeepFailureLogs failures per app (older entries are
	// trimmed back to ""); never serialized to API clients.
	Logs      string    `json:"-"`
	CreatedAt time.Time `json:"created_at"`
}

// KeepFailureLogs is how many recent failures per application retain their
// detailed step logs (older ones keep only the summary fields).
const KeepFailureLogs = 3

// MaintenanceWindow is an operator-created ad-hoc window during which
// deploys/promotions into a ring (or all guarded rings) are permitted. It
// complements the recurring windows an app defines in config: a promotion is
// allowed when "now" falls inside EITHER source. A window with an empty Ring
// applies to every ring the app's maintenance-window gate guards.
type MaintenanceWindow struct {
	ID        string    `json:"id"`
	App       string    `json:"app"`
	Ring      string    `json:"ring"` // "" = all guarded rings
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Reason    string    `json:"reason"`
	CreatedBy string    `json:"created_by"`
	CreatedAt time.Time `json:"created_at"`
}

// Active reports whether the window covers instant t.
func (w MaintenanceWindow) Active(t time.Time) bool {
	return !t.Before(w.StartsAt) && t.Before(w.EndsAt)
}

// Covers reports whether the window applies to the given target ring (an empty
// window Ring matches every ring).
func (w MaintenanceWindow) Covers(ring string) bool {
	return w.Ring == "" || w.Ring == ring
}

// Signoff is the QA / release-engineer Go-No-Go decision for one exact
// (app, ring, version). A promotion into a gated ring requires a stored GO for
// the version being promoted. There is at most one sign-off per key (the latest
// decision replaces any earlier one).
type Signoff struct {
	App      string `json:"app"`
	Ring     string `json:"ring"`
	Version  string `json:"version"`
	Decision string `json:"decision"` // DecisionGo | DecisionNoGo
	// Engineer is the release engineer who recorded the decision.
	Engineer string `json:"engineer"`
	// QAStatus captures the QA outcome the sign-off attests to (free text, e.g.
	// "passed", "passed-with-waivers").
	QAStatus  string    `json:"qa_status"`
	Note      string    `json:"note,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// IsGo reports whether the decision authorizes promotion.
func (s Signoff) IsGo() bool { return s.Decision == DecisionGo }

// QAReport is the latest status an external QA agent posted for one
// (app, ring). Ring may be empty for an app-level summary. The agent reports
// whether a workflow is go/no-go and whether the environment is up — the two
// signals operators care about before promoting.
type QAReport struct {
	App string `json:"app"`
	// Ring is the environment the report covers, or "" for an app-wide summary.
	Ring string `json:"ring,omitempty"`
	// WorkflowVerdict is go | check | no_go | unknown.
	WorkflowVerdict string `json:"workflow_verdict"`
	EnvHealthy      *bool  `json:"env_healthy,omitempty"`
	// Summary is a one-line human status (e.g. "E2E red on int").
	Summary string `json:"summary,omitempty"`
	// Detail is optional free-form evidence (plain text or JSON).
	Detail string `json:"detail,omitempty"`
	// Source is the reporting agent name (from config qa_agent.name).
	Source    string    `json:"source"`
	CheckedAt time.Time `json:"checked_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// PendingOp is the write-ahead record of a deploy operation in flight: created
// just before the deploy starts and deleted once the operation records its
// outcome. A row still present at start-up therefore means a previous process
// died mid-operation — its outcome was never written to ring state or history —
// and must be recovered (see promoter.ResumePendingOp). Without this journal, a
// restart during a deploy silently loses the result: the deploy itself (running
// out-of-process, e.g. a Kubernetes Job) may well land, but nothing records it.
type PendingOp struct {
	ID     int64  `json:"id"`
	App    string `json:"app"`
	Ring   string `json:"ring"`   // target ring being deployed to
	Action string `json:"action"` // ActionSeed | ActionPromote | ActionRollback | ActionRestart
	// FromRing is the promotion's source ring ("" for seed/rollback).
	FromRing string `json:"from_ring"`
	// Version is the effective version being deployed to Ring.
	Version string `json:"version"`
	// PrevVersion is Ring's version before this operation, recorded so recovery
	// can write the same state transition the operation would have.
	PrevVersion string    `json:"prev_version"`
	StartedAt   time.Time `json:"started_at"`
	// CorrelationID ties the journaled operation to its audit events, so a
	// recovered operation's outcome lands under the same correlation.
	CorrelationID string `json:"correlation_id,omitempty"`
}

// TestLink is one place an operator can go to try or inspect a deployed
// version: the web UI, a TestFlight build, an artifact, the workflow run.
type TestLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
	// Kind is a coarse category the UI uses for icon and grouping: web, ios,
	// android, api, docs, dashboard, release, artifact, ci or other.
	Kind string `json:"kind"`
	// Source says where the link came from: config, health (the ring's health
	// host), run (the deploy's execution), log (found in the deploy logs).
	Source string `json:"source"`
	// Why is the AI's one-line reason for recommending the link (AI picks only).
	Why string `json:"why,omitempty"`
}

// TestPlan is the AI's suggestion of how to test one deployed version: a short
// summary, a checklist, and the links worth opening — chosen only from the
// kit's own candidate links, never invented.
type TestPlan struct {
	Summary     string     `json:"summary"`
	Checklist   []string   `json:"checklist"`
	Links       []TestLink `json:"links"`
	GeneratedAt time.Time  `json:"generated_at"`
}

// TestKit is what a healthy deploy of one exact (App, Ring, Version) produced:
// the links discovered at deploy time and a log excerpt to plan tests from.
// Keyed by version, so a rollback finds the kit of the version it restores.
type TestKit struct {
	App     string     `json:"app"`
	Ring    string     `json:"ring"`
	Version string     `json:"version"`
	Links   []TestLink `json:"links"`
	// LogExcerpt is the slice of the deploy logs kept as AI evidence (the
	// lines carrying URLs plus the tail). Never serialized to API clients.
	LogExcerpt string    `json:"-"`
	Plan       *TestPlan `json:"plan,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// KeepTestKits is how many versions' test kits each (app, ring) retains.
const KeepTestKits = 10

// Actor types recorded on audit events.
const (
	ActorHuman  = "human"
	ActorAgent  = "agent"
	ActorSystem = "system"
)

// Audit event categories.
const (
	AuditOperation     = "operation"      // seed / promote / rollback outcomes
	AuditGate          = "gate"           // a promotion gate's verdict
	AuditOverride      = "override"       // a human overruled a blocking gate
	AuditConfig        = "config"         // settings changed at runtime
	AuditAgentDecision = "agent_decision" // a Ring Agent decision record
	AuditPipeline      = "pipeline"       // a multi-app pipeline run's lifecycle
	AuditSecurity      = "security"       // security scans recorded, waivers granted/revoked
)

// AuditEvent is one append-only entry in the audit ledger: who did what, to
// which app/ring/version, under which operation (correlation id). Detail is a
// JSON blob whose shape belongs to the emitter; the store treats it as opaque.
type AuditEvent struct {
	ID            int64     `json:"id"`
	OccurredAt    time.Time `json:"occurred_at"`
	CorrelationID string    `json:"correlation_id,omitempty"`
	ActorType     string    `json:"actor_type"`
	Actor         string    `json:"actor"`
	App           string    `json:"app,omitempty"`
	Ring          string    `json:"ring,omitempty"`
	Category      string    `json:"category"`
	Action        string    `json:"action"`
	Version       string    `json:"version,omitempty"`
	Detail        string    `json:"detail,omitempty"`
}

// AuditFilter narrows and pages a ListAudit query. Zero-value fields are
// ignored. Paging is keyset-based: BeforeID returns rows with ID < BeforeID
// (0 = newest page). Limit is clamped by implementations to a sane maximum.
type AuditFilter struct {
	App      string
	Ring     string
	Category string
	Actor    string
	BeforeID int64
	Limit    int
}

// Audit paging bounds shared by implementations.
const (
	AuditDefaultLimit = 50
	AuditMaxLimit     = 500
)

// clampAuditLimit applies the shared default/max to a requested page size.
func clampAuditLimit(n int) int {
	switch {
	case n <= 0:
		return AuditDefaultLimit
	case n > AuditMaxLimit:
		return AuditMaxLimit
	}
	return n
}

// Store is the persistence interface. Implementations must be safe for
// concurrent use.
type Store interface {
	// GetRingState returns the state for one (app, ring). It returns
	// ErrNotFound if no state has been recorded yet.
	GetRingState(ctx context.Context, app, ring string) (RingState, error)
	// UpsertRingState creates or replaces the deploy state for
	// (state.App, state.Ring). It never modifies the AutoPromote setting.
	UpsertRingState(ctx context.Context, state RingState) error
	// SetAutoPromote flips the auto-promote setting for (app, ring), creating
	// the row (with empty versions) if none exists yet.
	SetAutoPromote(ctx context.Context, app, ring string, enabled bool) error
	// AddHistory appends an entry to the history log. Storing an entry with
	// Logs also trims logs of older entries beyond the newest KeepFailureLogs
	// for that app.
	AddHistory(ctx context.Context, entry HistoryEntry) error
	// ListHistory returns the history for an application, newest first. Logs
	// are omitted (potentially large) — use GetHistoryEntry for them.
	ListHistory(ctx context.Context, app string) ([]HistoryEntry, error)
	// GetHistoryEntry returns one history entry of an application, including
	// its Logs. It returns ErrNotFound when no such entry exists (or it
	// belongs to another app).
	GetHistoryEntry(ctx context.Context, app string, id int64) (HistoryEntry, error)
	// SetHistoryDiagnosis stores the AI diagnosis for a history entry. It
	// returns ErrNotFound when the entry does not exist.
	SetHistoryDiagnosis(ctx context.Context, id int64, diagnosis string) error
	// SaveTestKit creates or replaces the kit for (k.App, k.Ring, k.Version),
	// clearing any stored plan (it was made from the replaced evidence), and
	// trims the ring to its newest KeepTestKits kits.
	SaveTestKit(ctx context.Context, k TestKit) error
	// GetTestKit returns the kit of one (app, ring, version), including its
	// LogExcerpt. It returns ErrNotFound when none was saved.
	GetTestKit(ctx context.Context, app, ring, version string) (TestKit, error)
	// SetTestPlan stores the AI test plan on an existing kit. It returns
	// ErrNotFound when the kit does not exist.
	SetTestPlan(ctx context.Context, app, ring, version string, plan TestPlan) error
	// ListGroups returns all application groups, ordered by name.
	ListGroups(ctx context.Context) ([]Group, error)
	// CreateGroup stores a new group (the caller assigns a unique ID).
	CreateGroup(ctx context.Context, g Group) error
	// UpdateGroup replaces an existing group's name and members. It returns
	// ErrNotFound when no group with g.ID exists.
	UpdateGroup(ctx context.Context, g Group) error
	// DeleteGroup removes a group. It returns ErrNotFound when absent.
	DeleteGroup(ctx context.Context, id string) error
	// ListMissions returns the missions created from the console, oldest first.
	ListMissions(ctx context.Context) ([]MissionRecord, error)
	// SaveMission creates or replaces the mission (m.App, m.ID).
	SaveMission(ctx context.Context, m MissionRecord) error
	// DeleteMission removes a mission. It returns ErrNotFound when absent.
	DeleteMission(ctx context.Context, app, id string) error
	// ListTopologyEdges returns user-defined topology edges.
	ListTopologyEdges(ctx context.Context) ([]TopologyEdge, error)
	// AddTopologyEdge creates a user-defined topology edge. Duplicate additions
	// are idempotent.
	AddTopologyEdge(ctx context.Context, from, to string) error
	// DeleteTopologyEdge removes a user-defined topology edge.
	DeleteTopologyEdge(ctx context.Context, from, to string) error
	// ListTopologySuppressions returns configuration topology edges hidden by an
	// operator.
	ListTopologySuppressions(ctx context.Context) ([]TopologyEdge, error)
	// AddTopologySuppression hides a configuration topology edge.
	AddTopologySuppression(ctx context.Context, from, to string) error
	// DeleteTopologySuppression restores a configuration topology edge.
	DeleteTopologySuppression(ctx context.Context, from, to string) error
	// CreateMaintenanceWindow stores an operator-created ad-hoc window (the
	// caller assigns a unique ID). Implementations may prune windows that ended
	// well in the past.
	CreateMaintenanceWindow(ctx context.Context, w MaintenanceWindow) error
	// ListMaintenanceWindows returns an app's ad-hoc windows, newest first
	// (including any still-listed expired ones).
	ListMaintenanceWindows(ctx context.Context, app string) ([]MaintenanceWindow, error)
	// DeleteMaintenanceWindow removes one of an app's windows. It returns
	// ErrNotFound when no such window exists for that app.
	DeleteMaintenanceWindow(ctx context.Context, app, id string) error
	// UpsertSignoff stores (or replaces) the Go-No-Go sign-off for the exact
	// (App, Ring, Version) key.
	UpsertSignoff(ctx context.Context, s Signoff) error
	// GetSignoff returns the sign-off for one (app, ring, version). It returns
	// ErrNotFound when none has been recorded.
	GetSignoff(ctx context.Context, app, ring, version string) (Signoff, error)
	// ListSignoffs returns an app's sign-offs, newest first.
	ListSignoffs(ctx context.Context, app string) ([]Signoff, error)
	// UpsertQAReport stores (or replaces) the latest QA agent report for the
	// exact (App, Ring) key. An empty Ring means an app-level summary.
	UpsertQAReport(ctx context.Context, r QAReport) error
	// ListQAReports returns every stored QA report, newest first. When app is
	// non-empty, only that application's reports are returned.
	ListQAReports(ctx context.Context, app string) ([]QAReport, error)
	// UpsertSecurityScan stores (or replaces) the scan for the exact
	// (App, Version, Kind, Scanner) key.
	UpsertSecurityScan(ctx context.Context, s SecurityScan) error
	// ListSecurityScans returns an app's scans, newest first; a non-empty
	// version narrows them to that version.
	ListSecurityScans(ctx context.Context, app, version string) ([]SecurityScan, error)
	// CreateSecurityWaiver stores a new waiver (the caller assigns its ID).
	CreateSecurityWaiver(ctx context.Context, w SecurityWaiver) error
	// ListSecurityWaivers returns an app's waivers (expired ones included),
	// newest first.
	ListSecurityWaivers(ctx context.Context, app string) ([]SecurityWaiver, error)
	// DeleteSecurityWaiver removes one of an app's waivers. It returns
	// ErrNotFound when no such waiver exists for that app.
	DeleteSecurityWaiver(ctx context.Context, app, id string) error
	// CreatePendingOp journals a deploy operation about to start and returns
	// its assigned ID.
	CreatePendingOp(ctx context.Context, op PendingOp) (int64, error)
	// GetPendingOp returns one journaled operation. It returns ErrNotFound when
	// the row no longer exists (its owner finished and cleared it).
	GetPendingOp(ctx context.Context, id int64) (PendingOp, error)
	// DeletePendingOp clears a journaled operation once its outcome is
	// recorded. Deleting an already-cleared row is not an error.
	DeletePendingOp(ctx context.Context, id int64) error
	// ListPendingOps returns every journaled operation, oldest first. At
	// start-up these are the operations a previous process left unfinished.
	ListPendingOps(ctx context.Context) ([]PendingOp, error)
	// AppendAudit appends one event to the audit ledger. The ledger is
	// append-only: no update or delete methods exist.
	AppendAudit(ctx context.Context, e AuditEvent) error
	// ListAudit returns audit events matching the filter, newest first.
	ListAudit(ctx context.Context, f AuditFilter) ([]AuditEvent, error)
	// Lock acquires an exclusive lock for key, blocking until it is held or ctx
	// is done. The returned function releases it. This serializes mutating
	// operations for one application. The Postgres implementation uses a session
	// advisory lock so the guarantee holds across multiple service replicas, not
	// just within one process.
	Lock(ctx context.Context, key string) (unlock func(), err error)
	// Close releases any underlying resources.
	Close() error
}
