package api

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/example/ring-promoter/internal/config"
)

// handleMissionFleet summarises every app's missions.
func (s *Server) handleMissionFleet(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"apps": s.prom.MissionFleet(r.Context())})
}

// handleMissions lists one app's missions with their trend, release impacts
// and the crew's latest suggestions, plus the metric catalogue.
func (s *Server) handleMissions(w http.ResponseWriter, r *http.Request) {
	ms, err := s.prom.Missions(r.Context(), r.PathValue("app"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"missions":         ms,
		"metrics":          config.MissionMetrics,
		"interval_seconds": int64(s.prom.MissionInterval().Seconds()),
		"auto_suggest":     s.prom.MissionAutoSuggest(),
		"crew":             s.prom.HasCrew(),
	})
}

// handleCreateMission adds a console mission.
func (s *Server) handleCreateMission(w http.ResponseWriter, r *http.Request) {
	var body config.MissionConfig
	if !decode(w, r, &body) {
		return
	}
	m, err := s.prom.CreateMission(r.Context(), r.PathValue("app"), body)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

// handleDeleteMission removes a console mission.
func (s *Server) handleDeleteMission(w http.ResponseWriter, r *http.Request) {
	if err := s.prom.DeleteMission(r.Context(), r.PathValue("app"), r.PathValue("id")); err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDraftMission asks the crew to turn a sentence into a mission. The
// draft is not saved: the console shows it for a person to adjust and save.
func (s *Server) handleDraftMission(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Goal string `json:"goal"`
	}
	if !decode(w, r, &body) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	d, err := s.prom.DraftMission(ctx, r.PathValue("app"), body.Goal)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

// handleEvaluateMission measures a mission now.
func (s *Server) handleEvaluateMission(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	m, err := s.prom.EvaluateMissionNow(ctx, r.PathValue("app"), r.PathValue("id"))
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}

// handleSuggestMission asks the crew for suggestions (202); poll the mission.
func (s *Server) handleSuggestMission(w http.ResponseWriter, r *http.Request) {
	adv, err := s.prom.SuggestForMission(r.Context(), r.PathValue("app"), r.PathValue("id"), "manual")
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusAccepted, adv)
}

// handleDismissSuggestion hides one suggestion.
func (s *Server) handleDismissSuggestion(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	m, err := s.prom.DismissSuggestion(r.Context(), r.PathValue("app"), r.PathValue("id"), n)
	if err != nil {
		writeError(w, statusForErr(err), err)
		return
	}
	writeJSON(w, http.StatusOK, m)
}
