package api

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestMissionsAPI(t *testing.T) {
	h := newTestServer(t, "")
	rec := doJSON(t, h, http.MethodGet, "/api/apps/web/missions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var list struct {
		Missions []struct {
			ID, Source, Status string
		} `json:"missions"`
		Metrics []struct{ ID string } `json:"metrics"`
		Crew    bool                  `json:"crew"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Metrics) < 10 || list.Crew {
		t.Fatalf("catalogue/crew = %+v", list)
	}
	if len(list.Missions) == 0 || list.Missions[0].ID != "security" {
		t.Fatalf("built-ins = %+v", list.Missions)
	}

	rec = doJSON(t, h, http.MethodPost, "/api/apps/web/missions", `{"name":"Ship often","metric":"deploys_per_week","target":5}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/apps/web/missions", `{"name":"x","metric":"nope","target":5}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid create: %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/apps/web/missions/ship-often/evaluate", ""); rec.Code != http.StatusOK {
		t.Fatalf("evaluate: %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodPost, "/api/apps/web/missions/ship-often/suggest", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("suggest without a crew: %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodDelete, "/api/apps/web/missions/security", ""); rec.Code != http.StatusConflict {
		t.Fatalf("delete built-in: %d", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodDelete, "/api/apps/web/missions/ship-often", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, http.MethodDelete, "/api/apps/web/missions/ship-often", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("delete again: %d", rec.Code)
	}
	rec = doJSON(t, h, http.MethodGet, "/api/missions", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("fleet: %d", rec.Code)
	}
}
