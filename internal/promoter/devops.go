package promoter

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/health"
	"github.com/example/ring-promoter/internal/observe"
	"github.com/example/ring-promoter/internal/ring"
	"github.com/example/ring-promoter/internal/store"
)

// ErrErrorBudgetExhausted: the target ring's SLO error budget is spent and the
// app's slo.enforce is on, so new versions wait until reliability recovers.
// Rollbacks never pass through checkpoints, so recovery is never blocked.
var ErrErrorBudgetExhausted = errors.New("error budget exhausted")

// SetObserver installs the built-in prober's sample store and its interval.
// Without one, observability reads return empty series and the error-budget
// checkpoint never blocks.
func (p *Promoter) SetObserver(st *observe.Store, interval time.Duration) {
	p.obs, p.obsInterval = st, interval
}

// ObserveTargets lists every configured ring with a health URL, for the prober.
func (p *Promoter) ObserveTargets() []observe.Target {
	var out []observe.Target
	for _, ac := range p.cfg.Apps {
		for _, r := range ring.All() {
			rc, ok := ac.Rings[r.Name]
			if !ok || rc.HealthURL == "" {
				continue
			}
			pr := probe(rc, "")
			out = append(out, observe.Target{
				App: ac.Name, Ring: r.Name,
				Probe: func(ctx context.Context) (time.Duration, error) {
					start := time.Now()
					t, err := health.CheckTimed(p.checker, ctx, pr)
					if t.Latency == 0 {
						t.Latency = time.Since(start)
					}
					return t.Latency, err
				},
			})
		}
	}
	return out
}

// ---- observability read model ----

// RingObservability is one ring's watched health.
type RingObservability struct {
	Ring       ring.Ring        `json:"ring"`
	Configured bool             `json:"configured"`
	Watched    bool             `json:"watched"` // has a health URL the prober checks
	Stats      observe.Stats    `json:"stats"`
	Series     []observe.Sample `json:"series"`
	Budget     *observe.Budget  `json:"budget,omitempty"`
}

// SLOView is the JSON view of an app's SLO config.
type SLOView struct {
	Target        float64  `json:"target"`
	WindowSeconds int64    `json:"window_seconds"`
	Rings         []string `json:"rings"`
	LatencyMs     int      `json:"latency_ms,omitempty"`
	Enforce       bool     `json:"enforce"`
}

// Observability is an app's built-in monitoring view.
type Observability struct {
	App             string              `json:"app"`
	Enabled         bool                `json:"enabled"`
	IntervalSeconds int64               `json:"interval_seconds"`
	SLO             *SLOView            `json:"slo,omitempty"`
	Rings           []RingObservability `json:"rings"`
}

const sparkPoints = 120

// Observability returns per-ring uptime, latency baseline and error budget.
func (p *Promoter) Observability(_ context.Context, app string) (Observability, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return Observability{}, ErrAppNotFound
	}
	out := Observability{App: app, Enabled: p.obs != nil, IntervalSeconds: int64(p.obsInterval.Seconds())}
	if s := ac.SLO; s != nil {
		out.SLO = &SLOView{
			Target: s.Target, WindowSeconds: int64(s.WindowOr().Seconds()),
			Rings: s.RingsFor(ac), LatencyMs: s.LatencyMs, Enforce: s.Enforce,
		}
	}
	for _, r := range ring.All() {
		rc, configured := ac.Rings[r.Name]
		ro := RingObservability{Ring: r, Configured: configured, Watched: configured && rc.HealthURL != "", Series: []observe.Sample{}}
		if p.obs != nil && ro.Watched {
			ser := p.obs.Series(app, r.Name)
			ro.Stats = observe.Summarise(ser)
			ro.Series = observe.Downsample(ser, sparkPoints)
			if b, ok := p.budget(ac, r.Name, ser); ok {
				ro.Budget = &b
			}
		} else {
			ro.Stats = observe.Summarise(nil)
		}
		out.Rings = append(out.Rings, ro)
	}
	return out, nil
}

// budget computes the SLO budget of one ring when the app's SLO covers it.
func (p *Promoter) budget(ac config.AppConfig, ringName string, ser []observe.Sample) (observe.Budget, bool) {
	s := ac.SLO
	if s == nil || !s.Covers(ac, ringName) || p.obs == nil {
		return observe.Budget{}, false
	}
	if ser == nil {
		ser = p.obs.Series(ac.Name, ringName)
	}
	return observe.ComputeBudget(ser, s.Target, s.WindowOr(), p.obsInterval, s.LatencyMs, p.now()), true
}

// errorBudgetGate refuses deploys into a ring whose SLO budget is spent, when
// the app enforces its SLO.
type errorBudgetGate struct{}

func (errorBudgetGate) Name() string { return "error_budget" }

func (errorBudgetGate) Evaluate(_ context.Context, p *Promoter, req GateRequest) GateResult {
	ac, ok := p.cfg.App(req.App)
	if !ok || ac.SLO == nil || !ac.SLO.Enforce || !ac.SLO.Covers(ac, req.TargetRing) {
		return GateResult{Gate: "error_budget", Verdict: GateVerdictSkipped}
	}
	b, ok := p.budget(ac, req.TargetRing, nil)
	if !ok {
		return GateResult{Gate: "error_budget", Verdict: GateVerdictSkipped}
	}
	pct := fmt.Sprintf("%.0f%%", b.RemainingRatio*100)
	if b.Exhausted {
		detail := fmt.Sprintf("error budget checkpoint: %s budget exhausted (%.3f%% observed vs %.3g%% target) — fix reliability before shipping", req.TargetRing, b.Availability, b.Target)
		return GateResult{Gate: "error_budget", Verdict: GateVerdictFail, Detail: detail,
			Err: fmt.Errorf("%w: %s", ErrErrorBudgetExhausted, detail)}
	}
	return GateResult{Gate: "error_budget", Verdict: GateVerdictPass,
		Detail: fmt.Sprintf("error budget checkpoint: %s budget %s remaining", req.TargetRing, pct)}
}

// ---- the seven levels ----

// Level statuses.
const (
	LevelDone    = "done"
	LevelPartial = "partial"
	LevelMissing = "missing"
)

// Evidence is one fact behind a level's status.
type Evidence struct {
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
	URL    string `json:"url,omitempty"`
}

// Checkpoint is a security/reliability checkpoint standing at a level — the
// arch a version passes through on the conveyor.
type Checkpoint struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Kind is a scan kind (sast, sca, …) or "error_budget".
	Kind string `json:"kind"`
	// Status: pass, fail, missing, stale, or off (not configured).
	Status   string `json:"status"`
	Detail   string `json:"detail,omitempty"`
	Enforced bool   `json:"enforced"`
}

// Level is one DevOps maturity level of an app.
type Level struct {
	N           int          `json:"n"`
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Verb        string       `json:"verb"`
	Problem     string       `json:"problem"`
	Status      string       `json:"status"`
	Evidence    []Evidence   `json:"evidence"`
	Checkpoints []Checkpoint `json:"checkpoints"`
	Next        string       `json:"next,omitempty"`
}

// DevOpsView is an app's seven-level picture.
type DevOpsView struct {
	App     string  `json:"app"`
	Title   string  `json:"title"`
	Score   int     `json:"score"`   // 0..100
	Reached int     `json:"reached"` // highest level with every level below it done
	Levels  []Level `json:"levels"`
}

// scanStatus returns the status of the newest scan of a kind for the release
// on the belt (candidate): pass when it has no critical/high findings, fail
// otherwise. The candidate is what the belt's parcel shows, so a checkpoint
// must judge it, not whichever version was re-scanned last (nightly runs
// re-scan every deployed version, older ones included). Only when the
// candidate has no scan of that kind does the newest scan of any version
// stand in, so the checkpoint is not reported missing for a fresh build.
func scanStatus(scans []store.SecurityScan, kind, candidate string) (string, string) {
	var best, bestAny *store.SecurityScan
	for i := range scans {
		s := &scans[i]
		if s.Kind != kind {
			continue
		}
		if bestAny == nil || s.ScannedAt.After(bestAny.ScannedAt) {
			bestAny = s
		}
		if candidate != "" && s.Version == candidate && (best == nil || s.ScannedAt.After(best.ScannedAt)) {
			best = s
		}
	}
	if best == nil {
		best = bestAny
	}
	if best == nil {
		return "missing", "no " + kind + " scan reported"
	}
	d := fmt.Sprintf("%s on %s: %dC %dH %dM %dL", best.Scanner, best.Version, best.Critical, best.High, best.Medium, best.Low)
	if best.Critical > 0 || best.High > 0 {
		return "fail", d
	}
	return "pass", d
}

// DevOps evaluates the seven levels for one app from its config, stored state,
// scans and the prober.
func (p *Promoter) DevOps(ctx context.Context, app string) (DevOpsView, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return DevOpsView{}, ErrAppNotFound
	}
	title := ac.DisplayName
	if title == "" {
		title = ac.Name
	}
	view := DevOpsView{App: app, Title: title}

	hist, _ := p.History(ctx, app)
	var scans []store.SecurityScan
	enforcedKinds := map[string]bool{}
	if sec, err := p.AppSecurity(ctx, app); err == nil {
		scans = sec.Scans
		if sec.Policy.Source != "builtin" {
			for _, k := range sec.Policy.Require {
				enforcedKinds[k] = true
			}
		}
	}
	// The release on the belt: the version in the first ring that has one,
	// the same one the console draws as the parcel.
	candidate := ""
	for _, r := range ring.All() {
		if _, ok := ac.Rings[r.Name]; !ok {
			continue
		}
		if st, err := p.store.GetRingState(ctx, app, r.Name); err == nil && st.CurrentVersion != "" {
			candidate = st.CurrentVersion
			break
		}
	}
	cp := func(id, label, kind string) Checkpoint {
		st, d := scanStatus(scans, kind, candidate)
		return Checkpoint{ID: id, Label: label, Kind: kind, Status: st, Detail: d, Enforced: enforcedKinds[kind]}
	}

	configured := []string{}
	for _, r := range ring.All() {
		if _, ok := ac.Rings[r.Name]; ok {
			configured = append(configured, r.Name)
		}
	}
	kinds := p.cfg.DeployerKinds(ac)

	// 1 — Git: save every change.
	{
		lv := Level{N: 1, ID: "git", Name: "Git", Verb: "Save", Problem: "Something breaks and nobody can tell what changed."}
		repo := ac.SourceRepo
		if repo == "" && ac.GitHub != nil && ac.GitHub.Owner != "" {
			repo = fmt.Sprintf("https://github.com/%s/%s", ac.GitHub.Owner, ac.GitHub.Repo)
		}
		lv.Evidence = append(lv.Evidence, Evidence{Label: "Source repository", OK: repo != "", Detail: orDash(repo), URL: repo})
		lv.Evidence = append(lv.Evidence, Evidence{Label: "Every deploy recorded", OK: len(hist) > 0, Detail: fmt.Sprintf("%d history entries — rewind with rollback", len(hist))})
		lv.Checkpoints = []Checkpoint{cp("secrets", "Secrets scan", config.ScanSecrets)}
		lv.Status = grade(repo != "", len(hist) > 0)
		if repo == "" {
			lv.Next = "Set source_repo (or a github deployer) so every version traces to a commit."
		}
		view.Levels = append(view.Levels, lv)
	}

	// 2 — CI/CD: every change tested, good changes ship on their own.
	{
		lv := Level{N: 2, ID: "cicd", Name: "CI/CD", Verb: "Test", Problem: "Code is saved but never checked, so bad changes reach users."}
		var pipes []string
		for _, pc := range p.cfg.Pipelines {
			for _, st := range pc.Stages {
				if slices.Contains(st.Apps, app) && !slices.Contains(pipes, pc.Title()) {
					pipes = append(pipes, pc.Title())
				}
			}
		}
		promotions, failures := 0, 0
		for _, h := range hist {
			if h.Action == store.ActionPromote {
				promotions++
			}
			if h.Result == store.ResultFailure {
				failures++
			}
		}
		auto := false
		for _, r := range configured {
			if st, err := p.store.GetRingState(ctx, app, r); err == nil && st.AutoPromote {
				auto = true
			}
		}
		healthGated := 0
		for _, r := range configured {
			if ac.Rings[r].HealthURL != "" {
				healthGated++
			}
		}
		lv.Evidence = []Evidence{
			{Label: "Ring pipeline", OK: len(configured) > 1, Detail: strings.Join(configured, " → ")},
			{Label: "Health-gated rings", OK: healthGated > 0, Detail: fmt.Sprintf("%d of %d rings verify health with auto-rollback", healthGated, len(configured))},
			{Label: "Release pipelines", OK: len(pipes) > 0, Detail: orDash(strings.Join(pipes, ", "))},
			{Label: "QA agent", OK: p.cfg.QAAgent.Enabled(), Detail: map[bool]string{true: "reporting go / no-go", false: "not registered"}[p.cfg.QAAgent.Enabled()]},
			{Label: "Auto-promote", OK: auto, Detail: fmt.Sprintf("%d promotions, %d failures recorded", promotions, failures)},
		}
		lv.Checkpoints = []Checkpoint{cp("sast", "Static analysis", config.ScanSAST)}
		lv.Status = grade(len(configured) > 1 && healthGated > 0, len(pipes) > 0 || auto || p.cfg.QAAgent.Enabled())
		if lv.Status != LevelDone {
			lv.Next = "Health-gate every ring and add the app to a pipeline or enable auto-promote on a lower ring."
		}
		view.Levels = append(view.Levels, lv)
	}

	// 3 — Docker: pack the app with everything it needs.
	{
		lv := Level{N: 3, ID: "docker", Name: "Docker", Verb: "Pack", Problem: "It works on a laptop and crashes on the server."}
		images := map[string]bool{}
		for _, r := range configured {
			if img := ac.Rings[r].Image; img != "" {
				images[img] = true
			}
		}
		if ac.K8sJob != nil && ac.K8sJob.Image != "" {
			images[ac.K8sJob.Image+" (runner)"] = true
		}
		names := make([]string, 0, len(images))
		for n := range images {
			names = append(names, n)
		}
		slices.Sort(names)
		lv.Evidence = []Evidence{{Label: "Container images", OK: len(images) > 0, Detail: orDash(strings.Join(names, ", "))}}
		lv.Checkpoints = []Checkpoint{cp("container", "Image scan", config.ScanContainer), cp("sca", "Dependency scan", config.ScanSCA), cp("license", "License scan", config.ScanLicense)}
		containerScanned := lv.Checkpoints[0].Status != "missing"
		lv.Evidence = append(lv.Evidence, Evidence{Label: "Image scanned", OK: containerScanned, Detail: lv.Checkpoints[0].Detail})
		lv.Status = grade(len(images) > 0 || containerScanned, containerScanned)
		if lv.Status != LevelDone {
			lv.Next = "Ship an image per version and POST a container scan for it to /api/security/scans."
		}
		view.Levels = append(view.Levels, lv)
	}

	// 4 — Terraform: the infrastructure lives in a file.
	{
		lv := Level{N: 4, ID: "terraform", Name: "Terraform", Verb: "Build", Problem: "Servers were set up by hand and nobody remembers the clicks."}
		c := ac.IaC
		lv.Evidence = []Evidence{{Label: "Infrastructure as code", OK: c != nil, Detail: "not declared"}}
		if c != nil {
			d := c.ToolOr()
			if c.Path != "" {
				d += " · " + c.Path
			}
			if c.StateBackend != "" {
				d += " · state in " + c.StateBackend
			}
			lv.Evidence[0] = Evidence{Label: "Infrastructure as code", OK: true, Detail: d, URL: c.Repo}
			ws := 0
			for _, r := range configured {
				if c.Workspaces[r] != "" {
					ws++
				}
			}
			lv.Evidence = append(lv.Evidence, Evidence{Label: "Workspace per ring", OK: ws == len(configured), Detail: fmt.Sprintf("%d of %d rings mapped", ws, len(configured))})
		}
		lv.Checkpoints = []Checkpoint{cp("iac", "IaC misconfiguration scan", config.ScanIaC)}
		lv.Status = grade(c != nil, lv.Checkpoints[0].Status == "pass")
		if c == nil {
			lv.Next = "Declare iac: {tool, repo, path, state_backend} so every ring can be rebuilt from code."
		} else if lv.Status != LevelDone {
			lv.Next = "Report an iac scan (tfsec, checkov, trivy config) for each version."
		}
		view.Levels = append(view.Levels, lv)
	}

	// 5 — Kubernetes: keep N copies running, replace crashes.
	{
		lv := Level{N: 5, ID: "kubernetes", Name: "Kubernetes", Verb: "Run", Problem: "Apps crash at 3 AM and someone has to wake up."}
		k8s := kinds[config.DeployerKubectl] || kinds[config.DeployerK8sJob]
		replicaGate := false
		if pol := ac.PromotionPolicy; pol != nil {
			for _, g := range pol.CustomGates {
				if g.KindOr() == "replicas" {
					replicaGate = true
				}
			}
		}
		restart := kinds[config.DeployerKubectl] || (ac.K8sJob != nil && len(ac.K8sJob.RestartArgs) > 0)
		dk := make([]string, 0, len(kinds))
		for k := range kinds {
			dk = append(dk, k)
		}
		slices.Sort(dk)
		lv.Evidence = []Evidence{
			{Label: "Orchestrated deploys", OK: k8s, Detail: strings.Join(dk, ", ")},
			{Label: "Replica floor checkpoint", OK: replicaGate, Detail: map[bool]string{true: "promotion requires ready replicas", false: "not configured"}[replicaGate]},
			{Label: "Restart in place", OK: restart, Detail: map[bool]string{true: "supported", false: "unsupported for this deployer"}[restart]},
		}
		lv.Checkpoints = []Checkpoint{cp("dast", "Dynamic scan", config.ScanDAST)}
		lv.Status = grade(k8s, replicaGate || restart)
		if lv.Status != LevelDone {
			lv.Next = "Deploy with kubectl or k8sjob and add a replicas custom gate so a hop needs ready pods."
		}
		view.Levels = append(view.Levels, lv)
	}

	// 6 — Metrics: spot trouble early by comparing to normal.
	{
		lv := Level{N: 6, ID: "metrics", Name: "Metrics", Verb: "Watch", Problem: "Crashes are handled, but trouble is only noticed once users notice."}
		watched, spikes, samples := 0, 0, 0
		for _, r := range configured {
			if ac.Rings[r].HealthURL == "" {
				continue
			}
			watched++
			if p.obs != nil {
				st := observe.Summarise(p.obs.Series(app, r))
				samples += st.Samples
				if st.Spike {
					spikes++
				}
			}
		}
		grafana := ac.PromotionPolicy != nil && ac.PromotionPolicy.Grafana != nil
		metricGate := false
		if pol := ac.PromotionPolicy; pol != nil {
			for _, g := range pol.CustomGates {
				if g.KindOr() == "metric" {
					metricGate = true
				}
			}
		}
		lv.Evidence = []Evidence{
			{Label: "Continuously probed rings", OK: watched > 0 && p.obs != nil, Detail: fmt.Sprintf("%d of %d rings · %d samples", watched, len(configured), samples)},
			{Label: "Latency vs baseline", OK: spikes == 0, Detail: map[bool]string{true: "within normal range", false: fmt.Sprintf("%d ring(s) spiking", spikes)}[spikes == 0]},
			{Label: "Dashboard checkpoint", OK: grafana || metricGate, Detail: map[bool]string{true: "Grafana / metric query gates promotions", false: "none"}[grafana || metricGate]},
		}
		lv.Checkpoints = []Checkpoint{}
		lv.Status = grade(watched > 0 && p.obs != nil, grafana || metricGate)
		if lv.Status != LevelDone {
			lv.Next = "Give every ring a health_url and gate promotions on a Grafana or metric query."
		}
		view.Levels = append(view.Levels, lv)
	}

	// 7 — Error budgets: pick a target, ship while budget remains.
	{
		lv := Level{N: 7, ID: "error-budget", Name: "Error budgets", Verb: "Budget", Problem: "Nothing is up 100% — so when do you stop shipping and fix?"}
		s := ac.SLO
		if s == nil {
			lv.Evidence = []Evidence{{Label: "SLO", OK: false, Detail: "no target set"}}
			lv.Checkpoints = []Checkpoint{{ID: "error_budget", Label: "Error budget", Kind: "error_budget", Status: "off", Detail: "no SLO"}}
			lv.Status = LevelMissing
			lv.Next = "Set slo: {target: 99.9} — that allows ~43 minutes of downtime a month."
		} else {
			allowed := time.Duration((1 - s.Target/100) * float64(s.WindowOr()))
			lv.Evidence = []Evidence{{Label: "SLO", OK: true, Detail: fmt.Sprintf("%.3g%% over %s → %s of budget", s.Target, humanDur(s.WindowOr()), humanDur(allowed))}}
			status, detail := "off", "not enforced"
			worst := 2.0
			for _, r := range s.RingsFor(ac) {
				if b, ok := p.budget(ac, r, nil); ok && b.RemainingRatio < worst {
					worst = b.RemainingRatio
					detail = fmt.Sprintf("%s: %.0f%% budget left (burn %.1f×)", r, b.RemainingRatio*100, b.BurnRate)
					status = map[bool]string{true: "fail", false: "pass"}[b.Exhausted]
				}
			}
			lv.Evidence = append(lv.Evidence, Evidence{Label: "Budget remaining", OK: status == "pass", Detail: detail})
			lv.Evidence = append(lv.Evidence, Evidence{Label: "Enforced on promotion", OK: s.Enforce, Detail: map[bool]string{true: "exhausted budget blocks deploys", false: "advisory only"}[s.Enforce]})
			lv.Checkpoints = []Checkpoint{{ID: "error_budget", Label: "Error budget", Kind: "error_budget", Status: status, Detail: detail, Enforced: s.Enforce}}
			lv.Status = grade(true, s.Enforce)
			if !s.Enforce {
				lv.Next = "Set slo.enforce: true so a spent budget stops promotions until reliability recovers."
			}
		}
		view.Levels = append(view.Levels, lv)
	}

	pts := 0
	reached := 0
	broken := false
	for _, lv := range view.Levels {
		switch lv.Status {
		case LevelDone:
			pts += 2
		case LevelPartial:
			pts++
		}
		if !broken && lv.Status == LevelDone {
			reached = lv.N
		} else {
			broken = true
		}
	}
	view.Score = pts * 100 / (2 * len(view.Levels))
	view.Reached = reached
	return view, nil
}

// DevOpsFleet evaluates every app.
func (p *Promoter) DevOpsFleet(ctx context.Context) []DevOpsView {
	out := make([]DevOpsView, 0, len(p.cfg.Apps))
	for _, ac := range p.cfg.Apps {
		if v, err := p.DevOps(ctx, ac.Name); err == nil {
			out = append(out, v)
		}
	}
	return out
}

// grade turns a (base, advanced) pair into a level status.
func grade(base, advanced bool) string {
	switch {
	case base && advanced:
		return LevelDone
	case base || advanced:
		return LevelPartial
	default:
		return LevelMissing
	}
}

func humanDur(d time.Duration) string {
	switch {
	case d >= 48*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	case d >= time.Hour:
		return fmt.Sprintf("%.1fh", d.Hours())
	case d >= time.Minute:
		return fmt.Sprintf("%.0fm", d.Minutes())
	default:
		return fmt.Sprintf("%.0fs", d.Seconds())
	}
}

// BudgetRemaining returns the remaining error-budget ratio of a ring when the
// app's SLO covers it (used to publish the slo metric after each probe).
func (p *Promoter) BudgetRemaining(app, ringName string) (float64, bool) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return 0, false
	}
	b, ok := p.budget(ac, ringName, nil)
	return b.RemainingRatio, ok
}
