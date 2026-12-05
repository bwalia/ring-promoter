package api

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// handleDevOps reports one app's seven DevOps levels with their evidence and
// checkpoints (the conveyor in the console).
func (s *Server) handleDevOps(w http.ResponseWriter, r *http.Request) {
	v, err := s.prom.DevOps(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleDevOpsFleet reports the seven levels for every app.
func (s *Server) handleDevOpsFleet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"apps": s.prom.DevOpsFleet(r.Context())})
}

// handleObservability reports per-ring uptime, latency baseline and the SLO
// error budget from the built-in prober.
func (s *Server) handleObservability(w http.ResponseWriter, r *http.Request) {
	v, err := s.prom.Observability(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleCopilot reports the app's AI crew: flight mode, agents, learned
// blockers, delivery (DORA) metrics and recent crew reviews.
func (s *Server) handleCopilot(w http.ResponseWriter, r *http.Request) {
	v, err := s.prom.Copilot(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleFlightMode switches pilot / copilot / autopilot at runtime. Engaging
// autopilot lets the AI crew move versions on its own, so it needs the
// production password when one is configured.
func (s *Server) handleFlightMode(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode     string `json:"mode"`
		Password string `json:"password,omitempty"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Mode == "autopilot" && !s.checkProdPassword(w, body.Password) {
		return
	}
	app := r.PathValue("app")
	if err := s.prom.SetFlightMode(r.Context(), app, body.Mode); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	mode, src := s.prom.FlightMode(app)
	writeJSON(w, http.StatusOK, map[string]string{"mode": mode, "mode_source": src})
}

// handleCrewReview asks the AI crew, now, whether a version may enter a ring.
// Advisory in every flight mode; the result is cached and reused by the AI
// checkpoint of the promotion that follows.
func (s *Server) handleCrewReview(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ring    string `json:"ring"`
		Version string `json:"version"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Ring == "" || body.Version == "" {
		writeError(w, http.StatusBadRequest, errors.New("ring and version are required"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	rev, err := s.prom.ReviewHop(ctx, r.PathValue("app"), body.Ring, body.Version)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, rev)
}

// handleRequestFix asks the AI fixer for a permanent fix to a recurring
// blocker. It answers 202 at once; poll GET .../copilot for the result.
func (s *Server) handleRequestFix(w http.ResponseWriter, r *http.Request) {
	fix, err := s.prom.RequestFix(r.Context(), r.PathValue("app"), r.PathValue("id"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusAccepted, fix)
}
