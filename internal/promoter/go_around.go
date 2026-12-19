// Go-around: a failed deploy comes round and tries again.
//
// Seed and Promote wrap one attempt (seedOnce / promoteOnce). When an attempt
// fails to deploy, or deploys but never gets healthy, and the app's go-around
// policy allows it (config.GoAroundFor), Ring Promoter decides on a remedy,
// waits, and runs the failed step again. Only deploy, health and timeout
// failures go around: a closed gate, a security block, an AI no-go or a
// missing version is returned as an error or classified "stop", because
// another try cannot change the outcome.
//
// Remedies come from a fixed, safe menu, so neither the rules nor the AI can do
// anything a person could not: try again after the normal backoff, wait longer,
// give the health check more patience, or stop. Known issues are matched first
// (built-in rules, then the app's learned blockers); when the app has an AI
// crew and go_around.ai is on, the crew picks the remedy, bounded by the rules
// (it can never turn a hard stop into another try). When every attempt has
// failed and go_around.auto_fix is on, the fixer agent drafts a permanent fix.
//
// The application lock is released between attempts, so a person can still
// roll back or intervene while a go-around is waiting.
package promoter

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/config"
	"github.com/example/ring-promoter/internal/llm"
	"github.com/example/ring-promoter/internal/store"
)

// Remedy is what happens before the next go-around.
type Remedy string

const (
	RemedyRetry   Remedy = "retry"   // wait the normal backoff, then try again
	RemedyWait    Remedy = "wait"    // wait longer than the normal backoff
	RemedyPatient Remedy = "patient" // try again with twice the health-check patience
	RemedyStop    Remedy = "stop"    // another try cannot help
)

// GoAroundPlan is one decision between attempts.
type GoAroundPlan struct {
	Remedy Remedy        `json:"remedy"`
	Wait   time.Duration `json:"-"`
	Reason string        `json:"reason"`
	// By is "rules" or the AI agent's name.
	By string `json:"by"`
	// Hard marks a rule stop the AI may not overrule.
	Hard bool `json:"-"`
}

// ---- health patience rides the context into checkWithRetries ----

type patienceKey struct{}

func withHealthPatience(ctx context.Context, factor int) context.Context {
	return context.WithValue(ctx, patienceKey{}, factor)
}

func healthPatience(ctx context.Context) int {
	if f, ok := ctx.Value(patienceKey{}).(int); ok && f > 1 {
		return f
	}
	return 1
}

// GoAroundPolicy returns the resolved go-around policy for an app.
func (p *Promoter) GoAroundPolicy(app string) config.GoAround {
	return p.cfg.GoAroundFor(app)
}

// Seed sets an initial version for one ring, deploys it and health-checks it,
// going around on a failed deploy when the app's policy allows. A hop of the
// auto-promote chain that fails afterwards goes around as that hop.
func (p *Promoter) Seed(ctx context.Context, app, ringName, version string) (Result, error) {
	res, err := p.seedOnce(ctx, app, ringName, version)
	return p.goAround(ctx, app, res, err)
}

// Promote copies the source ring's current version to the next ring (see
// promoteOnce), going around on a failed hop when the app's policy allows.
func (p *Promoter) Promote(ctx context.Context, app, fromRing string) (Result, error) {
	res, err := p.promoteOnce(ctx, app, fromRing)
	return p.goAround(ctx, app, res, err)
}

// goAround retries a failed result while the policy and the remedies allow.
func (p *Promoter) goAround(ctx context.Context, app string, res Result, err error) (Result, error) {
	pol := p.GoAroundPolicy(app)
	if err != nil || res.Success || !pol.Enabled() {
		return res, err
	}
	rep := reporterFrom(ctx)
	first := res
	for n := 1; n <= pol.MaxAttempts; n++ {
		plan := p.planGoAround(ctx, app, res, n, pol)
		title := fmt.Sprintf("Go-around %d of %d", n, pol.MaxAttempts)
		rep.StartStep("go-around", title)
		rep.Log(fmt.Sprintf("failed: %s", truncate(res.Message, 300)))
		rep.Log(fmt.Sprintf("remedy (%s): %s, %s", plan.By, plan.Remedy, plan.Reason))
		p.audit(ctx, store.AuditEvent{
			App: app, Ring: res.Ring, Category: store.AuditOperation, Action: "go_around." + string(plan.Remedy),
			Version: res.Version, Detail: auditDetail(map[string]string{
				"attempt": fmt.Sprintf("%d/%d", n, pol.MaxAttempts), "by": plan.By, "reason": plan.Reason,
			}),
		})
		if plan.Remedy == RemedyStop {
			rep.FinishStep(StepSkipped, "stopped: "+plan.Reason)
			res.Message += fmt.Sprintf(" (go-around stopped after %d attempt%s: %s)", n, plural(n), plan.Reason)
			p.autoFix(ctx, app, res, pol)
			return res, nil
		}
		rep.Log(fmt.Sprintf("waiting %s before going around", plan.Wait.Round(time.Second)))
		select {
		case <-ctx.Done():
			rep.FinishStep(StepFailed, "cancelled while waiting")
			return res, nil
		case <-time.After(plan.Wait):
		}
		// Close this step before the attempt: the reporter appends logs and
		// outcomes to the newest step, and the attempt starts steps of its own.
		rep.FinishStep(StepSuccess, fmt.Sprintf("going around (%s)", plan.Remedy))
		actx := ctx
		if plan.Remedy == RemedyPatient {
			actx = withHealthPatience(ctx, 2)
		}
		var next Result
		if res.Action == store.ActionSeed {
			next, err = p.seedOnce(actx, app, res.Ring, res.Version)
		} else {
			next, err = p.promoteOnce(actx, app, res.FromRing)
		}
		if err != nil {
			// A precondition now fails (a gate closed, the source moved on):
			// going around cannot help, and the error explains why.
			rep.StartStep("go-around", fmt.Sprintf("Go-around %d stopped", n))
			rep.FinishStep(StepFailed, err.Error())
			return res, err
		}
		if next.Success {
			rep.StartStep("go-around", fmt.Sprintf("Landed on go-around %d", n))
			rep.FinishStep(StepSuccess, truncate(next.Message, 200))
			next.Message += fmt.Sprintf(" (after %d go-around%s)", n, plural(n))
			return next, nil
		}
		res = next
	}
	rep.StartStep("go-around", fmt.Sprintf("All %d go-around%s failed", pol.MaxAttempts, plural(pol.MaxAttempts)))
	rep.FinishStep(StepFailed, truncate(res.Message, 200))
	res.Message += fmt.Sprintf(" (all %d go-around%s failed; first failure: %s)",
		pol.MaxAttempts, plural(pol.MaxAttempts), truncate(first.Message, 160))
	p.autoFix(ctx, app, res, pol)
	return res, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// planGoAround picks the remedy before go-around n: the known-issue rules
// first, then the AI crew within what the rules allow.
func (p *Promoter) planGoAround(ctx context.Context, app string, res Result, n int, pol config.GoAround) GoAroundPlan {
	plan := goAroundRule(res.Message)
	plan.By = "rules"
	switch plan.Remedy {
	case RemedyWait:
		plan.Wait = pol.Clamp(2 * pol.Wait(n))
	default:
		plan.Wait = pol.Wait(n)
	}
	if bl := p.knownBlocker(ctx, app, p.recordedFailure(ctx, app, res)); bl != nil {
		plan.Reason += fmt.Sprintf("; known issue, seen %d times", bl.Count)
		if bl.Fix != nil && bl.Fix.Status == "done" && bl.Fix.Fix != "" {
			reporterFrom(ctx).Log("known fix from the fixer agent: " + truncate(bl.Fix.Fix, 300))
		}
	}
	if plan.Hard || !pol.AI {
		return plan
	}
	if ai, ok := p.aiGoAround(ctx, app, res, n, pol, plan); ok {
		return ai
	}
	return plan
}

// goAroundRule matches the failure against known issues. Hard stops are
// failures another try cannot fix.
func goAroundRule(msg string) GoAroundPlan {
	m := strings.ToLower(msg)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(m, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("manifest unknown", "no such image", "invalid reference") ||
		(has("not found", "does not exist") && !has("health", "status")):
		return GoAroundPlan{Remedy: RemedyStop, Hard: true, Reason: "the version or image does not exist, so another try cannot land it"}
	case has("unauthorized", "forbidden", "permission denied", "bad credentials", "401", "403", "access denied"):
		return GoAroundPlan{Remedy: RemedyStop, Hard: true, Reason: "credentials or permissions are refused; a person has to fix access first"}
	}
	switch blockerCategory(msg) {
	case "security", "policy", "ai-checkpoint", "error-budget":
		return GoAroundPlan{Remedy: RemedyStop, Hard: true, Reason: "a gate or policy blocked it, not the deploy itself"}
	}
	switch {
	case has("rate limit", "too many requests", "429", "temporarily", "unavailable", "503", "502", "504", "timeout", "deadline", "timed out", "connection reset", "eof"):
		return GoAroundPlan{Remedy: RemedyWait, Reason: "looks transient (rate limit, timeout or a busy service): wait longer, then try again"}
	case has("health", "unhealthy", "connection refused", "status", "running ", "version"):
		return GoAroundPlan{Remedy: RemedyPatient, Reason: "the deploy may still be starting: try again with more health-check patience"}
	default:
		return GoAroundPlan{Remedy: RemedyRetry, Reason: "no known cause matched: try again after the normal backoff"}
	}
}

// knownBlocker returns the learned blocker this failure matches, if any.
func (p *Promoter) knownBlocker(ctx context.Context, app, msg string) *Blocker {
	id := blockerID(msg)
	bls, err := p.Blockers(ctx, app)
	if err != nil {
		return nil
	}
	for i := range bls {
		if bls[i].ID == id {
			return &bls[i]
		}
	}
	return nil
}

// recordedFailure returns the history message of the failure res reports:
// learned blockers group on what history recorded, which for a promotion
// differs from the result message (e.g. "health check failed after retries"
// vs "promote of X failed health check; rolled back to Y").
func (p *Promoter) recordedFailure(ctx context.Context, app string, res Result) string {
	hist, err := p.History(ctx, app)
	if err != nil {
		return res.Message
	}
	for _, h := range hist { // newest first
		if h.Ring == res.Ring && h.Result == store.ResultFailure && (res.Version == "" || h.ToVersion == res.Version) {
			return h.Message
		}
	}
	return res.Message
}

// blockerID is the learned-blocker ID a failure message groups under (the
// same hash Blockers uses).
func blockerID(msg string) string {
	sum := sha1.Sum([]byte(blockerSignature(msg)))
	return hex.EncodeToString(sum[:])[:12]
}

const goAroundSystem = `You are %s, the release engineer on Ring Promoter's AI crew. A deploy just failed and Ring Promoter is about to go around (try again).
Pick ONE remedy from this fixed menu, nothing else:
- "retry": try again after the normal backoff.
- "wait": the cause looks transient (rate limit, busy registry or cluster); wait longer first. Give wait_seconds.
- "patient": the deploy probably landed but was slow to become healthy; try again with twice the health-check patience.
- "stop": another try cannot fix it (code bug, missing image, bad config, crash loop); stop going around.
Use the app's learned blockers: if this failure is a known issue that keeps recurring without a fix, prefer "stop".
Reply as JSON only: {"remedy":"retry|wait|patient|stop","wait_seconds":0,"reason":"one short sentence"}`

// aiGoAround asks the crew for the remedy. ok is false when there is no crew,
// the call fails or the answer is unusable: the rule plan then stands.
func (p *Promoter) aiGoAround(ctx context.Context, app string, res Result, n int, pol config.GoAround, rule GoAroundPlan) (GoAroundPlan, bool) {
	a, ok := p.fixer()
	if !ok || a.Provider == nil {
		return GoAroundPlan{}, false
	}
	var b strings.Builder
	fmt.Fprintf(&b, "app: %s\naction: %s\nring: %s\nversion: %s\n", app, res.Action, res.Ring, res.Version)
	if res.FromRing != "" {
		fmt.Fprintf(&b, "from ring: %s\n", res.FromRing)
	}
	fmt.Fprintf(&b, "go-around %d of %d\nfailure: %s\nrolled back: %t\n", n, pol.MaxAttempts, truncate(res.Message, 600), res.RolledBack)
	fmt.Fprintf(&b, "built-in rule suggests: %s (%s)\n", rule.Remedy, rule.Reason)
	if bls, err := p.Blockers(ctx, app); err == nil && len(bls) > 0 {
		b.WriteString("learned blockers (most frequent first):\n")
		for i, bl := range bls {
			if i == 5 {
				break
			}
			fmt.Fprintf(&b, "- [%s] seen %d times, resolved=%t: %s\n", bl.Category, bl.Count, bl.Resolved, truncate(bl.Example, 200))
			if bl.Fix != nil && bl.Fix.Fix != "" {
				fmt.Fprintf(&b, "  known fix: %s\n", truncate(bl.Fix.Fix, 200))
			}
		}
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	out, err := a.Provider.Complete(cctx, llm.Request{
		System:      fmt.Sprintf(goAroundSystem, a.Name),
		Messages:    []llm.Message{{Role: "user", Content: redactPrompt(b.String(), a.ShareFull)}},
		Format:      json.RawMessage(`"json"`),
		Temperature: 0.1,
		MaxTokens:   400,
	})
	if err != nil {
		reporterFrom(ctx).Log("AI crew unavailable, using the built-in rules: " + truncate(err.Error(), 160))
		return GoAroundPlan{}, false
	}
	var raw struct {
		Remedy      string  `json:"remedy"`
		WaitSeconds float64 `json:"wait_seconds"`
		Reason      string  `json:"reason"`
	}
	if llm.Decode(out.Text, &raw) != nil {
		return GoAroundPlan{}, false
	}
	plan := GoAroundPlan{Remedy: Remedy(strings.ToLower(strings.TrimSpace(raw.Remedy))), Reason: truncate(strings.TrimSpace(raw.Reason), 240), By: a.Name}
	switch plan.Remedy {
	case RemedyRetry, RemedyPatient:
		plan.Wait = pol.Wait(n)
	case RemedyWait:
		plan.Wait = pol.Clamp(time.Duration(raw.WaitSeconds * float64(time.Second)))
		if plan.Wait < pol.Wait(n) {
			plan.Wait = pol.Wait(n)
		}
	case RemedyStop:
	default:
		return GoAroundPlan{}, false
	}
	if plan.Reason == "" {
		plan.Reason = "no reason given"
	}
	return plan, true
}

// autoFix asks the fixer agent for a permanent fix of the failure that ended
// the go-arounds. It runs detached (RequestFix returns at once).
func (p *Promoter) autoFix(ctx context.Context, app string, res Result, pol config.GoAround) {
	if !pol.AutoFix {
		return
	}
	if _, ok := p.fixer(); !ok {
		return
	}
	bl := p.knownBlocker(ctx, app, p.recordedFailure(ctx, app, res))
	if bl == nil {
		return
	}
	if bl.Fix != nil && (bl.Fix.Status == "running" || bl.Fix.Status == "done") {
		reporterFrom(ctx).Log("the fixer agent already has a fix for this blocker: see the AI crew tab")
		return
	}
	if _, err := p.RequestFix(context.WithoutCancel(ctx), app, bl.ID); err == nil {
		reporterFrom(ctx).Log("asked the fixer agent for a permanent fix: see the AI crew tab")
	}
}
