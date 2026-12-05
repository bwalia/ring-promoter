// Package observe is Ring Promoter's built-in observability: a background
// prober that checks every configured ring's health URL on an interval — not
// only during a deploy — and keeps a bounded in-memory series per ring. From
// the series it derives uptime, latency against the ring's own normal
// baseline (so a spike stands out), and the error budget an SLO allows.
//
// A number on its own says little; it matters relative to what is normal for
// that ring. The baseline here is the ring's own recent history.
package observe

import (
	"context"
	"math"
	"slices"
	"sort"
	"sync"
	"time"
)

// Sample is one probe of one ring.
type Sample struct {
	At        time.Time `json:"at"`
	Up        bool      `json:"up"`
	LatencyMs int64     `json:"latency_ms"`
	Error     string    `json:"error,omitempty"`
}

// Target is one ring to watch.
type Target struct {
	App  string
	Ring string
	// Probe runs one check and returns its latency and error (nil = up).
	Probe func(ctx context.Context) (time.Duration, error)
}

// Store keeps a fixed-size series of samples per (app, ring).
type Store struct {
	mu     sync.RWMutex
	keep   int
	series map[string][]Sample
}

// NewStore returns a store keeping at most keep samples per ring.
func NewStore(keep int) *Store {
	if keep <= 0 {
		keep = 2880
	}
	return &Store{keep: keep, series: map[string][]Sample{}}
}

func key(app, ring string) string { return app + "\x00" + ring }

// Add appends a sample, evicting the oldest beyond the retention.
func (s *Store) Add(app, ring string, smp Sample) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key(app, ring)
	ser := append(s.series[k], smp)
	if over := len(ser) - s.keep; over > 0 {
		ser = slices.Clone(ser[over:])
	}
	s.series[k] = ser
}

// Series returns a copy of a ring's samples, oldest first.
func (s *Store) Series(app, ring string) []Sample {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.series[key(app, ring)])
}

// Watcher probes targets on an interval and records samples into a Store.
type Watcher struct {
	Store    *Store
	Interval time.Duration
	Targets  func() []Target
	// OnSample, when set, is called after each sample is stored (metrics).
	OnSample func(app, ring string, smp Sample)
	now      func() time.Time
}

// Run probes every target immediately and then each Interval until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	if w.now == nil {
		w.now = time.Now
	}
	interval := w.Interval
	if interval <= 0 {
		interval = 30 * time.Second
	}
	w.round(ctx, interval)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.round(ctx, interval)
		}
	}
}

// round probes all targets concurrently, each bounded by the interval.
func (w *Watcher) round(ctx context.Context, interval time.Duration) {
	if w.now == nil {
		w.now = time.Now
	}
	var wg sync.WaitGroup
	for _, t := range w.Targets() {
		wg.Add(1)
		go func(t Target) {
			defer wg.Done()
			pctx, cancel := context.WithTimeout(ctx, min(interval, 10*time.Second))
			defer cancel()
			at := w.now()
			lat, err := t.Probe(pctx)
			if ctx.Err() != nil {
				return // shutting down: not an outage
			}
			smp := Sample{At: at, Up: err == nil, LatencyMs: lat.Milliseconds()}
			if err != nil {
				smp.Error = err.Error()
				if len(smp.Error) > 200 {
					smp.Error = smp.Error[:200]
				}
			}
			w.Store.Add(t.App, t.Ring, smp)
			if w.OnSample != nil {
				w.OnSample(t.App, t.Ring, smp)
			}
		}(t)
	}
	wg.Wait()
}

// Stats summarises a series.
type Stats struct {
	Samples int `json:"samples"`
	// Since is the first sample's time (zero when empty).
	Since time.Time `json:"since,omitempty"`
	// Uptime is the share of up samples, 0..100 (-1 when empty).
	Uptime float64 `json:"uptime"`
	// Up reports the latest sample's state.
	Up        bool   `json:"up"`
	LastError string `json:"last_error,omitempty"`
	P50Ms     int64  `json:"p50_ms"`
	P95Ms     int64  `json:"p95_ms"`
	LastMs    int64  `json:"last_ms"`
	// BaselineMs / StddevMs describe "normal": latency over the series except
	// the most recent window. Spike is true when the recent latency sits more
	// than 3σ (and 50ms) above it.
	BaselineMs float64 `json:"baseline_ms"`
	StddevMs   float64 `json:"stddev_ms"`
	RecentMs   float64 `json:"recent_ms"`
	Spike      bool    `json:"spike"`
	// Incidents counts transitions from up to down.
	Incidents int `json:"incidents"`
}

// recentN is how many of the newest samples form the "recent" window.
const recentN = 5

// Summarise computes Stats for a series.
func Summarise(ser []Sample) Stats {
	st := Stats{Samples: len(ser), Uptime: -1}
	if len(ser) == 0 {
		return st
	}
	st.Since = ser[0].At
	last := ser[len(ser)-1]
	st.Up, st.LastMs = last.Up, last.LatencyMs
	if !last.Up {
		st.LastError = last.Error
	}
	up := 0
	lats := make([]int64, 0, len(ser))
	prevUp := true
	for _, s := range ser {
		if s.Up {
			up++
			lats = append(lats, s.LatencyMs)
		} else if prevUp {
			st.Incidents++
		}
		prevUp = s.Up
	}
	st.Uptime = 100 * float64(up) / float64(len(ser))
	if len(lats) > 0 {
		sorted := slices.Clone(lats)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		st.P50Ms = sorted[(len(sorted)-1)*50/100]
		st.P95Ms = sorted[(len(sorted)-1)*95/100]
	}
	// Baseline: every up sample but the recent window.
	if len(lats) > recentN*2 {
		base, recent := lats[:len(lats)-recentN], lats[len(lats)-recentN:]
		st.BaselineMs, st.StddevMs = meanStd(base)
		st.RecentMs, _ = meanStd(recent)
		st.Spike = st.RecentMs > st.BaselineMs+math.Max(3*st.StddevMs, 50)
	} else if len(lats) > 0 {
		st.BaselineMs, st.StddevMs = meanStd(lats)
		st.RecentMs = st.BaselineMs
	}
	return st
}

func meanStd(v []int64) (mean, std float64) {
	if len(v) == 0 {
		return 0, 0
	}
	for _, x := range v {
		mean += float64(x)
	}
	mean /= float64(len(v))
	for _, x := range v {
		d := float64(x) - mean
		std += d * d
	}
	return mean, math.Sqrt(std / float64(len(v)))
}

// Budget is an SLO error budget evaluated over the observed samples.
type Budget struct {
	Target float64 `json:"target"`
	// WindowSeconds is the SLO's rolling window.
	WindowSeconds int64 `json:"window_seconds"`
	// AllowedSeconds is how much bad time the window allows: (1 - target) × window.
	AllowedSeconds float64 `json:"allowed_seconds"`
	// ConsumedSeconds is the bad time observed inside the window.
	ConsumedSeconds float64 `json:"consumed_seconds"`
	// RemainingRatio is 1 - consumed/allowed, clamped to [-1, 1]; ≤ 0 means
	// exhausted.
	RemainingRatio float64 `json:"remaining_ratio"`
	// Availability is the observed good share, 0..100 (-1 with no samples).
	Availability float64 `json:"availability"`
	// BurnRate is how fast the budget burns relative to the sustainable rate
	// (1 = exactly spends the budget by the window's end).
	BurnRate float64 `json:"burn_rate"`
	// CoverageSeconds is how much of the window the samples cover (the prober
	// keeps samples in memory, so after a restart coverage starts at zero).
	CoverageSeconds float64 `json:"coverage_seconds"`
	Exhausted       bool    `json:"exhausted"`
	// Status is "healthy" (>50% left), "warning" (>0) or "exhausted".
	Status string `json:"status"`
}

// ComputeBudget evaluates an SLO over samples taken every interval. A sample
// counts as bad when it is down, or slower than latencyMs (when > 0). Each
// sample stands for one interval of time.
func ComputeBudget(ser []Sample, target float64, window, interval time.Duration, latencyMs int, now time.Time) Budget {
	b := Budget{Target: target, WindowSeconds: int64(window.Seconds()), Availability: -1}
	b.AllowedSeconds = (1 - target/100) * window.Seconds()
	cutoff := now.Add(-window)
	good, total := 0, 0
	for _, s := range ser {
		if s.At.Before(cutoff) {
			continue
		}
		total++
		bad := !s.Up || (latencyMs > 0 && s.LatencyMs > int64(latencyMs))
		if bad {
			b.ConsumedSeconds += interval.Seconds()
		} else {
			good++
		}
	}
	b.CoverageSeconds = float64(total) * interval.Seconds()
	if total > 0 {
		b.Availability = 100 * float64(good) / float64(total)
	}
	if b.AllowedSeconds > 0 {
		b.RemainingRatio = math.Max(-1, math.Min(1, 1-b.ConsumedSeconds/b.AllowedSeconds))
		if b.CoverageSeconds > 0 {
			badShare := b.ConsumedSeconds / b.CoverageSeconds
			b.BurnRate = badShare / (1 - target/100)
		}
	}
	b.Exhausted = b.RemainingRatio <= 0 && b.ConsumedSeconds > 0
	switch {
	case b.Exhausted:
		b.Status = "exhausted"
	case b.RemainingRatio > 0.5:
		b.Status = "healthy"
	default:
		b.Status = "warning"
	}
	return b
}

// Downsample reduces a series to at most n points for a sparkline, keeping
// any down sample in its bucket visible (a bucket is down if any sample was).
func Downsample(ser []Sample, n int) []Sample {
	if n <= 0 || len(ser) <= n {
		return slices.Clone(ser)
	}
	out := make([]Sample, 0, n)
	step := float64(len(ser)) / float64(n)
	for i := 0; i < n; i++ {
		lo, hi := int(float64(i)*step), int(float64(i+1)*step)
		if hi > len(ser) {
			hi = len(ser)
		}
		b := Sample{At: ser[lo].At, Up: true}
		var sum int64
		cnt := 0
		for _, s := range ser[lo:hi] {
			if !s.Up {
				b.Up = false
				b.Error = s.Error
			} else {
				sum += s.LatencyMs
				cnt++
			}
		}
		if cnt > 0 {
			b.LatencyMs = sum / int64(cnt)
		}
		out = append(out, b)
	}
	return out
}
