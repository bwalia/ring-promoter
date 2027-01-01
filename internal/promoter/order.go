package promoter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// PromotionOrder is a plan for promoting several apps in sequence: each stage
// runs only once every app in the stage before it has deployed healthily.
// Apps within a stage promote in parallel.
type PromotionOrder struct {
	Stages [][]string `json:"stages"`
	// Source says who produced the order: "topology" (dependency edges) or
	// "ai" (the model, checked against the same edges).
	Source string `json:"source"`
	// Summary is a one-line explanation of the order.
	Summary string `json:"summary,omitempty"`
	// Reasons explains, per app, why it sits where it does.
	Reasons map[string]string `json:"reasons,omitempty"`
}

// ErrBadOrder is returned when a proposed order is not a valid arrangement of
// the requested apps (missing/extra/duplicate apps, or a dependency that
// would promote after the app that needs it).
var ErrBadOrder = errors.New("invalid promotion order")

// groupEdges returns the effective dependency edges among apps only:
// deps[a] lists the apps a depends on, which must promote before it.
func (p *Promoter) groupEdges(ctx context.Context, apps []string) (map[string][]string, error) {
	view, err := p.Topology(ctx)
	if err != nil {
		return nil, err
	}
	in := make(map[string]bool, len(apps))
	for _, a := range apps {
		in[a] = true
	}
	deps := make(map[string][]string)
	for _, e := range view.Edges {
		if in[e.From] && in[e.To] && e.From != e.To {
			deps[e.From] = append(deps[e.From], e.To)
		}
	}
	return deps, nil
}

// TopologyOrder layers apps by their dependency edges: an app lands in the
// first stage after every app it depends on. Apps caught in a dependency
// cycle go together in a final stage (their order can't be derived). Input
// order breaks ties, so a group's own order is kept where edges are silent.
func (p *Promoter) TopologyOrder(ctx context.Context, apps []string) (PromotionOrder, error) {
	deps, err := p.groupEdges(ctx, apps)
	if err != nil {
		return PromotionOrder{}, err
	}
	level := make(map[string]int, len(apps))
	placed := make(map[string]bool, len(apps))
	reasons := map[string]string{}
	remaining := append([]string(nil), apps...)
	var stages [][]string
	for len(remaining) > 0 {
		var stage, rest []string
		for _, a := range remaining {
			ready := true
			for _, d := range deps[a] {
				if !placed[d] {
					ready = false
					break
				}
			}
			if ready {
				stage = append(stage, a)
			} else {
				rest = append(rest, a)
			}
		}
		if len(stage) == 0 { // cycle: nothing is ready
			for _, a := range rest {
				reasons[a] = "in a dependency cycle, so its order can't be worked out"
			}
			stages = append(stages, rest)
			break
		}
		for _, a := range stage {
			placed[a] = true
			level[a] = len(stages)
			if ds := deps[a]; len(ds) > 0 {
				sorted := append([]string(nil), ds...)
				sort.Strings(sorted)
				reasons[a] = "after " + strings.Join(sorted, ", ") + " (depends on)"
			}
		}
		stages = append(stages, stage)
		remaining = rest
	}
	summary := "No dependencies between these apps — they promote together."
	if len(stages) > 1 {
		summary = fmt.Sprintf("%d steps from the dependency map: each app goes after what it depends on.", len(stages))
	}
	return PromotionOrder{Stages: stages, Source: "topology", Summary: summary, Reasons: reasons}, nil
}

// CheckOrder verifies stages is a valid order for exactly apps: every app
// once, no empty stage, and no app placed at or before a dependency.
func (p *Promoter) CheckOrder(ctx context.Context, apps []string, stages [][]string) error {
	want := make(map[string]bool, len(apps))
	for _, a := range apps {
		want[a] = true
	}
	at := make(map[string]int, len(apps))
	for i, st := range stages {
		if len(st) == 0 {
			return fmt.Errorf("%w: step %d is empty", ErrBadOrder, i+1)
		}
		for _, a := range st {
			if !want[a] {
				return fmt.Errorf("%w: %q is not in this batch", ErrBadOrder, a)
			}
			if _, dup := at[a]; dup {
				return fmt.Errorf("%w: %q appears twice", ErrBadOrder, a)
			}
			at[a] = i
		}
	}
	for _, a := range apps {
		if _, ok := at[a]; !ok {
			return fmt.Errorf("%w: %q is missing", ErrBadOrder, a)
		}
	}
	deps, err := p.groupEdges(ctx, apps)
	if err != nil {
		return err
	}
	for a, ds := range deps {
		for _, d := range ds {
			if at[d] >= at[a] {
				return fmt.Errorf("%w: %q depends on %q, so %q must go in an earlier step", ErrBadOrder, a, d, d)
			}
		}
	}
	return nil
}

// OrderReport describes the batch for the model: each app's name, title,
// how it deploys into the target ring, and its dependency edges within the
// batch, plus the dependency-derived order as a starting point.
func (p *Promoter) OrderReport(ctx context.Context, apps []string, toRing string, base PromotionOrder) (string, error) {
	deps, err := p.groupEdges(ctx, apps)
	if err != nil {
		return "", err
	}
	type appInfo struct {
		Name       string   `json:"name"`
		Title      string   `json:"title,omitempty"`
		Deployer   string   `json:"deployer,omitempty"`
		RunsAsJob  bool     `json:"runs_as_job,omitempty"`
		Image      string   `json:"image,omitempty"`
		Deployment string   `json:"deployment,omitempty"`
		DependsOn  []string `json:"depends_on,omitempty"`
	}
	infos := make([]appInfo, 0, len(apps))
	for _, a := range apps {
		ac, ok := p.cfg.App(a)
		if !ok {
			return "", fmt.Errorf("%w: %q", ErrUnknownApp, a)
		}
		info := appInfo{Name: a, Title: ac.DisplayName, Deployer: ac.Deployer, RunsAsJob: ac.K8sJob != nil, DependsOn: deps[a]}
		if rc, ok := ac.Rings[toRing]; ok {
			info.Image, info.Deployment = rc.Image, rc.Deployment
		}
		infos = append(infos, info)
	}
	b, err := json.Marshal(map[string]any{
		"target_ring":     toRing,
		"apps":            infos,
		"dependency_plan": base.Stages,
	})
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ParseOrder reads the model's JSON answer into an order. The caller must
// still CheckOrder it: the model's word is never trusted on its own.
func ParseOrder(raw string) (PromotionOrder, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "```json")
	raw = strings.TrimPrefix(raw, "```")
	raw = strings.TrimSuffix(raw, "```")
	var out struct {
		Summary string `json:"summary"`
		Stages  []struct {
			Apps   []string `json:"apps"`
			Reason string   `json:"reason"`
		} `json:"stages"`
		Reasons map[string]string `json:"reasons"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &out); err != nil {
		return PromotionOrder{}, fmt.Errorf("%w: model answer is not the expected JSON: %v", ErrBadOrder, err)
	}
	order := PromotionOrder{Source: "ai", Summary: out.Summary, Reasons: map[string]string{}}
	for _, st := range out.Stages {
		order.Stages = append(order.Stages, st.Apps)
		for _, a := range st.Apps {
			if r := out.Reasons[a]; r != "" {
				order.Reasons[a] = r
			} else if st.Reason != "" {
				order.Reasons[a] = st.Reason
			}
		}
	}
	return order, nil
}

// RepairOrder fixes the model's most common slip — leaving an app out, or
// naming one the batch doesn't contain — by dropping unknown/duplicate names
// and putting omitted apps in a final step. The result must still pass
// CheckOrder (an omitted app that others depend on will not).
func RepairOrder(o PromotionOrder, apps []string) PromotionOrder {
	want := make(map[string]bool, len(apps))
	for _, a := range apps {
		want[a] = true
	}
	seen := map[string]bool{}
	var stages [][]string
	for _, st := range o.Stages {
		var keep []string
		for _, a := range st {
			if want[a] && !seen[a] {
				seen[a] = true
				keep = append(keep, a)
			}
		}
		if len(keep) > 0 {
			stages = append(stages, keep)
		}
	}
	var missing []string
	for _, a := range apps {
		if !seen[a] {
			missing = append(missing, a)
		}
	}
	if len(missing) > 0 {
		stages = append(stages, missing)
		if o.Reasons == nil {
			o.Reasons = map[string]string{}
		}
		for _, a := range missing {
			o.Reasons[a] = "placed last: the AI left it out"
		}
	}
	o.Stages = stages
	return o
}
