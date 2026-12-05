package promoter

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/llm"
	"github.com/example/ring-promoter/internal/ring"
	"github.com/example/ring-promoter/internal/store"
)

// The AI crew: named agents, each on its own LLM provider, staffing the
// checkpoints of one or more DevOps levels. How much the crew decides is the
// app's flight mode:
//
//	pilot     humans decide; the crew advises when asked
//	copilot   the crew reviews every hop; a no-go blocks unless a human
//	          overrides it with a reason
//	autopilot the crew reviews every hop; a no-go blocks, and a healthy
//	          landing continues to the next ring while the crew says go
//	          (never into production without the production password)
//
// The crew learns from every deployment run in context: each app's recurring
// blockers (derived from its persisted history) are part of every prompt, and
// the fixer agent writes permanent fixes for them. Models are not retrained.

// Errors of the AI checkpoint.
var (
	ErrAICheckpoint      = errors.New("ai checkpoint: crew says no-go")
	ErrAIOverrideReason  = errors.New("ai override needs a reason")
	ErrInvalidFlightMode = errors.New("invalid flight mode")
	ErrNoFixer           = errors.New("no ai fixer agent configured")
	ErrBlockerNotFound   = errors.New("blocker not found")
)

// AIAgent is one configured crew member bound to its provider.
type AIAgent struct {
	Name         string   `json:"name"`
	Role         string   `json:"role"`
	ProviderName string   `json:"provider"`
	Model        string   `json:"model,omitempty"`
	Levels       []string `json:"levels"`
	Instructions string   `json:"-"`
	Fixer        bool     `json:"fixer"`
	Advisory     bool     `json:"advisory"`
	// ShareFull sends the full brief (URLs, hosts, emails); otherwise those
	// are redacted. Secrets are always scrubbed.
	ShareFull bool         `json:"share_full"`
	Provider  llm.Provider `json:"-"`
}

func (a AIAgent) covers(level string) bool {
	return len(a.Levels) == 0 || slices.Contains(a.Levels, level)
}

// AgentVerdict is one agent's review of one hop.
type AgentVerdict struct {
	Agent      string    `json:"agent"`
	Role       string    `json:"role"`
	Provider   string    `json:"provider"`
	Model      string    `json:"model,omitempty"`
	Levels     []string  `json:"levels"`
	Verdict    string    `json:"verdict"` // go | check | no_go | unknown
	Confidence float64   `json:"confidence"`
	Reasoning  string    `json:"reasoning"`
	Blockers   []string  `json:"blockers,omitempty"`
	Fixes      []string  `json:"fixes,omitempty"`
	Advisory   bool      `json:"advisory"`
	Error      string    `json:"error,omitempty"`
	DurationMs int64     `json:"duration_ms"`
	At         time.Time `json:"at"`
}

// CrewReview is the crew's combined review of deploying a version into a ring.
type CrewReview struct {
	App      string         `json:"app"`
	Ring     string         `json:"ring"`
	Version  string         `json:"version"`
	Mode     string         `json:"mode"`
	Verdict  string         `json:"verdict"` // go | check | no_go | unknown
	Summary  string         `json:"summary"`
	Verdicts []AgentVerdict `json:"verdicts"`
	At       time.Time      `json:"at"`
}

// crewState holds the crew, runtime flight modes, review cache and fixes.
type crewState struct {
	crewMu   sync.Mutex
	crew     []AIAgent
	modes    map[string]string // runtime overrides of config flight_mode
	reviews  map[string]CrewReview
	fixes    map[string]*BlockerFix
	reviewTT time.Duration
	// refusals are checkpoint refusals (409s before any deploy), bounded and
	// in memory; deploy failures come from persisted history instead.
	refusals []refusal
}

type refusal struct {
	app, ring, version, msg string
	at                      time.Time
}

const maxRefusals = 1000

// noteRefusal remembers a checkpoint refusal for learning. A pre-check and
// the operation itself refuse with the same message seconds apart; keep one.
func (p *Promoter) noteRefusal(app, ringName, version, msg string) {
	p.crewMu.Lock()
	defer p.crewMu.Unlock()
	now := p.now()
	for i := len(p.refusals) - 1; i >= 0 && i >= len(p.refusals)-20; i-- {
		r := p.refusals[i]
		if r.app == app && r.ring == ringName && r.version == version && r.msg == msg && now.Sub(r.at) < time.Minute {
			return
		}
	}
	p.refusals = append(p.refusals, refusal{app, ringName, version, msg, now})
	if over := len(p.refusals) - maxRefusals; over > 0 {
		p.refusals = slices.Clone(p.refusals[over:])
	}
}

// SetCrew installs the AI agents (built from config in main).
func (p *Promoter) SetCrew(agents []AIAgent) {
	p.crewMu.Lock()
	defer p.crewMu.Unlock()
	p.crew = agents
}

func (p *Promoter) crewMembers() []AIAgent {
	p.crewMu.Lock()
	defer p.crewMu.Unlock()
	return slices.Clone(p.crew)
}

// FlightMode returns the app's effective flight mode and where it came from
// ("runtime" or "config").
func (p *Promoter) FlightMode(app string) (mode, source string) {
	p.crewMu.Lock()
	m := p.modes[app]
	p.crewMu.Unlock()
	if m != "" {
		return m, "runtime"
	}
	ac, _ := p.cfg.App(app)
	return p.cfg.FlightModeFor(ac), "config"
}

// SetFlightMode switches an app's flight mode at runtime (until restart,
// when config applies again). The API requires the production password to
// engage autopilot.
func (p *Promoter) SetFlightMode(ctx context.Context, app, mode string) error {
	if _, ok := p.cfg.App(app); !ok {
		return ErrAppNotFound
	}
	if !slices.Contains(config.FlightModes, mode) {
		return fmt.Errorf("%w %q (want %s)", ErrInvalidFlightMode, mode, strings.Join(config.FlightModes, ", "))
	}
	p.crewMu.Lock()
	if p.modes == nil {
		p.modes = map[string]string{}
	}
	p.modes[app] = mode
	p.crewMu.Unlock()
	p.audit(ctx, store.AuditEvent{App: app, Category: store.AuditConfig, Action: "flight_mode",
		Detail: auditDetail(map[string]string{"mode": mode})})
	return nil
}

func reviewKey(app, ringName, version string) string { return app + "/" + ringName + "/" + version }

// CachedReview returns the crew's latest review of a hop, if any.
func (p *Promoter) CachedReview(app, ringName, version string) (CrewReview, bool) {
	p.crewMu.Lock()
	defer p.crewMu.Unlock()
	r, ok := p.reviews[reviewKey(app, ringName, version)]
	return r, ok
}

// RecentReviews returns the app's cached reviews, newest first.
func (p *Promoter) RecentReviews(app string) []CrewReview {
	p.crewMu.Lock()
	defer p.crewMu.Unlock()
	var out []CrewReview
	for _, r := range p.reviews {
		if r.App == app {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	if len(out) > 10 {
		out = out[:10]
	}
	return out
}

// levelsForRing maps a target ring to the DevOps levels whose checkpoints a
// hop into it must clear. Early rings exercise build & test; later rings add
// runtime, metrics and the error budget.
func levelsForRing(ringName string) []string {
	all := ring.All()
	idx := 0
	for i, r := range all {
		if r.Name == ringName {
			idx = i
		}
	}
	switch {
	case idx == 0:
		return []string{"git", "cicd", "docker"}
	case idx < len(all)-1:
		return []string{"git", "cicd", "docker", "terraform", "kubernetes"}
	default:
		return slices.Clone(config.LevelIDs)
	}
}

const crewSystem = `You are %s, an AI release checkpoint agent (%s) inside Ring Promoter, a deployment control plane that promotes versions through rings int → test → acc → prod.
You review whether ONE version may enter ONE ring. You are reviewing these DevOps levels: %s.
Judge only from the evidence given; never invent facts. Prefer shipping small changes quickly, but stop anything that would hurt users or leak secrets.
Learn from the app's recurring blockers: if this hop repeats a known blocker, say so and give the permanent fix.
Calibrate to the ring's risk, which the brief states:
- Early rings (int, test) exist to try changes. Use no_go there only for leaked secrets or a version that cannot work at all; flag vulnerabilities as "check".
- Guarded rings (acc, prod) may get no_go for vulnerabilities over the policy limits, missing required scans, an exhausted error budget or an unhealthy target.
- Missing optional tooling (no QA agent, no release pipeline, no IaC yet) is advice for "fixes", never a reason for no_go.
- Only call a checkpoint "enforced" if the brief says it is enforced for THIS ring.
Answer ONLY with JSON: {"verdict":"go|check|no_go","confidence":0..1,"reasoning":"2-4 sentences","blockers":["..."],"fixes":["..."]}.
"check" means a human should look; "no_go" means this must not ship as is.%s`

// ReviewHop asks every crew member covering the hop's levels for a verdict,
// concurrently, and caches the combined review. Unavailable providers give
// "unknown", which never blocks.
func (p *Promoter) ReviewHop(ctx context.Context, app, ringName, version string) (CrewReview, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return CrewReview{}, ErrAppNotFound
	}
	mode, _ := p.FlightMode(app)
	rev := CrewReview{App: app, Ring: ringName, Version: version, Mode: mode, At: p.now()}
	levels := levelsForRing(ringName)
	var agents []AIAgent
	for _, a := range p.crewMembers() {
		if a.Fixer && len(a.Levels) == 0 {
			continue // a pure fixer does not review hops
		}
		for _, l := range levels {
			if a.covers(l) {
				agents = append(agents, a)
				break
			}
		}
	}
	if len(agents) == 0 {
		rev.Verdict, rev.Summary = "unknown", "no AI agents staff these checkpoints"
		return rev, nil
	}
	brief := p.hopBrief(ctx, ac, ringName, version, levels)

	rev.Verdicts = make([]AgentVerdict, len(agents))
	var wg sync.WaitGroup
	for i, a := range agents {
		wg.Add(1)
		go func(i int, a AIAgent) {
			defer wg.Done()
			rev.Verdicts[i] = p.askAgent(ctx, a, levels, brief)
		}(i, a)
	}
	wg.Wait()
	if earlyRing(ringName) {
		for i := range rev.Verdicts {
			calibrateEarly(&rev.Verdicts[i])
		}
	}
	rev.Verdict, rev.Summary = combine(rev.Verdicts)

	p.crewMu.Lock()
	if p.reviews == nil {
		p.reviews = map[string]CrewReview{}
	}
	p.reviews[reviewKey(app, ringName, version)] = rev
	p.crewMu.Unlock()
	return rev, nil
}

func (p *Promoter) askAgent(ctx context.Context, a AIAgent, levels []string, brief string) AgentVerdict {
	mine := []string{}
	for _, l := range levels {
		if a.covers(l) {
			mine = append(mine, l)
		}
	}
	v := AgentVerdict{Agent: a.Name, Role: a.Role, Provider: a.ProviderName, Model: a.Model, Levels: mine, Advisory: a.Advisory, At: p.now()}
	extra := ""
	if a.Instructions != "" {
		extra = "\nTeam instructions: " + a.Instructions
	}
	cctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	start := time.Now()
	res, err := a.Provider.Complete(cctx, llm.Request{
		System:      fmt.Sprintf(crewSystem, a.Name, orDash(a.Role), strings.Join(mine, ", "), extra),
		Messages:    []llm.Message{{Role: "user", Content: redactPrompt(brief, a.ShareFull)}},
		Format:      json.RawMessage(`"json"`),
		Temperature: 0.1,
		// Room for a frontier model's fuller reasoning: 900 truncated Claude
		// Opus mid-JSON. The answer itself stays short (2-4 sentences).
		MaxTokens: 4000,
	})
	v.DurationMs = time.Since(start).Milliseconds()
	if err != nil {
		v.Verdict, v.Error = "unknown", err.Error()
		return v
	}
	var out struct {
		Verdict    string   `json:"verdict"`
		Confidence float64  `json:"confidence"`
		Reasoning  string   `json:"reasoning"`
		Blockers   []string `json:"blockers"`
		Fixes      []string `json:"fixes"`
	}
	if err := llm.Decode(res.Text, &out); err != nil {
		v.Verdict, v.Error = "unknown", "unreadable answer: "+err.Error()
		return v
	}
	switch strings.ToLower(strings.ReplaceAll(out.Verdict, "-", "_")) {
	case "go":
		v.Verdict = "go"
	case "no_go", "nogo", "no go":
		v.Verdict = "no_go"
	case "check":
		v.Verdict = "check"
	default:
		v.Verdict = "unknown"
	}
	v.Confidence = max(0, min(1, out.Confidence))
	v.Reasoning, v.Blockers, v.Fixes = out.Reasoning, out.Blockers, out.Fixes
	return v
}

// combine folds agent verdicts: any blocking no-go wins, then check, then go.
func combine(vs []AgentVerdict) (string, string) {
	var noGo, check, goes, unknown []string
	for _, v := range vs {
		switch {
		case v.Verdict == "no_go" && !v.Advisory:
			noGo = append(noGo, v.Agent)
		case v.Verdict == "no_go" || v.Verdict == "check":
			check = append(check, v.Agent)
		case v.Verdict == "go":
			goes = append(goes, v.Agent)
		default:
			unknown = append(unknown, v.Agent)
		}
	}
	switch {
	case len(noGo) > 0:
		return "no_go", "no-go from " + strings.Join(noGo, ", ")
	case len(check) > 0:
		return "check", "a human should look: " + strings.Join(check, ", ")
	case len(goes) > 0:
		s := fmt.Sprintf("go from %d agent(s)", len(goes))
		if len(unknown) > 0 {
			s += fmt.Sprintf("; %d unavailable", len(unknown))
		}
		return "go", s
	default:
		return "unknown", "no agent could answer"
	}
}

// hopBrief is the evidence every agent reviews.
func (p *Promoter) hopBrief(ctx context.Context, ac config.AppConfig, ringName, version string, levels []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Application: %s\nTarget ring: %s (%s)\nVersion: %s\n", ac.Name, ringName, ringTier(ringName), version)
	if pol, _, ok := p.cfg.SecurityPolicyFor(ac.Name); ok {
		fmt.Fprintf(&b, "Security policy enforced for this ring: %t\n", pol.Guards(ringName))
	} else {
		b.WriteString("Security policy: none configured (scans are advisory)\n")
	}
	if ac.SLO != nil {
		fmt.Fprintf(&b, "SLO %.3g%%, enforced for this ring: %t\n", ac.SLO.Target, ac.SLO.Enforce && ac.SLO.Covers(ac, ringName))
	}
	b.WriteString("\n")
	if dv, err := p.DevOps(ctx, ac.Name); err == nil {
		b.WriteString("DevOps levels:\n")
		for _, l := range dv.Levels {
			if !slices.Contains(levels, l.ID) {
				continue
			}
			fmt.Fprintf(&b, "- L%d %s [%s]\n", l.N, l.Name, l.Status)
			for _, e := range l.Evidence {
				fmt.Fprintf(&b, "    %s %s: %s\n", map[bool]string{true: "✓", false: "✗"}[e.OK], e.Label, e.Detail)
			}
			for _, c := range l.Checkpoints {
				fmt.Fprintf(&b, "    checkpoint %s: %s (%s)%s\n", c.Label, c.Status, c.Detail, map[bool]string{true: " ENFORCED", false: ""}[c.Enforced])
			}
		}
	}
	if ev, err := p.EvaluateSecurity(ctx, ac.Name, ringName, version); err == nil {
		fmt.Fprintf(&b, "\nSecurity checkpoint for %s: %s — %s (C%d H%d M%d L%d, %d waived)\n", version, ev.Verdict, ev.Detail,
			ev.Counts.Critical, ev.Counts.High, ev.Counts.Medium, ev.Counts.Low, ev.Waived)
	}
	if o, err := p.Observability(ctx, ac.Name); err == nil {
		for _, r := range o.Rings {
			if !r.Watched || r.Stats.Samples == 0 {
				continue
			}
			fmt.Fprintf(&b, "Ring %s: uptime %.2f%%, p95 %dms, baseline %.0fms, spike %t", r.Ring.Name, r.Stats.Uptime, r.Stats.P95Ms, r.Stats.BaselineMs, r.Stats.Spike)
			if r.Budget != nil {
				fmt.Fprintf(&b, ", error budget %.0f%% left", r.Budget.RemainingRatio*100)
			}
			b.WriteString("\n")
		}
	}
	if hist, err := p.History(ctx, ac.Name); err == nil {
		b.WriteString("\nRecent deployment runs (newest first):\n")
		for i, h := range hist {
			if i == 8 {
				break
			}
			fmt.Fprintf(&b, "- %s %s %s→%s %s: %s\n", h.CreatedAt.Format(time.RFC3339), h.Action, orDash(h.FromVersion), h.ToVersion, h.Result, truncate(h.Message, 160))
		}
	}
	if p.cfg.AI.Learns() {
		if bl, err := p.Blockers(ctx, ac.Name); err == nil && len(bl) > 0 {
			b.WriteString("\nRecurring blockers learned from past runs:\n")
			for i, x := range bl {
				if i == 5 {
					break
				}
				fmt.Fprintf(&b, "- [%s] ×%d (last %s): %s\n", x.Category, x.Count, x.LastSeen.Format("2006-01-02"), x.Example)
			}
		}
	}
	return b.String()
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

// aiCheckpointGate turns the crew's review into a promotion checkpoint in
// copilot and autopilot.
type aiCheckpointGate struct{}

func (aiCheckpointGate) Name() string { return "ai" }

func (aiCheckpointGate) Evaluate(ctx context.Context, p *Promoter, req GateRequest) GateResult {
	mode, _ := p.FlightMode(req.App)
	if mode == config.FlightPilot || len(p.crewMembers()) == 0 {
		return GateResult{Gate: "ai", Verdict: GateVerdictSkipped}
	}
	// The API pre-validates inside the HTTP request, before spawning the job.
	// Model calls can take far longer than a client waits, so the pre-check
	// only uses a fresh cached review (e.g. from "Ask the crew"); otherwise
	// the review runs in the job, which has the operation timeout.
	rev, ok := p.CachedReview(req.App, req.TargetRing, req.Version)
	fresh := ok && p.now().Sub(rev.At) <= 10*time.Minute
	if !fresh && isValidateOnly(ctx) {
		return GateResult{Gate: "ai", Verdict: GateVerdictSkipped}
	}
	if !fresh {
		var err error
		if rev, err = p.ReviewHop(ctx, req.App, req.TargetRing, req.Version); err != nil {
			return GateResult{Gate: "ai", Verdict: GateVerdictSkipped}
		}
	}
	detail := fmt.Sprintf("ai checkpoint (%s): %s", mode, rev.Summary)
	if rev.Verdict != "no_go" {
		return GateResult{Gate: "ai", Verdict: GateVerdictPass, Detail: detail}
	}
	in := req.Inputs
	if mode == config.FlightCoPilot && in.OverrideAI {
		if strings.TrimSpace(in.OverrideReason) == "" {
			return GateResult{Gate: "ai", Verdict: GateVerdictFail, Detail: detail, Err: ErrAIOverrideReason}
		}
		if !isValidateOnly(ctx) {
			p.audit(ctx, store.AuditEvent{App: req.App, Ring: req.TargetRing, Category: store.AuditOverride, Action: "ai",
				Version: req.Version, Detail: auditDetail(map[string]string{"reason": in.OverrideReason, "crew": rev.Summary})})
		}
		return GateResult{Gate: "ai", Verdict: GateVerdictOverridden, Detail: detail + " — overridden by a human: " + in.OverrideReason}
	}
	return GateResult{Gate: "ai", Verdict: GateVerdictFail, Detail: detail, Err: fmt.Errorf("%w: %s", ErrAICheckpoint, rev.Summary)}
}

// autopilotContinues reports whether autopilot carries a healthy landing in
// fromRing on to the next ring. Never into the last (production) ring — that
// stays behind the password-gated auto-promote switch.
func (p *Promoter) autopilotContinues(app, fromRing string) bool {
	mode, _ := p.FlightMode(app)
	if mode != config.FlightAutoPilot || len(p.crewMembers()) == 0 {
		return false
	}
	next, ok := ring.Next(fromRing)
	if !ok {
		return false
	}
	all := ring.All()
	return next.Name != all[len(all)-1].Name
}

// ---- learning from every run: blockers ----

// Blocker is a recurring failure signature learned from deployment history.
type Blocker struct {
	ID        string    `json:"id"`
	Category  string    `json:"category"`
	Signature string    `json:"signature"`
	Example   string    `json:"example"`
	Count     int       `json:"count"`
	Rings     []string  `json:"rings"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	// Resolved is true when a success in the same ring followed the last hit.
	Resolved bool        `json:"resolved"`
	Fix      *BlockerFix `json:"fix,omitempty"`
}

var (
	reVersion = regexp.MustCompile(`\bv?\d+(\.\d+)+[-\w.]*\b|\b[0-9a-f]{7,40}\b|\bsha-[0-9a-f]+\b`)
	reNumber  = regexp.MustCompile(`\b\d+\b`)
	reURL     = regexp.MustCompile(`https?://\S+`)
	reSpace   = regexp.MustCompile(`\s+`)
)

// blockerSignature normalises a failure message so recurrences group.
func blockerSignature(msg string) string {
	s := strings.ToLower(msg)
	s = reURL.ReplaceAllString(s, "<url>")
	s = reVersion.ReplaceAllString(s, "<ver>")
	s = reNumber.ReplaceAllString(s, "<n>")
	s = reSpace.ReplaceAllString(strings.TrimSpace(s), " ")
	return truncate(s, 140)
}

func blockerCategory(msg string) string {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "security") || strings.Contains(m, "scan") || strings.Contains(m, "cve"):
		return "security"
	case strings.Contains(m, "budget"):
		return "error-budget"
	case strings.Contains(m, "ai checkpoint"):
		return "ai-checkpoint"
	case strings.Contains(m, "health") || strings.Contains(m, "unhealthy") || strings.Contains(m, "status"):
		return "health"
	case strings.Contains(m, "timeout") || strings.Contains(m, "deadline"):
		return "timeout"
	case strings.Contains(m, "window") || strings.Contains(m, "sign-off") || strings.Contains(m, "change-request") || strings.Contains(m, "gate"):
		return "policy"
	case strings.Contains(m, "image") || strings.Contains(m, "pull") || strings.Contains(m, "rollout") || strings.Contains(m, "workflow") || strings.Contains(m, "job"):
		return "deploy"
	default:
		return "other"
	}
}

// Blockers groups the app's failed runs into recurring signatures, most
// frequent first. History is persisted, so learning survives restarts.
func (p *Promoter) Blockers(ctx context.Context, app string) ([]Blocker, error) {
	hist, err := p.History(ctx, app)
	if err != nil {
		return nil, err
	}
	by := map[string]*Blocker{}
	lastOK := map[string]time.Time{}
	p.crewMu.Lock()
	for _, r := range p.refusals {
		if r.app == app {
			hist = append(hist, store.HistoryEntry{App: app, Ring: r.ring, ToVersion: r.version,
				Result: store.ResultFailure, Message: "checkpoint refused: " + r.msg, CreatedAt: r.at})
		}
	}
	p.crewMu.Unlock()
	for _, h := range hist {
		if h.Result == store.ResultSuccess {
			if h.CreatedAt.After(lastOK[h.Ring]) {
				lastOK[h.Ring] = h.CreatedAt
			}
			continue
		}
		sig := blockerSignature(h.Message)
		sum := sha1.Sum([]byte(sig))
		id := hex.EncodeToString(sum[:])[:12]
		bl := by[id]
		if bl == nil {
			bl = &Blocker{ID: id, Category: blockerCategory(h.Message), Signature: sig, Example: truncate(h.Message, 300), FirstSeen: h.CreatedAt, LastSeen: h.CreatedAt}
			by[id] = bl
		}
		bl.Count++
		if !slices.Contains(bl.Rings, h.Ring) {
			bl.Rings = append(bl.Rings, h.Ring)
		}
		if h.CreatedAt.Before(bl.FirstSeen) {
			bl.FirstSeen = h.CreatedAt
		}
		if h.CreatedAt.After(bl.LastSeen) {
			bl.LastSeen, bl.Example = h.CreatedAt, truncate(h.Message, 300)
		}
	}
	out := make([]Blocker, 0, len(by))
	p.crewMu.Lock()
	for _, bl := range by {
		bl.Resolved = true
		for _, r := range bl.Rings {
			if !lastOK[r].After(bl.LastSeen) {
				bl.Resolved = false
			}
		}
		if f := p.fixes[app+"/"+bl.ID]; f != nil {
			cp := *f
			bl.Fix = &cp
		}
		out = append(out, *bl)
	}
	p.crewMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].LastSeen.After(out[j].LastSeen)
	})
	return out, nil
}

// ---- AI code fixer ----

// BlockerFix is the fixer agent's permanent fix for a recurring blocker.
type BlockerFix struct {
	Status      string    `json:"status"` // running | done | failed
	Agent       string    `json:"agent,omitempty"`
	Provider    string    `json:"provider,omitempty"`
	RootCause   string    `json:"root_cause,omitempty"`
	Fix         string    `json:"fix,omitempty"`
	Patch       string    `json:"patch,omitempty"`
	Prevention  string    `json:"prevention,omitempty"`
	Checkpoint  string    `json:"checkpoint,omitempty"`
	Error       string    `json:"error,omitempty"`
	RequestedAt time.Time `json:"requested_at"`
	FinishedAt  time.Time `json:"finished_at,omitempty"`
}

const fixerSystem = `You are %s, the AI code fixer inside Ring Promoter. A deployment blocker keeps recurring for an application.
Find the most likely root cause from the evidence and propose a PERMANENT fix — code, CI, Dockerfile, Kubernetes manifest, Terraform or Ring Promoter config — so it never blocks a release again.
Then propose a checkpoint (a test, scan or config gate) that would catch it before the hop next time.
Never invent file contents you have not seen; when unsure, give the patch as a clearly-marked sketch.
Answer ONLY with a JSON object with these string fields:
- root_cause: the most likely cause, citing the evidence.
- fix: numbered steps a developer follows to fix it for good.
- patch: the actual change as a unified diff or a config/YAML snippet (empty string if no file change applies).
- prevention: how to stop this class of problem coming back.
- checkpoint: a concrete test, scan or Ring Promoter gate that would have caught it before the hop.
Write real content for every field — never repeat these descriptions.%s`

func (p *Promoter) fixer() (AIAgent, bool) {
	crew := p.crewMembers()
	for _, a := range crew {
		if a.Fixer {
			return a, true
		}
	}
	if len(crew) > 0 {
		return crew[0], true
	}
	return AIAgent{}, false
}

// RequestFix starts (or returns) the fixer agent's work on one blocker. It runs
// detached from the request and is polled through Blockers / BlockerFix.
func (p *Promoter) RequestFix(ctx context.Context, app, blockerID string) (BlockerFix, error) {
	a, ok := p.fixer()
	if !ok {
		return BlockerFix{}, ErrNoFixer
	}
	bls, err := p.Blockers(ctx, app)
	if err != nil {
		return BlockerFix{}, err
	}
	var bl *Blocker
	for i := range bls {
		if bls[i].ID == blockerID {
			bl = &bls[i]
		}
	}
	if bl == nil {
		return BlockerFix{}, ErrBlockerNotFound
	}
	key := app + "/" + blockerID
	p.crewMu.Lock()
	if p.fixes == nil {
		p.fixes = map[string]*BlockerFix{}
	}
	if f := p.fixes[key]; f != nil && f.Status == "running" {
		cp := *f
		p.crewMu.Unlock()
		return cp, nil
	}
	f := &BlockerFix{Status: "running", Agent: a.Name, Provider: a.ProviderName, RequestedAt: p.now()}
	p.fixes[key] = f
	p.crewMu.Unlock()

	ac, _ := p.cfg.App(app)
	brief := p.hopBrief(context.WithoutCancel(ctx), ac, firstOr(bl.Rings, ""), "", slices.Clone(config.LevelIDs))
	brief += fmt.Sprintf("\nBLOCKER TO FIX PERMANENTLY\ncategory: %s\nseen %d times in rings %s between %s and %s\nlatest message: %s\n",
		bl.Category, bl.Count, strings.Join(bl.Rings, ", "), bl.FirstSeen.Format(time.RFC3339), bl.LastSeen.Format(time.RFC3339), bl.Example)
	if ac.SourceRepo != "" {
		brief += "source repository: " + ac.SourceRepo + "\n"
	}
	if ac.IaC != nil && ac.IaC.Repo != "" {
		brief += "infrastructure repository: " + ac.IaC.Repo + " path " + ac.IaC.Path + "\n"
	}
	extra := ""
	if a.Instructions != "" {
		extra = "\nTeam instructions: " + a.Instructions
	}

	go func() {
		cctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		res, err := a.Provider.Complete(cctx, llm.Request{
			System:      fmt.Sprintf(fixerSystem, a.Name, extra),
			Messages:    []llm.Message{{Role: "user", Content: redactPrompt(brief, a.ShareFull)}},
			Format:      json.RawMessage(`"json"`),
			Temperature: 0.2,
			// A patch plus root cause and prevention: Claude Opus was cut off
			// at 2500 on a real refused checkpoint.
			MaxTokens: 8000,
		})
		var raw struct {
			RootCause  flexText `json:"root_cause"`
			Fix        flexText `json:"fix"`
			Patch      flexText `json:"patch"`
			Prevention flexText `json:"prevention"`
			Checkpoint flexText `json:"checkpoint"`
		}
		if err == nil {
			err = llm.Decode(res.Text, &raw)
		}
		out := struct{ RootCause, Fix, Patch, Prevention, Checkpoint string }{
			string(raw.RootCause), string(raw.Fix), string(raw.Patch), string(raw.Prevention), string(raw.Checkpoint)}
		if err == nil && (echoesTemplate(out.Fix) || echoesTemplate(out.Patch) || strings.TrimSpace(out.RootCause) == "") {
			err = errors.New("the model returned the answer template instead of a fix; try again or use a stronger model")
		}
		p.crewMu.Lock()
		defer p.crewMu.Unlock()
		f.FinishedAt = p.now()
		if err != nil {
			f.Status, f.Error = "failed", err.Error()
			return
		}
		f.Status = "done"
		f.RootCause, f.Fix, f.Patch, f.Prevention, f.Checkpoint = out.RootCause, out.Fix, out.Patch, out.Prevention, out.Checkpoint
	}()
	return *f, nil
}

func firstOr(s []string, def string) string {
	if len(s) > 0 {
		return s[0]
	}
	return def
}

// ---- time to market: DORA metrics from history ----

// DORA are the four delivery metrics, computed from the last 30 days of the
// app's history in its last configured ring.
type DORA struct {
	Ring string `json:"ring"`
	// DeploysPerWeek: successful seeds/promotions into the ring.
	DeploysPerWeek float64 `json:"deploys_per_week"`
	// LeadTimeHours: median time from a version's first appearance in any
	// ring to its successful arrival in this ring (-1 = unknown).
	LeadTimeHours float64 `json:"lead_time_hours"`
	// ChangeFailureRate: failed deploys + rollbacks over all deploys, 0..1.
	ChangeFailureRate float64 `json:"change_failure_rate"`
	// MTTRMinutes: mean time from a failure to the next success (-1 = none).
	MTTRMinutes float64 `json:"mttr_minutes"`
	// Tier: elite | high | medium | low (DORA-style banding).
	Tier string `json:"tier"`
}

// Delivery computes DORA metrics for the app.
func (p *Promoter) Delivery(ctx context.Context, app string) (DORA, error) {
	ac, ok := p.cfg.App(app)
	if !ok {
		return DORA{}, ErrAppNotFound
	}
	hist, err := p.History(ctx, app)
	if err != nil {
		return DORA{}, err
	}
	last := ""
	for _, r := range ring.All() {
		if _, ok := ac.Rings[r.Name]; ok {
			last = r.Name
		}
	}
	d := DORA{Ring: last, LeadTimeHours: -1, MTTRMinutes: -1}
	since := p.now().Add(-30 * 24 * time.Hour)
	firstSeen := map[string]time.Time{}
	// history is newest first; walk oldest first
	ordered := slices.Clone(hist)
	slices.Reverse(ordered)
	var deploys, fails int
	var leads []float64
	var failAt time.Time
	var mttr []float64
	for _, h := range ordered {
		if h.ToVersion != "" {
			if t, ok := firstSeen[h.ToVersion]; !ok || h.CreatedAt.Before(t) {
				firstSeen[h.ToVersion] = h.CreatedAt
			}
		}
		if h.Ring != last || h.CreatedAt.Before(since) || h.Action == store.ActionRestart {
			continue
		}
		deploys++
		if h.Result == store.ResultFailure || h.Action == store.ActionRollback {
			fails++
			if failAt.IsZero() {
				failAt = h.CreatedAt
			}
			continue
		}
		if !failAt.IsZero() {
			mttr = append(mttr, h.CreatedAt.Sub(failAt).Minutes())
			failAt = time.Time{}
		}
		if t, ok := firstSeen[h.ToVersion]; ok {
			leads = append(leads, h.CreatedAt.Sub(t).Hours())
		}
	}
	d.DeploysPerWeek = float64(deploys-fails) / (30.0 / 7)
	if deploys > 0 {
		d.ChangeFailureRate = float64(fails) / float64(deploys)
	}
	if len(leads) > 0 {
		slices.Sort(leads)
		d.LeadTimeHours = leads[len(leads)/2]
	}
	if len(mttr) > 0 {
		sum := 0.0
		for _, m := range mttr {
			sum += m
		}
		d.MTTRMinutes = sum / float64(len(mttr))
	}
	switch {
	case d.DeploysPerWeek >= 7 && d.ChangeFailureRate <= 0.15 && (d.LeadTimeHours >= 0 && d.LeadTimeHours < 24):
		d.Tier = "elite"
	case d.DeploysPerWeek >= 1 && d.ChangeFailureRate <= 0.3:
		d.Tier = "high"
	case d.DeploysPerWeek >= 0.25:
		d.Tier = "medium"
	default:
		d.Tier = "low"
	}
	return d, nil
}

// CopilotView is the app's AI crew page: mode, crew, learnings, delivery.
type CopilotView struct {
	App        string       `json:"app"`
	Mode       string       `json:"mode"`
	ModeSource string       `json:"mode_source"`
	Modes      []string     `json:"modes"`
	Crew       []AIAgent    `json:"crew"`
	Learning   bool         `json:"learning"`
	Blockers   []Blocker    `json:"blockers"`
	Delivery   DORA         `json:"delivery"`
	Reviews    []CrewReview `json:"reviews"`
}

// Copilot assembles the AI crew view for one app.
func (p *Promoter) Copilot(ctx context.Context, app string) (CopilotView, error) {
	if _, ok := p.cfg.App(app); !ok {
		return CopilotView{}, ErrAppNotFound
	}
	mode, src := p.FlightMode(app)
	bl, err := p.Blockers(ctx, app)
	if err != nil {
		return CopilotView{}, err
	}
	dora, _ := p.Delivery(ctx, app)
	crew := p.crewMembers()
	if crew == nil {
		crew = []AIAgent{}
	}
	reviews := p.RecentReviews(app)
	if reviews == nil {
		reviews = []CrewReview{}
	}
	return CopilotView{App: app, Mode: mode, ModeSource: src, Modes: config.FlightModes, Crew: crew,
		Learning: p.cfg.AI.Learns(), Blockers: bl, Delivery: dora, Reviews: reviews}, nil
}

// ringTier describes a ring's risk for the crew's calibration.
func ringTier(ringName string) string {
	all := ring.All()
	for i, r := range all {
		if r.Name != ringName {
			continue
		}
		switch {
		case i == len(all)-1:
			return "production — guarded, users see it"
		case i >= len(all)-2:
			return "pre-production — guarded"
		default:
			return "early test ring — low risk, exists to try changes"
		}
	}
	return "unknown ring"
}

// earlyRing reports whether ringName is before the last two (guarded) rings.
func earlyRing(ringName string) bool {
	all := ring.All()
	for i, r := range all {
		if r.Name == ringName {
			return i < len(all)-2
		}
	}
	return false
}

var reLeak = regexp.MustCompile(`(?i)secret|credential|leak|password|private key|api key|access[ _-]?key|token`)

// reLeakEvidence says a secret was actually found, not merely that the
// secrets scan is missing or stale.
var reLeakEvidence = regexp.MustCompile(`(?i)leak|expos|hard-?coded|committed|plain-?text|found|detected|\b[1-9]\d*\s+(?:critical\s+|high\s+)?(?:secret|finding|credential)`)

// reNoScan is a missing, stale or unrun scan: a process gap, not a leak.
var reNoScan = regexp.MustCompile(`(?i)missing|absent|not (?:yet )?(?:run|scanned|present|reported)|no (?:secrets? )?scan|stale|out of date|older than`)

// isLeak reports a blocker that names a leaked secret. "Missing secrets scan"
// is not one: on an early ring that is a check, not a no-go.
func isLeak(blocker string) bool {
	return reLeak.MatchString(blocker) && reLeakEvidence.MatchString(blocker) && !reNoScan.MatchString(blocker)
}

// calibrateEarly is the deterministic guardrail behind the prompt: on early
// test rings a model may block only for leaked secrets. Any other no-go is
// downgraded to "check", so a cautious model cannot stall the rings that exist
// to try changes. Guarded rings keep every no-go.
func calibrateEarly(v *AgentVerdict) {
	if v.Verdict != "no_go" {
		return
	}
	for _, b := range v.Blockers {
		if isLeak(b) {
			return
		}
	}
	v.Verdict = "check"
	v.Reasoning = "[early ring: no-go downgraded to check — only leaked secrets block here] " + v.Reasoning
}

// echoesTemplate catches a model copying the prompt's field descriptions back.
func echoesTemplate(v string) bool {
	t := strings.ToLower(strings.TrimSpace(v))
	for _, p := range []string{"step-by-step", "unified diff or config snippet", "numbered steps a developer", "the actual change as a unified diff"} {
		if t == p || strings.HasPrefix(t, p) {
			return true
		}
	}
	return false
}

// flexText decodes a JSON string, or a list of strings joined as numbered
// lines — models often answer "steps" as an array.
type flexText string

func (f *flexText) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		*f = flexText(s)
		return nil
	}
	var list []any
	if err := json.Unmarshal(b, &list); err != nil {
		return err
	}
	var lines []string
	for i, v := range list {
		lines = append(lines, fmt.Sprintf("%d. %v", i+1, v))
	}
	*f = flexText(strings.Join(lines, "\n"))
	return nil
}
