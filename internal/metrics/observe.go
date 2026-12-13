package metrics

import "github.com/prometheus/client_golang/prometheus"

// Ring observability metrics from the built-in prober (internal/observe).
// Labels are bounded: application and ring come from config.
var (
	ringUp = factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "ring",
			Name:      "up",
			Help:      "1 when the ring's health URL answered healthy on the latest probe, else 0.",
		},
		[]string{"application", "ring"},
	)
	ringProbeLatency = factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "ring",
			Name:      "probe_latency_seconds",
			Help:      "Latency of the latest health probe of the ring.",
		},
		[]string{"application", "ring"},
	)
	ringProbes = factory.NewCounterVec(
		prometheus.CounterOpts{
			Namespace: namespace,
			Subsystem: "ring",
			Name:      "probes_total",
			Help:      "Health probes of the ring by result (up|down).",
		},
		[]string{"application", "ring", "result"},
	)
	errorBudgetRemaining = factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "slo",
			Name:      "error_budget_remaining_ratio",
			Help:      "Share of the SLO error budget left in the window (≤ 0 = exhausted).",
		},
		[]string{"application", "ring"},
	)
)

var (
	missionValue = factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "mission",
			Name:      "value",
			Help:      "Latest measured value of a mission's metric.",
		},
		[]string{"application", "mission"},
	)
	missionMet = factory.NewGaugeVec(
		prometheus.GaugeOpts{
			Namespace: namespace,
			Subsystem: "mission",
			Name:      "met",
			Help:      "1 when the mission meets its target, 0.5 at risk, 0 missed (absent: no data).",
		},
		[]string{"application", "mission"},
	)
)

// SetMission publishes a mission's latest measurement. With no value the
// series are removed rather than reporting a misleading zero.
func SetMission(app, mission string, value *float64, status string) {
	if value == nil {
		missionValue.DeleteLabelValues(app, mission)
		missionMet.DeleteLabelValues(app, mission)
		return
	}
	missionValue.WithLabelValues(app, mission).Set(*value)
	met := 0.0
	switch status {
	case "met":
		met = 1
	case "at_risk":
		met = 0.5
	}
	missionMet.WithLabelValues(app, mission).Set(met)
}

// ObserveProbe records one prober sample.
func ObserveProbe(app, ring string, up bool, latencySeconds float64) {
	v, res := 0.0, "down"
	if up {
		v, res = 1, "up"
	}
	ringUp.WithLabelValues(app, ring).Set(v)
	ringProbeLatency.WithLabelValues(app, ring).Set(latencySeconds)
	ringProbes.WithLabelValues(app, ring, res).Inc()
}

// SetErrorBudget publishes a ring's remaining error budget ratio.
func SetErrorBudget(app, ring string, remaining float64) {
	errorBudgetRemaining.WithLabelValues(app, ring).Set(remaining)
}
