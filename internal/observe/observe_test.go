package observe

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

func series(start time.Time, step time.Duration, ups []bool, lat int64) []Sample {
	out := make([]Sample, len(ups))
	for i, u := range ups {
		out[i] = Sample{At: start.Add(time.Duration(i) * step), Up: u, LatencyMs: lat}
	}
	return out
}

func TestStoreRetention(t *testing.T) {
	s := NewStore(3)
	for i := 0; i < 5; i++ {
		s.Add("a", "prod", Sample{LatencyMs: int64(i)})
	}
	got := s.Series("a", "prod")
	if len(got) != 3 || got[0].LatencyMs != 2 || got[2].LatencyMs != 4 {
		t.Fatalf("retention kept %+v", got)
	}
}

// 99.9% over 30 days allows ~43 minutes; 50 bad 1-minute samples exhaust it.
func TestComputeBudget(t *testing.T) {
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	window := 30 * 24 * time.Hour
	ups := make([]bool, 1000)
	for i := range ups {
		ups[i] = i >= 50
	}
	ser := series(now.Add(-1000*time.Minute), time.Minute, ups, 10)
	b := ComputeBudget(ser, 99.9, window, time.Minute, 0, now)
	if math.Abs(b.AllowedSeconds-2592) > 1 {
		t.Fatalf("allowed = %v, want ~2592s (43.2m)", b.AllowedSeconds)
	}
	if b.ConsumedSeconds != 3000 || !b.Exhausted || b.Status != "exhausted" {
		t.Fatalf("budget %+v, want 3000s consumed and exhausted", b)
	}
	if b.Availability != 95 {
		t.Fatalf("availability = %v, want 95", b.Availability)
	}

	healthy := ComputeBudget(series(now.Add(-time.Hour), time.Minute, make([]bool, 0), 0), 99.9, window, time.Minute, 0, now)
	if healthy.Exhausted || healthy.Status != "healthy" || healthy.Availability != -1 {
		t.Fatalf("empty series budget %+v", healthy)
	}
}

// Slow samples count as bad when the SLO sets a latency threshold; samples
// outside the window are ignored.
func TestComputeBudgetLatencyAndWindow(t *testing.T) {
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	ser := []Sample{
		{At: now.Add(-2 * time.Hour), Up: false},
		{At: now.Add(-time.Minute), Up: true, LatencyMs: 900},
		{At: now, Up: true, LatencyMs: 100},
	}
	b := ComputeBudget(ser, 99, time.Hour, time.Minute, 500, now)
	if b.ConsumedSeconds != 60 || b.CoverageSeconds != 120 {
		t.Fatalf("budget %+v, want 60s consumed over 120s coverage", b)
	}
}

func TestSummariseSpikeAndIncidents(t *testing.T) {
	var ser []Sample
	for i := 0; i < 40; i++ {
		ser = append(ser, Sample{Up: true, LatencyMs: 100 + int64(i%3)})
	}
	ser = append(ser, Sample{Up: false}, Sample{Up: true, LatencyMs: 100})
	st := Summarise(ser)
	if st.Spike || st.Incidents != 1 {
		t.Fatalf("calm series: %+v", st)
	}
	for i := 0; i < 5; i++ {
		ser = append(ser, Sample{Up: true, LatencyMs: 900})
	}
	st = Summarise(ser)
	if !st.Spike {
		t.Fatalf("want spike, got %+v", st)
	}
	if st.Uptime <= 97 || st.Uptime >= 98.5 {
		t.Fatalf("uptime = %v", st.Uptime)
	}
}

func TestDownsampleKeepsDowns(t *testing.T) {
	ser := make([]Sample, 100)
	for i := range ser {
		ser[i] = Sample{Up: i != 57, LatencyMs: 10}
	}
	ds := Downsample(ser, 10)
	if len(ds) != 10 || ds[5].Up {
		t.Fatalf("downsample lost the outage: %+v", ds[5])
	}
}

func TestWatcherRecords(t *testing.T) {
	st := NewStore(10)
	ctx, cancel := context.WithCancel(context.Background())
	var got atomic.Int32 // OnSample runs on each probe's goroutine
	w := &Watcher{Store: st, Interval: time.Hour, Targets: func() []Target {
		return []Target{
			{App: "a", Ring: "int", Probe: func(context.Context) (time.Duration, error) { return 5 * time.Millisecond, nil }},
			{App: "a", Ring: "prod", Probe: func(context.Context) (time.Duration, error) { return 0, errors.New("503") }},
		}
	}, OnSample: func(string, string, Sample) { got.Add(1) }}
	w.round(ctx, time.Hour)
	cancel()
	if got.Load() != 2 {
		t.Fatalf("OnSample called %d times", got.Load())
	}
	if s := st.Series("a", "prod"); len(s) != 1 || s[0].Up || s[0].Error != "503" {
		t.Fatalf("prod series %+v", s)
	}
	if s := st.Series("a", "int"); len(s) != 1 || !s[0].Up || s[0].LatencyMs != 5 {
		t.Fatalf("int series %+v", s)
	}
}
