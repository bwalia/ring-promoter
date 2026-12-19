package promoter

// Missions: standing goals the AI crew keeps working toward. Each mission
// pairs a metric (latency, uptime, vulnerabilities, accessibility, DORA...)
// with a ring and a target. A background loop measures every mission on an
// interval, marks it met / at risk / missed, records a trend, and works out
// how each release moved it. When a mission slips, the crew is asked for
// suggestions backed by evidence, each with options, trade-offs, impact,
// scope and risk. Nothing is changed on its own: people choose.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/example/ring-promoter/internal/a11y"
	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/llm"
	"github.com/example/ring-promoter/internal/observe"
	"github.com/example/ring-promoter/internal/ring"
	"github.com/example/ring-promoter/internal/store"
)

var (
	ErrMissionNotFound = errors.New("mission not found")
	// ErrMissionReadOnly: built-in and config missions are changed in the
	// config file, not from the console.
	ErrMissionReadOnly = errors.New("mission is defined in config; change it there")
	ErrInvalidMission  = errors.New("invalid mission")
	ErrNoSuggestion    = errors.New("suggestion not found")
)

// Mission statuses.
const (
	MissionMet    = "met"
	MissionAtRisk = "at_risk"
	MissionMissed = "missed"
	MissionNoData = "no_data"
)

// Mission sources.
const (
	SourceBuiltin = "builtin"
	SourceConfig  = "config"
	SourceConsole = "console"
)

// maxMissionPoints bounds each mission's trend: a week at the default 5m.
const maxMissionPoints = 2016

// autoSuggestGap is the least time between two automatic crew requests for
// the same mission.
const autoSuggestGap = 6 * time.Hour

// MissionPoint is one measurement.
type MissionPoint struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

// ReleaseImpact is how one release moved a mission.
type ReleaseImpact struct {
	At      time.Time `json:"at"`
	Action  string    `json:"action"`
	Version string    `json:"version"`
	Ring    string    `json:"ring"`
	Before  float64   `json:"before"`
	After   float64   `json:"after"`
	// Effect is improved, regressed or flat.
	Effect string `json:"effect"`
}

// MissionSolution is one way to act on a suggestion.
type MissionSolution struct {
	Title     string `json:"title"`
	Approach  string `json:"approach"`
	Tradeoffs string `json:"tradeoffs"`
	Impact    string `json:"impact"` // low | medium | high
	Scope     string `json:"scope"`  // small | medium | large
	Risk      string `json:"risk"`   // low | medium | high
}

// MissionSuggestion is one opportunity the crew found, with its evidence.
type MissionSuggestion struct {
	Title     string            `json:"title"`
	Evidence  string            `json:"evidence"`
	Solutions []MissionSolution `json:"solutions"`
	Dismissed bool              `json:"dismissed"`
}

// MissionAdvice is the crew's latest answer for a mission.
type MissionAdvice struct {
	Status      string              `json:"status"` // running | done | failed
	Trigger     string              `json:"trigger"`
	Agent       string              `json:"agent,omitempty"`
	Provider    string              `json:"provider,omitempty"`
	Summary     string              `json:"summary,omitempty"`
	Suggestions []MissionSuggestion `json:"suggestions"`
	Error       string              `json:"error,omitempty"`
	RequestedAt time.Time           `json:"requested_at"`
	FinishedAt  time.Time           `json:"finished_at,omitzero"`
}

// Mission is the full view of one mission.
type Mission struct {
	config.MissionConfig
	App         string               `json:"app"`
	Source      string               `json:"source"`
	MetricInfo  config.MissionMetric `json:"metric_info"`
	Value       *float64             `json:"value"`
	Status      string               `json:"status"`
	Detail      string               `json:"detail"`
	StatusSince time.Time            `json:"status_since,omitzero"`
	EvaluatedAt time.Time            `json:"evaluated_at,omitzero"`
	Series      []MissionPoint       `json:"series"`
	Releases    []ReleaseImpact      `json:"releases"`
	// Accessibility is the latest page check (a11y_issues missions only).
	Accessibility *a11y.Report   `json:"accessibility,omitempty"`
	Advice        *MissionAdvice `json:"advice,omitempty"`
}

type missionState struct {
	series      []MissionPoint
	value       *float64
	status      string
	detail      string
	statusSince time.Time
	evaluatedAt time.Time
	report      *a11y.Report
	advice      *MissionAdvice
	lastAuto    time.Time
}

type missionsState struct {
	missionMu     sync.Mutex
	missionStates map[string]*missionState
	missionHTTP   *http.Client
	// missionEval serialises evaluations of the same mission (the loop and
	// an "evaluate now" request).
	missionEval sync.Map
}

// MissionInterval is how often missions are measured.
func (p *Promoter) MissionInterval() time.Duration { return p.cfg.Missions.IntervalOr() }

// MissionAutoSuggest reports whether a newly missed mission asks the crew.
func (p *Promoter) MissionAutoSuggest() bool { return p.cfg.Missions.AutoSuggestOn() }

// HasCrew reports whether any AI agent is configured.
func (p *Promoter) HasCrew() bool { return len(p.crewMembers()) > 0 }

func missionStateKey(app, id string) string { return app + "/" + id }

func (p *Promoter) mstate(app, id string) *missionState {
	if p.missionStates == nil {
		p.missionStates = map[string]*missionState{}
	}
	k := missionStateKey(app, id)
	st := p.missionStates[k]
	if st == nil {
		st = &missionState{status: MissionNoData}
		p.missionStates[k] = st
	}
	return st
}

type sourcedMission struct {
	config.MissionConfig
	source string
}

// builtinMissions are the three default loops: security, speed and
// accessibility, each only where Ring Promoter can measure it.
func (p *Promoter) builtinMissions(ctx context.Context, ac config.AppConfig) []config.MissionConfig {
	last := ac.LastRing()
	if last == "" {
		return nil
	}
	out := []config.MissionConfig{{
		ID: "security", Name: "Harden security", Metric: config.MetricSecurityCrit, Ring: last, Target: 0,
		Objective: "No critical vulnerabilities in the version running in " + last + ".",
	}}
	rc := ac.Rings[last]
	if p.obs != nil && rc.HealthURL != "" {
		target := 800.0
		if ac.SLO != nil && ac.SLO.LatencyMs > 0 {
			target = float64(ac.SLO.LatencyMs)
		}
		out = append(out, config.MissionConfig{
			ID: "speed", Name: "Keep it fast", Metric: config.MetricLatencyP95, Ring: last, Target: target,
			Objective: fmt.Sprintf("p95 response time in %s at or under %.0f ms.", last, target),
		})
	}
	if u := p.a11yURL(ctx, ac, last, ""); u != "" {
		out = append(out, config.MissionConfig{
			ID: "accessibility", Name: "Accessible to everyone", Metric: config.MetricA11yIssues, Ring: last, Target: 0,
			Objective: "No critical or serious WCAG problems on the " + last + " page.",
		})
	}
	return out
}

// missionsFor lists an app's missions: built-ins (replaced by a config
// mission with the same id), config missions, then console missions.
func (p *Promoter) missionsFor(ctx context.Context, ac config.AppConfig) []sourcedMission {
	var out []sourcedMission
	cfgIDs := map[string]bool{}
	for _, m := range ac.Missions {
		cfgIDs[m.Normalise(ac).ID] = true
	}
	if p.cfg.Missions.DefaultsOn() {
		for _, m := range p.builtinMissions(ctx, ac) {
			if !cfgIDs[m.ID] {
				out = append(out, sourcedMission{m, SourceBuiltin})
			}
		}
	}
	for _, m := range ac.Missions {
		out = append(out, sourcedMission{m.Normalise(ac), SourceConfig})
	}
	if recs, err := p.store.ListMissions(ctx); err == nil {
		for _, r := range recs {
			if r.App != ac.Name {
				continue
			}
			var m config.MissionConfig
			if json.Unmarshal([]byte(r.Spec), &m) != nil || m.Validate(ac) != nil {
				continue // the app's rings changed since it was created
			}
			out = append(out, sourcedMission{m.Normalise(ac), SourceConsole})
		}
	} else {
		p.log.Warn("list missions", "error", err)
	}
	return out
}

// Missions returns an app's missions with their latest measurements.
func (p *Promoter) Missions(ctx context.Context, app string) ([]Mission, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return nil, ErrAppNotFound
	}
	ms := p.missionsFor(ctx, ac)
	hist, _ := p.History(ctx, app)
	out := make([]Mission, 0, len(ms))
	p.missionMu.Lock()
	defer p.missionMu.Unlock()
	for _, m := range ms {
		out = append(out, p.viewLocked(ac, m, hist))
	}
	return out, nil
}

// Mission returns one mission.
func (p *Promoter) Mission(ctx context.Context, app, id string) (Mission, error) {
	ms, err := p.Missions(ctx, app)
	if err != nil {
		return Mission{}, err
	}
	for _, m := range ms {
		if m.ID == id {
			return m, nil
		}
	}
	return Mission{}, ErrMissionNotFound
}

func (p *Promoter) viewLocked(ac config.AppConfig, m sourcedMission, hist []store.HistoryEntry) Mission {
	mm, _ := config.MissionMetricByID(m.Metric)
	st := p.mstate(ac.Name, m.ID)
	v := Mission{
		MissionConfig: m.MissionConfig, App: ac.Name, Source: m.source, MetricInfo: mm,
		Status: st.status, Detail: st.detail, StatusSince: st.statusSince, EvaluatedAt: st.evaluatedAt,
		Series: missionSpark(st.series, 96), Releases: releaseImpacts(m.MissionConfig, mm, st.series, hist, ac.LastRing()),
		Accessibility: st.report,
	}
	if st.value != nil {
		x := *st.value
		v.Value = &x
	}
	if st.advice != nil {
		cp := *st.advice
		cp.Suggestions = slices.Clone(st.advice.Suggestions)
		v.Advice = &cp
	}
	if m.Metric == config.MetricA11yIssues && v.URL == "" && st.report != nil {
		v.URL = st.report.URL
	}
	return v
}

// MissionFleetEntry is one app's missions, compact.
type MissionFleetEntry struct {
	App      string            `json:"app"`
	Missions []MissionSnapshot `json:"missions"`
}

// MissionSnapshot is a mission without its trend and evidence.
type MissionSnapshot struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Metric string   `json:"metric"`
	Ring   string   `json:"ring,omitempty"`
	Target float64  `json:"target"`
	Value  *float64 `json:"value"`
	Unit   string   `json:"unit"`
	Status string   `json:"status"`
	Source string   `json:"source"`
}

// MissionFleet summarises every app's missions.
func (p *Promoter) MissionFleet(ctx context.Context) []MissionFleetEntry {
	out := []MissionFleetEntry{}
	for _, app := range p.Apps() {
		ms, err := p.Missions(ctx, app)
		if err != nil {
			continue
		}
		e := MissionFleetEntry{App: app, Missions: []MissionSnapshot{}}
		for _, m := range ms {
			e.Missions = append(e.Missions, MissionSnapshot{m.ID, m.Name, m.Metric, m.Ring, m.Target, m.Value, m.MetricInfo.Unit, m.Status, m.Source})
		}
		out = append(out, e)
	}
	return out
}

// ---- measuring ----

// RunMissions measures every mission now and then on each interval until ctx
// ends. The first round waits briefly so the prober has samples.
func (p *Promoter) RunMissions(ctx context.Context, firstDelay time.Duration) {
	interval := p.cfg.Missions.IntervalOr()
	select {
	case <-ctx.Done():
		return
	case <-time.After(firstDelay):
	}
	p.MissionsRound(ctx)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.MissionsRound(ctx)
		}
	}
}

// MissionsRound measures every mission of every app once, a few at a time.
func (p *Promoter) MissionsRound(ctx context.Context) {
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, ac := range p.cfg.Apps {
		for _, m := range p.missionsFor(ctx, ac) {
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			sem <- struct{}{}
			go func(ac config.AppConfig, m sourcedMission) {
				defer func() { <-sem; wg.Done() }()
				p.evaluateMission(ctx, ac, m)
			}(ac, m)
		}
	}
	wg.Wait()
	p.pruneMissionStates(ctx)
}

// EvaluateMissionNow measures one mission immediately and returns it.
func (p *Promoter) EvaluateMissionNow(ctx context.Context, app, id string) (Mission, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return Mission{}, ErrAppNotFound
	}
	for _, m := range p.missionsFor(ctx, ac) {
		if m.ID == id {
			p.evaluateMission(ctx, ac, m)
			return p.Mission(ctx, app, id)
		}
	}
	return Mission{}, ErrMissionNotFound
}

func (p *Promoter) evaluateMission(ctx context.Context, ac config.AppConfig, m sourcedMission) {
	lk, _ := p.missionEval.LoadOrStore(missionStateKey(ac.Name, m.ID), &sync.Mutex{})
	mu := lk.(*sync.Mutex)
	mu.Lock()
	defer mu.Unlock()

	value, detail, report := p.measure(ctx, ac, m.MissionConfig)
	if ctx.Err() != nil {
		return
	}
	mm, _ := config.MissionMetricByID(m.Metric)
	status := MissionNoData
	if value != nil {
		status = missionStatus(mm, *value, m.Target)
	}
	now := p.now()

	p.missionMu.Lock()
	st := p.mstate(ac.Name, m.ID)
	prev := st.status
	st.value, st.detail, st.evaluatedAt = value, detail, now
	if report != nil {
		st.report = report
	}
	if value != nil {
		st.series = append(st.series, MissionPoint{At: now, Value: *value})
		if over := len(st.series) - maxMissionPoints; over > 0 {
			st.series = slices.Clone(st.series[over:])
		}
	}
	if status != prev || st.statusSince.IsZero() {
		st.status, st.statusSince = status, now
	}
	auto := status == MissionMissed && (prev == MissionMet || prev == MissionAtRisk) &&
		p.cfg.Missions.AutoSuggestOn() && now.Sub(st.lastAuto) >= autoSuggestGap &&
		(st.advice == nil || st.advice.Status != "running")
	if auto {
		st.lastAuto = now
	}
	p.missionMu.Unlock()

	p.publishMission(ac.Name, m.ID, value, status)
	if status != prev && prev != MissionNoData {
		p.log.Info("mission status changed", "app", ac.Name, "mission", m.ID, "from", prev, "to", status, "detail", detail)
	}
	if auto {
		if _, err := p.SuggestForMission(context.WithoutCancel(ctx), ac.Name, m.ID, "auto"); err != nil && !errors.Is(err, ErrNoFixer) {
			p.log.Warn("mission auto-suggest", "app", ac.Name, "mission", m.ID, "error", err)
		}
	}
}

// publishMission is overridden in main to export Prometheus gauges.
func (p *Promoter) publishMission(app, id string, value *float64, status string) {
	if p.OnMission != nil {
		p.OnMission(app, id, value, status)
	}
}

// pruneMissionStates forgets console missions that were deleted elsewhere.
func (p *Promoter) pruneMissionStates(ctx context.Context) {
	live := map[string]bool{}
	for _, ac := range p.cfg.Apps {
		for _, m := range p.missionsFor(ctx, ac) {
			live[missionStateKey(ac.Name, m.ID)] = true
		}
	}
	p.missionMu.Lock()
	defer p.missionMu.Unlock()
	for k := range p.missionStates {
		if !live[k] {
			delete(p.missionStates, k)
		}
	}
}

func ptr(v float64) *float64 { return &v }

// measure reads a mission's metric. A nil value means it cannot be measured
// right now; detail says why (or describes the value).
func (p *Promoter) measure(ctx context.Context, ac config.AppConfig, m config.MissionConfig) (*float64, string, *a11y.Report) {
	now := p.now()
	switch m.Metric {
	case config.MetricUptime, config.MetricLatencyP95:
		if p.obs == nil {
			return nil, "the built-in prober is off", nil
		}
		if ac.Rings[m.Ring].HealthURL == "" {
			return nil, "ring " + m.Ring + " has no health_url to probe", nil
		}
		window := 24 * time.Hour
		if m.Metric == config.MetricLatencyP95 {
			window = time.Hour
		}
		var ser []observe.Sample
		for _, s := range p.obs.Series(ac.Name, m.Ring) {
			if !s.At.Before(now.Add(-window)) {
				ser = append(ser, s)
			}
		}
		st := observe.Summarise(ser)
		if st.Samples == 0 {
			return nil, "waiting for probes of " + m.Ring, nil
		}
		if m.Metric == config.MetricUptime {
			return ptr(round2(st.Uptime)), fmt.Sprintf("%d probes, %d incidents", st.Samples, st.Incidents), nil
		}
		if st.Uptime == 0 {
			return nil, m.Ring + " is down: no successful probes in the last hour", nil
		}
		d := fmt.Sprintf("p50 %d ms · normal %.0f ms", st.P50Ms, st.BaselineMs)
		if st.Spike {
			d += " · latency spike now"
		}
		return ptr(float64(st.P95Ms)), d, nil
	case config.MetricErrorBudget:
		b, ok := p.budget(ac, m.Ring, nil)
		if !ok {
			return nil, "no SLO covers " + m.Ring, nil
		}
		if b.CoverageSeconds == 0 {
			return nil, "waiting for probes of " + m.Ring, nil
		}
		return ptr(round2(b.RemainingRatio * 100)), fmt.Sprintf("burn rate %.1f×, %s", b.BurnRate, b.Status), nil
	case config.MetricSecurityCrit, config.MetricSecurityHigh:
		rs, err := p.store.GetRingState(ctx, ac.Name, m.Ring)
		if err != nil || rs.CurrentVersion == "" {
			return nil, "nothing is deployed to " + m.Ring, nil
		}
		ev, err := p.EvaluateSecurity(ctx, ac.Name, m.Ring, rs.CurrentVersion)
		if err != nil {
			return nil, "security evaluation failed: " + err.Error(), nil
		}
		scanned := 0
		for _, c := range ev.Checks {
			if len(c.Scanners) > 0 {
				scanned++
			}
		}
		if scanned == 0 {
			return nil, "no security scans recorded for " + rs.CurrentVersion, nil
		}
		v := ev.Counts.Critical
		if m.Metric == config.MetricSecurityHigh {
			v = ev.Counts.High
		}
		return ptr(float64(v)), fmt.Sprintf("%s · %d scan kinds · C%d H%d M%d L%d, %d waived", rs.CurrentVersion, scanned,
			ev.Counts.Critical, ev.Counts.High, ev.Counts.Medium, ev.Counts.Low, ev.Waived), nil
	case config.MetricA11yIssues:
		u := p.a11yURL(ctx, ac, m.Ring, m.URL)
		if u == "" {
			return nil, "no page URL for " + m.Ring + ": add a web link or url to the mission", nil
		}
		cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		rep, err := a11y.Check(cctx, p.missionClient(), u)
		if err != nil {
			return nil, "page check failed: " + truncate(err.Error(), 160), &rep
		}
		return ptr(float64(rep.Blocking)), fmt.Sprintf("%d critical/serious, %d total across %d rules · %s", rep.Blocking, rep.Total, len(rep.Issues), u), &rep
	case config.MetricDeploysPerWk, config.MetricLeadTimeHours, config.MetricChangeFailure, config.MetricMTTRMinutes:
		d, err := p.Delivery(ctx, ac.Name)
		if err != nil {
			return nil, "delivery metrics failed: " + err.Error(), nil
		}
		tier := "DORA tier " + d.Tier + " (" + d.Ring + ", 30 days)"
		switch m.Metric {
		case config.MetricDeploysPerWk:
			return ptr(round2(d.DeploysPerWeek)), tier, nil
		case config.MetricLeadTimeHours:
			if d.LeadTimeHours < 0 {
				return nil, "no version has reached " + d.Ring + " in 30 days", nil
			}
			return ptr(round2(d.LeadTimeHours)), tier, nil
		case config.MetricChangeFailure:
			return ptr(round2(d.ChangeFailureRate * 100)), tier, nil
		default:
			if d.MTTRMinutes < 0 {
				return ptr(0), "no failures to restore from in 30 days", nil
			}
			return ptr(round2(d.MTTRMinutes)), tier, nil
		}
	}
	return nil, "unknown metric " + m.Metric, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

func (p *Promoter) missionClient() *http.Client {
	p.missionMu.Lock()
	defer p.missionMu.Unlock()
	if p.missionHTTP == nil {
		p.missionHTTP = &http.Client{Timeout: 20 * time.Second}
	}
	return p.missionHTTP
}

// a11yURL picks the page an accessibility mission checks: the mission's url,
// else the ring's first web link (app-level links first), else the origin of
// the ring's health_url.
func (p *Promoter) a11yURL(ctx context.Context, ac config.AppConfig, ringName, explicit string) string {
	if explicit != "" {
		return explicit
	}
	rc, ok := ac.Rings[ringName]
	if !ok {
		return ""
	}
	version := ""
	if rs, err := p.store.GetRingState(ctx, ac.Name, ringName); err == nil {
		version = rs.CurrentVersion
	}
	for _, l := range append(slices.Clone(ac.Links), rc.Links...) {
		if l.KindOrDefault() != "web" || (version == "" && strings.Contains(l.URL, "{version}")) {
			continue
		}
		if u := l.Render(ac.Name, ringName, rc.TargetEnv, version); validPageURL(u) {
			return u
		}
	}
	if rc.HealthURL != "" {
		if u, err := url.Parse(rc.HealthURL); err == nil && u.Host != "" && (u.Scheme == "http" || u.Scheme == "https") {
			return u.Scheme + "://" + u.Host + "/"
		}
	}
	return ""
}

func validPageURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// missionStatus compares a value with the target. "At risk" is a narrow band
// short of the target: 10% of it (for a zero target, any miss is a miss), or
// for a percentage near 100 (uptime), one target's worth of the remainder.
func missionStatus(mm config.MissionMetric, v, target float64) string {
	if mm.Better == "higher" {
		if v >= target {
			return MissionMet
		}
		band := target * 0.1
		if mm.Unit == "%" && target > 90 {
			band = math.Max(100-target, 0.05)
		}
		if target-v <= band {
			return MissionAtRisk
		}
		return MissionMissed
	}
	if v <= target {
		return MissionMet
	}
	if target > 0 && v <= target*1.1 {
		return MissionAtRisk
	}
	return MissionMissed
}

// missionSpark downsamples a trend to at most n points (bucket means).
func missionSpark(ser []MissionPoint, n int) []MissionPoint {
	if len(ser) == 0 {
		// Never nil: the console reads series.length, and JSON null broke it.
		return []MissionPoint{}
	}
	if len(ser) <= n {
		return slices.Clone(ser)
	}
	out := make([]MissionPoint, 0, n)
	step := float64(len(ser)) / float64(n)
	for i := 0; i < n; i++ {
		lo, hi := int(float64(i)*step), min(int(float64(i+1)*step), len(ser))
		var sum float64
		for _, s := range ser[lo:hi] {
			sum += s.Value
		}
		out = append(out, MissionPoint{At: ser[hi-1].At, Value: round2(sum / float64(hi-lo))})
	}
	return out
}

// releaseImpacts compares the mission's value just before each recent
// release into its ring with the latest value before the next release.
func releaseImpacts(m config.MissionConfig, mm config.MissionMetric, ser []MissionPoint, hist []store.HistoryEntry, lastRing string) []ReleaseImpact {
	out := []ReleaseImpact{}
	if len(ser) < 2 {
		return out
	}
	ringName := m.Ring
	if ringName == "" {
		ringName = lastRing
	}
	var deploys []store.HistoryEntry // oldest first
	for i := len(hist) - 1; i >= 0; i-- {
		h := hist[i]
		if h.Ring == ringName && h.Result == store.ResultSuccess && h.Action != store.ActionRestart &&
			h.CreatedAt.After(ser[0].At) {
			deploys = append(deploys, h)
		}
	}
	for i, h := range deploys {
		end := time.Time{}
		if i+1 < len(deploys) {
			end = deploys[i+1].CreatedAt
		}
		var before, after *MissionPoint
		for j := range ser {
			pt := &ser[j]
			if pt.At.Before(h.CreatedAt) {
				before = pt
			} else if end.IsZero() || pt.At.Before(end) {
				after = pt
			}
		}
		if before == nil || after == nil {
			continue
		}
		out = append(out, ReleaseImpact{
			At: h.CreatedAt, Action: h.Action, Version: h.ToVersion, Ring: h.Ring,
			Before: before.Value, After: after.Value, Effect: effect(mm, before.Value, after.Value),
		})
	}
	slices.Reverse(out)
	if len(out) > 6 {
		out = out[:6]
	}
	return out
}

func effect(mm config.MissionMetric, before, after float64) string {
	eps := math.Max(math.Abs(before)*0.05, 0.5)
	if mm.Unit == "%" {
		eps = 0.05
	}
	d := after - before
	if math.Abs(d) < eps {
		return "flat"
	}
	if (d < 0) == (mm.Better == "lower") {
		return "improved"
	}
	return "regressed"
}

// ---- console missions ----

// CreateMission stores a console mission and measures it in the background.
func (p *Promoter) CreateMission(ctx context.Context, app string, m config.MissionConfig) (Mission, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return Mission{}, ErrAppNotFound
	}
	m.Name, m.Objective = strings.TrimSpace(m.Name), strings.TrimSpace(m.Objective)
	m.ID = ""
	m = m.Normalise(ac)
	if err := m.Validate(ac); err != nil {
		return Mission{}, fmt.Errorf("%w: %s", ErrInvalidMission, strings.TrimPrefix(err.Error(), fmt.Sprintf("application %q ", app)))
	}
	taken := map[string]bool{}
	for _, x := range p.missionsFor(ctx, ac) {
		taken[x.ID] = true
	}
	for _, b := range []string{"security", "speed", "accessibility"} {
		taken[b] = true
	}
	base := m.ID
	for i := 2; taken[m.ID]; i++ {
		m.ID = fmt.Sprintf("%s-%d", base, i)
	}
	spec, _ := json.Marshal(m)
	if err := p.store.SaveMission(ctx, store.MissionRecord{App: app, ID: m.ID, Spec: string(spec)}); err != nil {
		return Mission{}, err
	}
	sm := sourcedMission{m, SourceConsole}
	go p.evaluateMission(context.WithoutCancel(ctx), ac, sm)
	p.missionMu.Lock()
	defer p.missionMu.Unlock()
	return p.viewLocked(ac, sm, nil), nil
}

// DeleteMission removes a console mission.
func (p *Promoter) DeleteMission(ctx context.Context, app, id string) error {
	ac, ok := p.cfg.App(app)
	if !ok {
		return ErrAppNotFound
	}
	for _, m := range p.missionsFor(ctx, ac) {
		if m.ID != id {
			continue
		}
		if m.source != SourceConsole {
			return ErrMissionReadOnly
		}
		if err := p.store.DeleteMission(ctx, app, id); err != nil {
			return err
		}
		p.missionMu.Lock()
		delete(p.missionStates, missionStateKey(app, id))
		p.missionMu.Unlock()
		return nil
	}
	return ErrMissionNotFound
}

// DismissSuggestion hides one suggestion of a mission's latest advice.
func (p *Promoter) DismissSuggestion(ctx context.Context, app, id string, n int) (Mission, error) {
	if _, err := p.Mission(ctx, app, id); err != nil {
		return Mission{}, err
	}
	p.missionMu.Lock()
	st := p.mstate(app, id)
	if st.advice == nil || n < 0 || n >= len(st.advice.Suggestions) {
		p.missionMu.Unlock()
		return Mission{}, ErrNoSuggestion
	}
	st.advice.Suggestions[n].Dismissed = true
	p.missionMu.Unlock()
	return p.Mission(ctx, app, id)
}

// ---- the crew ----

const missionSystem = `You are %s, a member of Ring Promoter's AI crew. You work on a standing product mission: a metric with a target that the team wants met and kept met.
Study the evidence: the mission's measurements and trend, how recent releases moved it, the app's DevOps levels, scans, probes and deployment history.
Find the opportunities most likely to move the metric toward its target. For each one, cite the evidence that points to it, then give two or three concrete ways to act, each with its trade-offs.
Stay on this mission: every suggestion must plausibly move THIS metric toward its target. The app evidence covers every DevOps level; ignore findings that would not change this metric, however important they are for other goals.
Only use what the evidence shows. If it is not enough to say, say so in summary and suggest the cheapest investigation that would tell.
Never claim you changed anything: you propose, people choose.
Answer ONLY with a JSON object:
{"summary": "one or two sentences on where the mission stands and why",
 "suggestions": [{"title": "short imperative", "evidence": "what in the evidence points here",
   "solutions": [{"title": "short", "approach": "what to do, concretely", "tradeoffs": "what it costs or risks",
     "impact": "low|medium|high", "scope": "small|medium|large", "risk": "low|medium|high"}]}]}
Give one to three suggestions, most valuable first. Write real content for every field.%s`

// SuggestForMission asks the crew for suggestions. It answers at once with
// the running advice; poll the mission for the result.
func (p *Promoter) SuggestForMission(ctx context.Context, app, id, trigger string) (MissionAdvice, error) {
	a, ok := p.fixer()
	if !ok {
		return MissionAdvice{}, ErrNoFixer
	}
	mv, err := p.Mission(ctx, app, id)
	if err != nil {
		return MissionAdvice{}, err
	}
	p.missionMu.Lock()
	st := p.mstate(app, id)
	if st.advice != nil && st.advice.Status == "running" {
		cp := *st.advice
		p.missionMu.Unlock()
		return cp, nil
	}
	adv := &MissionAdvice{Status: "running", Trigger: trigger, Agent: a.Name, Provider: a.ProviderName, RequestedAt: p.now(), Suggestions: []MissionSuggestion{}}
	st.advice = adv
	p.missionMu.Unlock()

	ac, _ := p.cfg.App(app)
	brief := p.missionBrief(context.WithoutCancel(ctx), ac, mv)
	extra := ""
	if a.Instructions != "" {
		extra = "\nTeam instructions: " + a.Instructions
	}
	go func() {
		cctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		res, err := a.Provider.Complete(cctx, llm.Request{
			System:      fmt.Sprintf(missionSystem, a.Name, extra),
			Messages:    []llm.Message{{Role: "user", Content: redactPrompt(brief, a.ShareFull)}},
			Format:      json.RawMessage(`"json"`),
			Temperature: 0.2,
			MaxTokens:   6000,
		})
		var out struct {
			Summary     flexText `json:"summary"`
			Suggestions []struct {
				Title     flexText `json:"title"`
				Evidence  flexText `json:"evidence"`
				Solutions []struct {
					Title     flexText `json:"title"`
					Approach  flexText `json:"approach"`
					Tradeoffs flexText `json:"tradeoffs"`
					Impact    string   `json:"impact"`
					Scope     string   `json:"scope"`
					Risk      string   `json:"risk"`
				} `json:"solutions"`
			} `json:"suggestions"`
		}
		if err == nil {
			err = llm.Decode(res.Text, &out)
		}
		var sugg []MissionSuggestion
		for _, s := range out.Suggestions {
			ms := MissionSuggestion{Title: string(s.Title), Evidence: string(s.Evidence), Solutions: []MissionSolution{}}
			for _, so := range s.Solutions {
				ms.Solutions = append(ms.Solutions, MissionSolution{
					Title: string(so.Title), Approach: string(so.Approach), Tradeoffs: string(so.Tradeoffs),
					Impact: level(so.Impact, "low", "medium", "high"), Scope: level(so.Scope, "small", "medium", "large"),
					Risk: level(so.Risk, "low", "medium", "high"),
				})
				if len(ms.Solutions) == 3 {
					break
				}
			}
			if strings.TrimSpace(ms.Title) == "" || echoesTemplate(ms.Title) {
				continue
			}
			sugg = append(sugg, ms)
			if len(sugg) == 3 {
				break
			}
		}
		if err == nil && len(sugg) == 0 && strings.TrimSpace(string(out.Summary)) == "" {
			err = errors.New("the model returned no suggestions; try again or use a stronger model")
		}
		p.missionMu.Lock()
		defer p.missionMu.Unlock()
		adv.FinishedAt = p.now()
		if err != nil {
			adv.Status, adv.Error = "failed", err.Error()
			return
		}
		adv.Status, adv.Summary = "done", string(out.Summary)
		if sugg != nil {
			adv.Suggestions = sugg
		}
	}()
	return *adv, nil
}

// level normalises a model's low/medium/high style answer.
func level(s string, lo, mid, hi string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case lo, "low", "small", "minor":
		return lo
	case hi, "high", "large", "major", "big":
		return hi
	default:
		return mid
	}
}

func (p *Promoter) missionBrief(ctx context.Context, ac config.AppConfig, m Mission) string {
	var b strings.Builder
	dir := "at most"
	if m.MetricInfo.Better == "higher" {
		dir = "at least"
	}
	fmt.Fprintf(&b, "MISSION: %s\nObjective: %s\nMetric: %s (%s is better). %s\nTarget: %s %g%s",
		m.Name, orDash(m.Objective), m.MetricInfo.Label, m.MetricInfo.Better, m.MetricInfo.Help, dir, m.Target, m.MetricInfo.Unit)
	if m.Ring != "" {
		fmt.Fprintf(&b, " in ring %s", m.Ring)
	}
	b.WriteString("\n")
	if m.Value != nil {
		fmt.Fprintf(&b, "Current value: %g%s — status %s (%s)\n", *m.Value, m.MetricInfo.Unit, m.Status, m.Detail)
	} else {
		fmt.Fprintf(&b, "Current value: not measurable — %s\n", m.Detail)
	}
	if len(m.Series) > 0 {
		b.WriteString("Trend (oldest first): ")
		for i, pt := range missionSpark(m.Series, 12) {
			if i > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s=%g", pt.At.Format("01-02 15:04"), pt.Value)
		}
		b.WriteString("\n")
	}
	if len(m.Releases) > 0 {
		b.WriteString("How recent releases moved it (newest first):\n")
		for _, r := range m.Releases {
			fmt.Fprintf(&b, "- %s %s %s into %s: %g → %g (%s)\n", r.At.Format(time.RFC3339), r.Action, r.Version, r.Ring, r.Before, r.After, r.Effect)
		}
	}
	if r := m.Accessibility; r != nil && len(r.Issues) > 0 {
		fmt.Fprintf(&b, "Accessibility check of %s (served HTML, WCAG 2.2):\n", r.URL)
		for _, is := range r.Issues {
			fmt.Fprintf(&b, "- %s [%s, WCAG %s] ×%d: %s e.g. %s\n", is.Rule, is.Impact, is.WCAG, is.Count, is.Help, strings.Join(is.Examples, " "))
		}
	}
	version := ""
	ringName := m.Ring
	if ringName == "" {
		ringName = ac.LastRing()
	}
	if rs, err := p.store.GetRingState(ctx, ac.Name, ringName); err == nil {
		version = rs.CurrentVersion
	}
	if ac.SourceRepo != "" {
		b.WriteString("Source repository: " + ac.SourceRepo + "\n")
	}
	b.WriteString("\nAPP EVIDENCE (the DevOps levels that bear on this metric)\n")
	ev := p.hopBrief(ctx, ac, ringName, version, missionLevels(m.Metric))
	if m.Metric != config.MetricSecurityCrit && m.Metric != config.MetricSecurityHigh {
		// Vulnerability counts are loud evidence that pulls a model off a
		// latency or delivery mission; keep them for security missions.
		var keep []string
		for _, line := range strings.Split(ev, "\n") {
			if !strings.HasPrefix(line, "Security checkpoint for") && !strings.HasPrefix(line, "Security policy") {
				keep = append(keep, line)
			}
		}
		ev = strings.Join(keep, "\n")
	}
	b.WriteString(ev)
	return b.String()
}

// missionLevels picks the DevOps levels whose evidence bears on a metric, so
// the crew is not distracted by findings that cannot move it.
func missionLevels(metric string) []string {
	switch metric {
	case config.MetricLatencyP95, config.MetricUptime, config.MetricErrorBudget:
		return []string{"cicd", "kubernetes", "metrics", "error-budget"}
	case config.MetricSecurityCrit, config.MetricSecurityHigh:
		return []string{"git", "cicd", "docker", "terraform", "kubernetes"}
	case config.MetricA11yIssues:
		return []string{"git", "cicd"}
	default: // delivery (DORA)
		return []string{"git", "cicd", "docker", "kubernetes"}
	}
}

// ---- drafting a mission from a sentence ----

const draftSystem = `You turn a product goal written in plain words into one Ring Promoter mission.
Pick the single metric from the catalogue that best measures the goal, the ring it should be measured in (per-ring metrics only), and a realistic target.
Answer ONLY with a JSON object: {"name": "short title", "objective": "the goal in one sentence", "metric": "<catalogue id>", "ring": "<ring or empty>", "target": <number>, "why": "one sentence on why this metric"}`

// MissionDraft is a proposed mission and the crew's reason for it.
type MissionDraft struct {
	Mission config.MissionConfig `json:"mission"`
	Why     string               `json:"why"`
}

// DraftMission asks the crew to turn a sentence into a mission (not saved).
func (p *Promoter) DraftMission(ctx context.Context, app, goal string) (MissionDraft, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return MissionDraft{}, ErrAppNotFound
	}
	goal = strings.TrimSpace(goal)
	if goal == "" || len(goal) > 500 {
		return MissionDraft{}, fmt.Errorf("%w: describe the goal in 1-500 characters", ErrInvalidMission)
	}
	a, ok := p.fixer()
	if !ok {
		return MissionDraft{}, ErrNoFixer
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Goal: %s\nApplication: %s\nConfigured rings, first to last: ", goal, ac.Name)
	b.WriteString(strings.Join(ringOrder(ac), ", ") + "\nMetric catalogue:\n")
	for _, mm := range config.MissionMetrics {
		scope := "app-wide"
		if mm.PerRing {
			scope = "per ring"
		}
		fmt.Fprintf(&b, "- %s: %s (%s, %s is better, unit %q, typical target %g). %s\n", mm.ID, mm.Label, scope, mm.Better, mm.Unit, mm.Default, mm.Help)
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	res, err := a.Provider.Complete(cctx, llm.Request{
		System:      draftSystem,
		Messages:    []llm.Message{{Role: "user", Content: redactPrompt(b.String(), a.ShareFull)}},
		Format:      json.RawMessage(`"json"`),
		Temperature: 0.1,
		MaxTokens:   1500,
	})
	if err != nil {
		return MissionDraft{}, fmt.Errorf("ask the crew: %w", err)
	}
	var out struct {
		Name      flexText `json:"name"`
		Objective flexText `json:"objective"`
		Metric    string   `json:"metric"`
		Ring      string   `json:"ring"`
		Target    float64  `json:"target"`
		Why       flexText `json:"why"`
	}
	if err := llm.Decode(res.Text, &out); err != nil {
		return MissionDraft{}, fmt.Errorf("unreadable answer: %w", err)
	}
	m := config.MissionConfig{Name: truncate(string(out.Name), 80), Objective: truncate(string(out.Objective), 500), Metric: out.Metric, Ring: out.Ring, Target: out.Target}
	if _, ok := ac.Rings[m.Ring]; !ok {
		m.Ring = ""
	}
	m = m.Normalise(ac)
	if err := m.Validate(ac); err != nil {
		return MissionDraft{}, fmt.Errorf("%w: the crew proposed something invalid (%s); try rewording", ErrInvalidMission, err.Error())
	}
	m.ID = ""
	return MissionDraft{Mission: m, Why: string(out.Why)}, nil
}

func ringOrder(ac config.AppConfig) []string {
	var out []string
	for _, r := range ring.All() {
		if _, ok := ac.Rings[r.Name]; ok {
			out = append(out, r.Name)
		}
	}
	return out
}
