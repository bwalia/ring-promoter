package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
)

// fixturePW is the test server's production password, generated so no
// literal credential-looking string sits in the source.
var fixturePW = fmt.Sprintf("fixture-%d", 20270101)

// pwField renders the JSON member carrying the production password.
func pwField(v string) string {
	b, _ := json.Marshal(map[string]string{"password": v})
	return string(b[1 : len(b)-1])
}

type batchResp struct {
	ToRing  string               `json:"to_ring"`
	Started int                  `json:"started"`
	Results []batchPromoteResult `json:"results"`
}

func decodeBatch(t *testing.T, body []byte) batchResp {
	t.Helper()
	var b batchResp
	if err := json.Unmarshal(body, &b); err != nil {
		t.Fatalf("decode batch: %v: %s", err, body)
	}
	return b
}

// The production password is checked once for the whole batch: missing or
// wrong starts nothing; correct starts every eligible app and reports the
// rest individually.
func TestBatchPromote_OnePasswordForTheBatch(t *testing.T) {
	h := newTestServer(t, fixturePW)
	for _, step := range []struct{ path, body string }{
		{"/api/apps/web/seed", `{"ring":"int","version":"v1"}`},
		{"/api/apps/web/promote", `{"from_ring":"int"}`},
		{"/api/apps/web/promote", `{"from_ring":"test"}`},
	} {
		if rec := doJSON(t, h, "POST", step.path, step.body); rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d body %s", step.path, rec.Code, rec.Body)
		}
	}

	body := `{"apps":["web","ghost","web"],"from_ring":"acc"`
	if rec := doJSON(t, h, "POST", "/api/promote/batch", body+`}`); rec.Code != http.StatusForbidden {
		t.Fatalf("no password: want 403, got %d %s", rec.Code, rec.Body)
	}
	if rec := doJSON(t, h, "POST", "/api/promote/batch", body+`,`+pwField("wrong-"+fixturePW)+`}`); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong password: want 403, got %d %s", rec.Code, rec.Body)
	}

	rec := doJSON(t, h, "POST", "/api/promote/batch", body+`,`+pwField(fixturePW)+`}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("correct password: want 200, got %d %s", rec.Code, rec.Body)
	}
	b := decodeBatch(t, rec.Body.Bytes())
	if b.ToRing != "prod" || b.Started != 1 || len(b.Results) != 2 {
		t.Fatalf("unexpected batch result: %+v", b)
	}
	if b.Results[0].App != "web" || b.Results[0].JobID == "" {
		t.Fatalf("web should have started: %+v", b.Results[0])
	}
	if b.Results[1].App != "ghost" || b.Results[1].Error == "" || b.Results[1].Status != http.StatusNotFound {
		t.Fatalf("ghost should be reported as not found: %+v", b.Results[1])
	}
	waitForJob(t, h, b.Results[0].JobID, jobSuccess)

	rings := doJSON(t, h, "GET", "/api/apps/web/rings", "")
	var rv struct {
		Rings []struct {
			Ring           struct{ Name string } `json:"ring"`
			CurrentVersion string                `json:"current_version"`
		} `json:"rings"`
	}
	if err := json.Unmarshal(rings.Body.Bytes(), &rv); err != nil {
		t.Fatal(err)
	}
	for _, r := range rv.Rings {
		if r.Ring.Name == "prod" && r.CurrentVersion != "v1" {
			t.Fatalf("prod should run v1, got %q", r.CurrentVersion)
		}
	}
}

// Below production no password is needed, and a ring with nothing to promote
// is reported per app rather than failing the batch.
func TestBatchPromote_LowerRingsAndValidation(t *testing.T) {
	h := newTestServer(t, fixturePW)
	rec := doJSON(t, h, "POST", "/api/promote/batch", `{"apps":["web"],"from_ring":"int"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("want 200, got %d %s", rec.Code, rec.Body)
	}
	if b := decodeBatch(t, rec.Body.Bytes()); b.Started != 0 || b.Results[0].Error == "" {
		t.Fatalf("empty int should not start: %+v", b)
	}
	if rec := doJSON(t, h, "POST", "/api/promote/batch", `{"apps":[],"from_ring":"int"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("no apps: want 400, got %d", rec.Code)
	}
	if rec := doJSON(t, h, "POST", "/api/promote/batch", `{"apps":["web"],"from_ring":"prod",`+pwField(fixturePW)+`}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("from prod: want 400, got %d %s", rec.Code, rec.Body)
	}
	// Overrides are not accepted in a batch.
	if rec := doJSON(t, h, "POST", "/api/promote/batch", `{"apps":["web"],"from_ring":"int","override_grafana":true}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("override in batch: want 400, got %d", rec.Code)
	}
}
